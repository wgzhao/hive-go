package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"

	"github.com/chzyer/readline"
	hive "github.com/wgzhao/hive-go"
	"github.com/wgzhao/hive-go/cmd/hive-go/internal/sqlsplit"
)

type replState struct {
	client    *hive.Client
	opts      *resolvedOptions
	currentDB string

	format          string
	delimiterForDSV string
	nullString      string
	noHeader        bool
	noHeaderForced  bool
	showTablePrefix bool
	maxWidth        int
	autoWidth       bool
	verbose         bool
	timing          bool
	silent          bool
	showLogs        bool
	showProgress    bool
	fetchSize       int

	delimiter   string
	vars        *variables
	baseOut     io.Writer
	out         io.Writer
	record      *os.File
	scriptFile  *os.File
	runDepth    int
	scriptForce bool
	highlight   bool
	sigCh       <-chan os.Signal
	completer   *sqlCompleter
}

func newReplState(client *hive.Client, opts *resolvedOptions, baseOut io.Writer) *replState {
	if baseOut == nil {
		baseOut = os.Stdout
	}
	state := &replState{
		client:          client,
		opts:            opts,
		currentDB:       opts.cfg.Database,
		format:          opts.format,
		delimiterForDSV: opts.delimiterForDSV,
		nullString:      opts.nullString,
		noHeader:        opts.noHeader,
		noHeaderForced:  opts.noHeaderForced,
		showTablePrefix: opts.showTablePrefix,
		maxWidth:        opts.maxWidth,
		autoWidth:       opts.autoWidth,
		verbose:         opts.verbose,
		timing:          opts.timing,
		silent:          opts.silent,
		showLogs:        opts.showLogs,
		showProgress:    opts.showProgress,
		fetchSize:       opts.cfg.FetchSize,
		delimiter:       opts.delimiter,
		vars:            opts.vars,
		highlight:       opts.highlight,
		baseOut:         baseOut,
		out:             baseOut,
	}
	if state.currentDB == "" {
		state.currentDB = "default"
	}
	state.completer = newSQLCompleter(state)
	state.applyVerbose()
	return state
}

func runREPL(ctx context.Context, state *replState) int {
	opts := state.opts

	if opts.historyFile != "" {
		if dir := filepath.Dir(opts.historyFile); dir != "" && dir != "." {
			_ = os.MkdirAll(dir, 0700)
		}
	}
	var pending strings.Builder

	state.completer.pending = func() string { return pending.String() }
	rlConfig := &readline.Config{
		Prompt:            state.prompt(),
		HistoryFile:       opts.historyFile,
		HistorySearchFold: true,
		AutoComplete:      state.completer,
		InterruptPrompt:   "^C",
		EOFPrompt:         "exit",
	}
	if state.highlight {
		rlConfig.Painter = &sqlPainter{pending: func() string { return pending.String() }}
	}
	rl, err := readline.NewEx(rlConfig)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: initialize readline: %v\n", err)
		return 1
	}
	defer rl.Close()
	defer state.stopRecording()
	defer state.stopScript()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt)
	defer signal.Stop(sigCh)
	state.sigCh = sigCh

	if !state.silent && claimFirstRunHints(defaultHintsStatePath()) {
		printHints(os.Stderr)
	}

	for {
		prompt := state.prompt()
		if pending.Len() > 0 {
			prompt = "      -> "
		}
		rl.SetPrompt(prompt)
		line, err := rl.Readline()
		if errors.Is(err, readline.ErrInterrupt) {
			pending.Reset()
			continue
		}
		if errors.Is(err, io.EOF) {
			if strings.TrimSpace(pending.String()) != "" {
				if err := state.executeScript(ctx, pending.String()); err != nil && !errors.Is(err, errQuit) {
					fmt.Fprintf(os.Stderr, "Error: %v\n", err)
				}
			}
			return 0
		}
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			return 1
		}

		trimmed := strings.TrimSpace(line)
		if pending.Len() > 0 && strings.EqualFold(trimmed, "!reset") {
			pending.Reset()
			continue
		}
		if pending.Len() == 0 && trimmed == "" {
			continue
		}
		if pending.Len() == 0 && strings.HasPrefix(trimmed, "!") {
			expanded, err := state.vars.expand(trimmed)
			if err != nil {
				fmt.Fprintf(os.Stderr, "Error: %v\n", err)
				continue
			}
			quit, err := state.handleMeta(ctx, expanded)
			if err != nil {
				fmt.Fprintf(os.Stderr, "Error: %v\n", err)
				continue
			}
			if quit {
				return 0
			}
			continue
		}
		if pending.Len() == 0 {
			if topic, ok, err := parseBareHelp(trimmed, state.delimiter); ok {
				if err != nil {
					fmt.Fprintf(os.Stderr, "Error: %v\n", err)
				} else if err := state.handleHelp(topic); err != nil {
					fmt.Fprintf(os.Stderr, "Error: %v\n", err)
				}
				continue
			}
		}
		if pending.Len() == 0 && isBareQuit(trimmed, state.delimiter) {
			return 0
		}

		pending.WriteString(line)
		pending.WriteByte('\n')
		if !sqlsplit.CompleteWith(pending.String(), state.delimiter) {
			continue
		}
		script := pending.String()
		pending.Reset()
		if err := state.executeScript(ctx, script); err != nil {
			if errors.Is(err, errQuit) {
				return 0
			}
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		}
	}
}

