package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	hive "github.com/wgzhao/hive-go"
	"github.com/wgzhao/hive-go/cmd/hive-go/internal/sqlsplit"
)

// errScriptFailed reports that --force continued past one or more errors.
// Individual errors have already been printed.
var errScriptFailed = errors.New("one or more statements failed")

// errQuit signals a clean early exit from a script or REPL (quit;/exit;).
var errQuit = errors.New("quit")

// quitFailedError signals that a sourced script encountered --force failures
// and then executed quit/exit; the outer script must stop and still exit 1.
type quitFailedError struct{}

func (quitFailedError) Error() string { return errScriptFailed.Error() }

func (quitFailedError) Is(target error) bool {
	return target == errQuit || target == errScriptFailed
}

// runScript executes a script from -e, -f, stdin, an init file or !run. It
// supports SQL statements terminated by the configured delimiter plus
// REPL-style "!" meta commands.
func (s *replState) runScript(ctx context.Context, script string, force bool) error {
	_, err := s.runScriptWithOpts(ctx, script, force, false)
	return err
}

func (s *replState) runScriptWithOpts(ctx context.Context, script string, force, quietEmpty bool) (bool, error) {
	previousForce := s.scriptForce
	s.scriptForce = force
	defer func() { s.scriptForce = previousForce }()

	var pending strings.Builder
	scanner := bufio.NewScanner(strings.NewReader(script))
	scanner.Buffer(make([]byte, 64*1024), 16*1024*1024)
	executed := false
	failed := false

	handleError := func(err error) (fatal bool) {
		if errors.Is(err, hive.ErrCanceled) || errors.Is(err, context.Canceled) {
			return true
		}
		var ve *variableError
		if errors.As(err, &ve) {
			return true
		}
		if errors.Is(err, errScriptFailed) {
			failed = true
			return false
		}
		if !force {
			return true
		}
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		failed = true
		return false
	}

	for scanner.Scan() {
		line := scanner.Text()
		trimmed := strings.TrimSpace(line)
		if pending.Len() > 0 && strings.EqualFold(trimmed, "!reset") {
			pending.Reset()
			executed = true
			continue
		}
		if pending.Len() == 0 && trimmed == "" {
			continue
		}
		if pending.Len() == 0 && strings.HasPrefix(trimmed, "!") {
			expanded, err := s.vars.expand(trimmed)
			if err != nil {
				return false, err
			}
			executed = true
			quit, err := s.handleMeta(ctx, expanded)
			if err != nil {
				if handleError(err) {
					return false, err
				}
				if quit {
					return true, failedOrNil(failed)
				}
				continue
			}
			if quit {
				return true, failedOrNil(failed)
			}
			continue
		}
		if pending.Len() == 0 {
			if topic, ok, err := parseBareHelp(trimmed, s.delimiter); ok {
				executed = true
				if err == nil {
					err = s.handleHelp(topic)
				}
				if err != nil {
					if handleError(err) {
						return false, err
					}
				}
				continue
			}
		}
		pending.WriteString(line)
		pending.WriteByte('\n')
		if !sqlsplit.CompleteWith(pending.String(), s.delimiter) {
			continue
		}
		statement := pending.String()
		pending.Reset()
		s.lastSQL = strings.TrimSpace(statement)
		executed = true
		subFailed, err := s.executeScriptStatements(ctx, statement, force)
		failed = failed || subFailed
		if errors.Is(err, errQuit) {
			return true, failedOrNil(failed)
		}
		if err != nil {
			return false, err
		}
	}
	if err := scanner.Err(); err != nil {
		return false, fmt.Errorf("read script: %w", err)
	}
	if strings.TrimSpace(pending.String()) != "" {
		s.lastSQL = strings.TrimSpace(pending.String())
		executed = true
		subFailed, err := s.executeScriptStatements(ctx, pending.String(), force)
		failed = failed || subFailed
		if errors.Is(err, errQuit) {
			return true, failedOrNil(failed)
		}
		if err != nil {
			return false, err
		}
	}
	if !executed && !s.silent && !quietEmpty {
		fmt.Fprintln(os.Stderr, "No statements to execute")
	}
	return false, failedOrNil(failed)
}

func failedOrNil(failed bool) error {
	if failed {
		return errScriptFailed
	}
	return nil
}

// runStatement executes one statement and writes its result set.
func runStatement(ctx context.Context, client *hive.Client, statement string, opts *resolvedOptions, out io.Writer) (int, error) {
	start := time.Now()
	reporter := newQueryReporter(os.Stderr, opts.showLogs && !opts.silent, opts.showProgress && !opts.silent)
	reporter.attach(client)
	defer reporter.detach(client)

	result, err := client.Execute(ctx, statement)
	reporter.clearProgress()
	if err != nil {
		return 0, err
	}
	defer result.Close()

	rows := 0
	columns := displayColumns(result.Columns(), opts.showTablePrefix)
	if len(columns) > 0 {
		writer := newResultWriter(opts, out)
		if err := writer.WriteHeader(columns); err != nil {
			return 0, err
		}
		for {
			row, err := result.Next(ctx)
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				return rows, err
			}
			if err := writer.WriteRow(row); err != nil {
				return rows, err
			}
			rows++
		}
		if err := writer.Close(); err != nil {
			return rows, err
		}
	} else if !opts.silent {
		if affected, ok := result.RowsAffected(); ok {
			fmt.Fprintf(os.Stderr, "Rows affected: %d\n", affected)
		} else {
			fmt.Fprintln(os.Stderr, "OK")
		}
	}

	if !opts.silent {
		for _, message := range result.InfoMessages() {
			fmt.Fprintf(os.Stderr, "Info: %s\n", message)
		}
	}
	for _, warning := range result.Warnings() {
		fmt.Fprintf(os.Stderr, "Warning: %s\n", warning)
	}
	if opts.verbose {
		blob, columnar, rowBased := result.FetchStats()
		fmt.Fprintf(os.Stderr, "Fetch batches: blob=%d columnar=%d row-based=%d\n",
			blob, columnar, rowBased)
	}
	if opts.timing {
		fmt.Fprintf(os.Stderr, "Time taken: %.3f seconds, Fetched: %d row(s)\n",
			time.Since(start).Seconds(), rows)
	}
	if err := result.Close(); err != nil {
		fmt.Fprintf(os.Stderr, "Warning: close operation: %v\n", err)
	}
	return rows, nil
}

func oneLine(s string) string {
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.ReplaceAll(s, "\t", " ")
	s = strings.Join(strings.Fields(s), " ")
	if len(s) > 160 {
		s = s[:157] + "..."
	}
	return s
}

func parseUse(statement string) (string, bool) {
	s := strings.TrimSpace(stripLeadingComments(statement))
	if len(s) < 4 {
		return "", false
	}
	if !strings.EqualFold(s[:3], "use") || !isWhitespace(s[3]) {
		return "", false
	}
	rest := strings.TrimSpace(s[3:])
	if rest == "" {
		return "", false
	}
	if rest[0] == '`' {
		var b strings.Builder
		for i := 1; i < len(rest); i++ {
			if rest[i] == '`' {
				if i+1 < len(rest) && rest[i+1] == '`' {
					b.WriteByte('`')
					i++
					continue
				}
				return b.String(), b.Len() > 0
			}
			b.WriteByte(rest[i])
		}
		return "", false
	}
	fields := strings.Fields(rest)
	if len(fields) == 0 {
		return "", false
	}
	name := strings.TrimSuffix(fields[0], ";")
	if name == "" {
		return "", false
	}
	return name, true
}

func parseClassicCommand(statement string) (cmd, arg string, ok bool) {
	s := strings.TrimSpace(stripTrailingComments(stripLeadingComments(statement)))
	if strings.EqualFold(s, "quit") || strings.EqualFold(s, "exit") {
		return "quit", "", true
	}
	if len(s) > 6 && strings.EqualFold(s[:6], "source") && isWhitespace(s[6]) {
		path := strings.TrimSpace(s[6:])
		if path != "" {
			return "source", path, true
		}
	}
	return "", "", false
}

func isBareQuit(trimmed, delimiter string) bool {
	s := strings.TrimSpace(stripTrailingComments(stripLeadingComments(trimmed)))
	if delimiter != "" {
		s = strings.TrimSpace(strings.TrimSuffix(s, delimiter))
		s = strings.TrimSpace(stripTrailingComments(s))
	}
	return strings.EqualFold(s, "quit") || strings.EqualFold(s, "exit")
}

func stripTrailingComments(s string) string {
	for {
		s = strings.TrimRight(s, " \t\r\n")
		if strings.HasSuffix(s, "*/") {
			if idx := strings.LastIndex(s[:len(s)-2], "/*"); idx >= 0 {
				s = s[:idx]
				continue
			}
		}
		// Strip a trailing single-line "--" comment on the last line when it
		// is not inside quotes.
		lastNL := strings.LastIndexByte(s, '\n')
		line := s[lastNL+1:]
		if idx := indexLineComment(line); idx >= 0 {
			s = s[:lastNL+1+idx]
			continue
		}
		return s
	}
}

func indexLineComment(line string) int {
	var quote byte
	escaped := false
	for i := 0; i < len(line); i++ {
		c := line[i]
		if quote != 0 {
			if escaped {
				escaped = false
				continue
			}
			if c == '\\' {
				escaped = true
			} else if c == quote {
				quote = 0
			}
			continue
		}
		switch c {
		case '\'', '"', '`':
			quote = c
		case '-':
			if i+1 < len(line) && line[i+1] == '-' {
				return i
			}
		}
	}
	return -1
}

func stripLeadingComments(s string) string {
	for {
		s = strings.TrimLeft(s, " \t\r\n")
		if strings.HasPrefix(s, "--") {
			if idx := strings.IndexByte(s, '\n'); idx >= 0 {
				s = s[idx+1:]
				continue
			}
			return ""
		}
		if strings.HasPrefix(s, "/*") {
			if idx := strings.Index(s[2:], "*/"); idx >= 0 {
				s = s[idx+4:]
				continue
			}
			return ""
		}
		return s
	}
}

func isWhitespace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\r' || b == '\n'
}