func (s *replState) prompt() string {
	return fmt.Sprintf("hive-go (%s)> ", displayDatabase(s.currentDB))
}

func (s *replState) snapshot() *resolvedOptions {
	opts := *s.opts
	opts.format = s.format
	opts.delimiterForDSV = s.delimiterForDSV
	opts.nullString = s.nullString
	opts.noHeader = s.noHeader
	opts.showTablePrefix = s.showTablePrefix
	opts.maxWidth = s.maxWidth
	opts.autoWidth = s.autoWidth
	opts.verbose = s.verbose
	opts.timing = s.timing
	opts.silent = s.silent
	opts.showLogs = s.showLogs
	opts.showProgress = s.showProgress
	opts.delimiter = s.delimiter
	return &opts
}

func (s *replState) executeScript(ctx context.Context, script string) error {
	err := s.executeStatements(ctx, script)
	if errors.Is(err, hive.ErrCanceled) || errors.Is(err, context.Canceled) {
		fmt.Fprintln(os.Stderr, "Query canceled")
		return nil
	}
	return err
}

func (s *replState) executeStatements(ctx context.Context, script string) error {
	for _, statement := range sqlsplit.SplitWith(script, s.delimiter) {
		if err := s.executeOne(ctx, statement); err != nil {
			if errors.Is(err, hive.ErrCanceled) || errors.Is(err, context.Canceled) {
				return hive.ErrCanceled
			}
			return err
		}
	}
	return nil
}

// executeOne expands client variables, handles classic Hive CLI statements
// (quit, exit, source), runs SQL, and updates prompt and SET variable state.
func (s *replState) executeOne(ctx context.Context, statement string) error {
	expanded, err := s.vars.expand(statement)
	if err != nil {
		return err
	}
	if cmd, arg, ok := parseClassicCommand(expanded); ok {
		switch cmd {
		case "quit":
			return errQuit
		case "source":
			quit, err := s.runFile(ctx, arg)
			if err != nil {
				if quit && errors.Is(err, errScriptFailed) {
					return quitFailedError{}
				}
				return err
			}
			if quit {
				return errQuit
			}
			return nil
		}
	}
	if s.verbose {
		fmt.Fprintf(os.Stderr, "-- statement: %s\n", oneLine(expanded))
	}
	if err := s.runQuery(ctx, expanded); err != nil {
		return err
	}
	s.writeScriptStatement(expanded)
	if database, ok := parseUse(expanded); ok {
		s.currentDB = database
		s.completer.onUseDB(database)
	}
	if prefix, name, rhs, ok := s.vars.applySetStatement(expanded); ok {
		if !s.noHeaderForced && (prefix == "" || prefix == "hiveconf") && strings.EqualFold(name, "hive.cli.print.header") {
			if b, err := parseBoolSetting(rhs); err == nil {
				s.noHeader = !b
			}
		}
	}
	return nil
}

// executeScriptStatements runs every statement in script and, when force is
// set, continues past errors. It reports whether any statement failed.
func (s *replState) executeScriptStatements(ctx context.Context, script string, force bool) (bool, error) {
	failed := false
	for _, statement := range sqlsplit.SplitWith(script, s.delimiter) {
		err := s.executeOne(ctx, statement)
		if err == nil {
			continue
		}
		if errors.Is(err, errScriptFailed) {
			failed = true
			if errors.Is(err, errQuit) {
				return failed, errQuit
			}
			continue
		}
		if errors.Is(err, errQuit) {
			return failed, errQuit
		}
		if errors.Is(err, hive.ErrCanceled) || errors.Is(err, context.Canceled) {
			return failed, err
		}
		var ve *variableError
		if errors.As(err, &ve) {
			return failed, err
		}
		if !force {
			return failed, err
		}
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		failed = true
	}
	return failed, nil
}

func (s *replState) runQuery(ctx context.Context, statement string) error {
	queryCtx, cancel := context.WithCancel(ctx)
	stop := make(chan struct{})
	if s.sigCh != nil {
		go func() {
			select {
			case <-s.sigCh:
				cancel()
			case <-stop:
			}
		}()
	}

	s.client.SetFetchSize(s.fetchSize)
	_, err := runStatement(queryCtx, s.client, statement, s.snapshot(), s.out)
	close(stop)
	cancel()
	return err
}

func (s *replState) stopRecording() {
	if s.record == nil {
		return
	}
	_ = s.record.Close()
	s.record = nil
	s.out = s.baseOut
}

func (s *replState) stopScript() {
	if s.scriptFile == nil {
		return
	}
	_ = s.scriptFile.Close()
	s.scriptFile = nil
}

func (s *replState) writeScriptStatement(statement string) {
	if s.scriptFile == nil {
		return
	}
	trimmed := strings.TrimSpace(statement)
	if trimmed == "" {
		return
	}
	if _, err := fmt.Fprintf(s.scriptFile, "%s%s\n", trimmed, s.delimiter); err != nil {
		fmt.Fprintf(os.Stderr, "Warning: write script file: %v\n", err)
	}
}

func (s *replState) close() {
	s.stopRecording()
	s.stopScript()
	if s.client != nil {
		_ = s.client.Close()
		s.client = nil
	}
}
