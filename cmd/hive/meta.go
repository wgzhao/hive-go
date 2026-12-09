package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"

	hive "github.com/wgzhao/hive-go"
)

func (s *replState) handleMeta(ctx context.Context, line string) (bool, error) {
	trimmed := strings.TrimSpace(line)
	fields := strings.Fields(trimmed)
	if len(fields) == 0 {
		return false, nil
	}
	command := strings.ToLower(fields[0])
	rest := strings.TrimSpace(trimmed[len(fields[0]):])
	args := fields[1:]

	switch command {
	case "!quit", "!exit", "!q":
		return true, nil
	case "!help", "!h", "!?":
		printMetaHelp(os.Stderr)
		return false, nil
	case "!reset":
		if len(args) > 0 {
			return false, fmt.Errorf("usage: !reset")
		}
		return false, nil
	case "!rehash":
		if len(args) > 0 {
			return false, fmt.Errorf("usage: !rehash")
		}
		dbs, tables, err := s.completer.rehash(ctx)
		if err != nil {
			return false, fmt.Errorf("!rehash: %w", err)
		}
		if !s.silent {
			fmt.Fprintf(os.Stderr, "Rehashed: %d database(s), %d table(s)\n", dbs, tables)
		}
		return false, nil
	case "!schemas":
		if len(args) > 0 {
			return false, fmt.Errorf("usage: !schemas")
		}
		return false, s.executeMetaSQL(ctx, "SHOW DATABASES")
	case "!tables":
		sql := "SHOW TABLES"
		if rest != "" {
			sql += " LIKE '" + strings.ReplaceAll(rest, "'", "''") + "'"
		}
		return false, s.executeMetaSQL(ctx, sql)
	case "!columns", "!describe":
		if len(args) == 0 {
			return false, fmt.Errorf("usage: %s [extended|formatted] <table>", command)
		}
		modifier := ""
		tableArgs := args
		if len(args) >= 2 {
			switch strings.ToLower(args[0]) {
			case "extended":
				modifier = "EXTENDED "
				tableArgs = args[1:]
			case "formatted":
				modifier = "FORMATTED "
				tableArgs = args[1:]
			}
		}
		return false, s.executeMetaSQL(ctx, "DESCRIBE "+modifier+quoteTable(strings.Join(tableArgs, " ")))
	case "!sh":
		if rest == "" {
			return false, fmt.Errorf("usage: !sh <command>")
		}
		return false, s.runShellCommand(ctx, rest)
	case "!connect":
		return false, s.handleConnect(ctx, args)
	case "!reconnect":
		if len(args) > 0 {
			return false, fmt.Errorf("usage: !reconnect")
		}
		return false, s.handleReconnect(ctx)
	case "!outputformat":
		if len(args) != 1 {
			return false, fmt.Errorf("usage: !outputformat table|vertical|markdown|md|csv|tsv|dsv|json|jsonl")
		}
		return false, s.handleSet([]string{"outputformat", args[0]})
	case "!delimiter":
		if len(args) != 1 {
			return false, fmt.Errorf("usage: !delimiter <string>")
		}
		if err := validateDelimiter(args[0]); err != nil {
			return false, err
		}
		s.delimiter = args[0]
		return false, nil
	case "!run", "!source":
		if rest == "" {
			return false, fmt.Errorf("usage: %s <file>", command)
		}
		return s.runFile(ctx, rest)
	case "!history":
		s.printHistory()
		return false, nil
	case "!record":
		return false, s.handleRecord(rest)
	case "!script":
		return false, s.handleScript(rest)
	case "!dbinfo":
		return false, s.printDBInfo(ctx)
	case "!set":
		return false, s.handleSet(args)
	case "!fetchsize":
		if len(args) == 0 {
			fmt.Fprintf(os.Stderr, "fetchsize = %d\n", s.fetchSize)
			return false, nil
		}
		n, err := strconv.Atoi(args[0])
		if err != nil || n <= 0 {
			return false, fmt.Errorf("!fetchsize requires a positive integer")
		}
		s.fetchSize = n
		s.client.SetFetchSize(n)
		return false, nil
	case "!verbose":
		if len(args) == 0 {
			fmt.Fprintf(os.Stderr, "verbose = %v\n", s.verbose)
			return false, nil
		}
		value, err := parseOnOff(args[0])
		if err != nil {
			return false, err
		}
		s.verbose = value
		s.applyVerbose()
		return false, nil
	case "!timing":
		if len(args) == 0 {
			fmt.Fprintf(os.Stderr, "timing = %v\n", s.timing)
			return false, nil
		}
		value, err := parseOnOff(args[0])
		if err != nil {
			return false, err
		}
		s.timing = value
		return false, nil
	case "!logs":
		if len(args) == 0 {
			fmt.Fprintf(os.Stderr, "logs = %v\n", s.showLogs)
			return false, nil
		}
		value, err := parseOnOff(args[0])
		if err != nil {
			return false, err
		}
		s.showLogs = value
		return false, nil
	case "!progress":
		if len(args) == 0 {
			fmt.Fprintf(os.Stderr, "progress = %v\n", s.showProgress)
			return false, nil
		}
		value, err := parseOnOff(args[0])
		if err != nil {
			return false, err
		}
		s.showProgress = value
		return false, nil
	default:
		return false, fmt.Errorf("unknown command %q (try !help)", fields[0])
	}
}

func (s *replState) executeMetaSQL(ctx context.Context, sql string) error {
	return s.runQuery(ctx, sql)
}

func (s *replState) runFile(ctx context.Context, path string) (bool, error) {
	if s.runDepth >= 10 {
		return false, fmt.Errorf("!run nesting is too deep (max 10)")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return false, fmt.Errorf("read %s: %w", path, err)
	}
	s.runDepth++
	defer func() { s.runDepth-- }()
	return s.runScriptWithOpts(ctx, string(data), s.scriptForce, false)
}

func (s *replState) printHistory() {
	if s.opts.historyFile == "" {
		fmt.Fprintln(os.Stderr, "history is disabled")
		return
	}
	data, err := os.ReadFile(s.opts.historyFile)
	if err != nil {
		fmt.Fprintf(os.Stderr, "history: %v\n", err)
		return
	}
	if len(data) == 0 {
		return
	}
	lines := strings.Split(strings.TrimRight(string(data), "\n"), "\n")
	for i, line := range lines {
		fmt.Fprintf(os.Stderr, "%4d  %s\n", i+1, line)
	}
}

func (s *replState) handleRecord(arg string) error {
	if arg == "" {
		if s.record != nil {
			fmt.Fprintf(os.Stderr, "record = %s\n", s.record.Name())
		} else {
			fmt.Fprintln(os.Stderr, "record = off")
		}
		return nil
	}
	if strings.EqualFold(arg, "off") {
		s.stopRecording()
		return nil
	}
	if s.record != nil {
		return fmt.Errorf("already recording to %s (use !record off)", s.record.Name())
	}
	f, err := os.Create(arg)
	if err != nil {
		return err
	}
	s.record = f
	s.out = io.MultiWriter(s.baseOut, f)
	return nil
}

func (s *replState) handleScript(arg string) error {
	if arg == "" {
		if s.scriptFile != nil {
			fmt.Fprintf(os.Stderr, "script = %s\n", s.scriptFile.Name())
		} else {
			fmt.Fprintln(os.Stderr, "script = off")
		}
		return nil
	}
	if strings.EqualFold(arg, "off") {
		s.stopScript()
		return nil
	}
	if s.scriptFile != nil {
		return fmt.Errorf("already writing script to %s (use !script off)", s.scriptFile.Name())
	}
	f, err := os.Create(arg)
	if err != nil {
		return err
	}
	s.scriptFile = f
	return nil
}

func (s *replState) runShellCommand(ctx context.Context, cmdStr string) error {
	cmdCtx, cancel := context.WithCancel(ctx)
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
	defer func() {
		close(stop)
		cancel()
	}()

	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		cmd = exec.CommandContext(cmdCtx, "cmd", "/C", cmdStr)
	} else {
		cmd = exec.CommandContext(cmdCtx, "/bin/sh", "-c", cmdStr)
	}
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		if cmdCtx.Err() != nil {
			return hive.ErrCanceled
		}
		return fmt.Errorf("!sh: %w", err)
	}
	return nil
}

func (s *replState) handleReconnect(ctx context.Context) error {
	cfg := s.opts.cfg
	cfg.Database = s.currentDB
	cfg.FetchSize = s.fetchSize
	if s.verbose {
		cfg.Logf = func(format string, args ...any) {
			fmt.Fprintf(os.Stderr, format+"\n", args...)
		}
	} else {
		cfg.Logf = nil
	}
	newClient, err := hive.Connect(ctx, cfg)
	if err != nil {
		return fmt.Errorf("reconnect: %w", err)
	}
	if s.client != nil {
		_ = s.client.Close()
	}
	s.client = newClient
	s.opts.cfg = newClient.Config()
	s.currentDB = displayDatabase(s.opts.cfg.Database)
	s.applyVerbose()
	s.completer.invalidate()
	if !s.silent {
		fmt.Fprintf(os.Stderr, "Reconnected to %s:%d (%s)\n", s.opts.cfg.Host, s.opts.cfg.Port, s.currentDB)
	}
	return nil
}

func (s *replState) handleConnect(ctx context.Context, args []string) error {
	if len(args) == 0 || len(args) > 3 {
		return fmt.Errorf("usage: !connect <url|@alias> [user] [pass]")
	}
	rawURL := args[0]
	if strings.HasPrefix(rawURL, "@") {
		alias := rawURL[1:]
		resolvedURL, ok := s.opts.beeline.LookupAlias(alias)
		if !ok {
			if names := s.opts.beeline.AliasNames(); len(names) > 0 {
				return fmt.Errorf("unknown connection alias %q (available: %s)", alias, strings.Join(names, ", "))
			}
			return fmt.Errorf("unknown connection alias %q", alias)
		}
		rawURL = resolvedURL
	}

	cfg := hive.Config{
		Host:           "localhost",
		Auth:           hive.AuthNone,
		Transport:      hive.TransportBinary,
		FetchSize:      s.fetchSize,
		ConnectTimeout: s.opts.cfg.ConnectTimeout,
		SocketTimeout:  s.opts.cfg.SocketTimeout,
		QueryTimeout:   s.opts.cfg.QueryTimeout,
		Protocol:       s.opts.cfg.Protocol,
		SSLCAFile:      s.opts.cfg.SSLCAFile,
		SSLInsecure:    s.opts.cfg.SSLInsecure,
		Username:       s.opts.cfg.Username,
	}
	sessionConf := map[string]string{}
	tmpVars := newVariables()
	var urlSaslQop string
	if err := applyURLString(rawURL, &cfg, tmpVars, sessionConf, &urlSaslQop, true); err != nil {
		return err
	}
	if !cfg.SSL {
		cfg.SSLCAFile = ""
		cfg.SSLInsecure = false
	}
	if len(args) >= 2 {
		cfg.Username = args[1]
	}
	if len(args) >= 3 {
		cfg.Password = args[2]
	}
	if len(sessionConf) > 0 {
		cfg.SessionConfig = sessionConf
	}
	if cfg.Auth == hive.AuthLDAP && cfg.Password == "" {
		if !isTerminal(os.Stdin) {
			return fmt.Errorf("LDAP authentication requires a password")
		}
		pw, err := promptPassword()
		if err != nil {
			return err
		}
		cfg.Password = pw
	}
	if s.verbose {
		cfg.Logf = func(format string, args ...any) {
			fmt.Fprintf(os.Stderr, format+"\n", args...)
		}
	}

	newClient, err := hive.Connect(ctx, cfg)
	if err != nil {
		return fmt.Errorf("connect: %w", err)
	}
	if s.client != nil {
		_ = s.client.Close()
	}
	s.client = newClient
	s.opts.cfg = newClient.Config()
	s.currentDB = displayDatabase(s.opts.cfg.Database)
	for k, v := range tmpVars.hiveconf {
		s.vars.hiveconf[k] = v
		if strings.EqualFold(k, "hive.variable.substitute") {
			s.vars.updateSubstitute(v)
		}
		if !s.noHeaderForced && strings.EqualFold(k, "hive.cli.print.header") {
			if b, err := parseBoolSetting(v); err == nil {
				s.noHeader = !b
			}
		}
	}
	for k, v := range tmpVars.hivevar {
		s.vars.hivevar[k] = v
	}
	if s.opts.cfg.ProxyUser != "" {
		s.vars.hiveconf["hive.server2.proxy.user"] = s.opts.cfg.ProxyUser
	}
	s.applyVerbose()
	s.completer.invalidate()
	if !s.silent {
		fmt.Fprintf(os.Stderr, "Connected to %s:%d (%s)\n", s.opts.cfg.Host, s.opts.cfg.Port, s.currentDB)
	}
	return nil
}

func (s *replState) printDBInfo(ctx context.Context) error {
	name, version, err := s.client.ServerInfo(ctx)
	if err != nil {
		return err
	}
	if name == "" {
		name = "(unknown)"
	}
	if version == "" {
		version = "(unknown)"
	}
	cfg := s.client.Config()
	fmt.Fprintf(os.Stderr, "server = %s\n", name)
	fmt.Fprintf(os.Stderr, "version = %s\n", version)
	fmt.Fprintf(os.Stderr, "protocol = %s\n", s.client.Protocol())
	fmt.Fprintf(os.Stderr, "transport = %s\n", cfg.Transport)
	if cfg.Transport == "http" {
		fmt.Fprintf(os.Stderr, "http_path = %s\n", cfg.HTTPPath)
	}
	fmt.Fprintf(os.Stderr, "ssl = %v\n", cfg.SSL)
	fmt.Fprintf(os.Stderr, "auth = %s\n", cfg.Auth)
	if cfg.ProxyUser != "" {
		fmt.Fprintf(os.Stderr, "proxy_user = %s\n", cfg.ProxyUser)
	}
	fmt.Fprintf(os.Stderr, "host = %s:%d\n", cfg.Host, cfg.Port)
	fmt.Fprintf(os.Stderr, "database = %s\n", displayDatabase(s.currentDB))
	return nil
}

func (s *replState) handleSet(args []string) error {
	if len(args) == 0 {
		printSettings(s)
		return nil
	}
	key := strings.ToLower(args[0])
	value := strings.Join(args[1:], " ")
	switch key {
	case "outputformat", "format":
		format := normalizeOutputFormat(value)
		if isValidOutputFormat(format) {
			s.format = format
			return nil
		}
		return fmt.Errorf("unsupported output format %q", value)
	case "delimiterfordsv", "dsvdelimiter", "delimiter-for-dsv":
		dsvDelim, err := parseDSVDelimiter(value)
		if err != nil {
			return err
		}
		s.delimiterForDSV = dsvDelim
		return nil
	case "maxwidth", "max-width":
		w, auto, err := parseMaxWidth(value)
		if err != nil {
			return err
		}
		s.maxWidth = w
		s.autoWidth = auto
		return nil
	case "delimiter":
		if err := validateDelimiter(value); err != nil {
			return err
		}
		s.delimiter = value
		return nil
	case "binaryformat", "binary-format":
		format := strings.ToLower(value)
		switch format {
		case "text", "base64", "hex":
			s.opts.binaryFormat = format
			return nil
		default:
			return fmt.Errorf("unsupported binary format %q", value)
		}
	case "fetchsize":
		n, err := strconv.Atoi(value)
		if err != nil || n <= 0 {
			return fmt.Errorf("fetchsize must be a positive integer")
		}
		s.fetchSize = n
		s.client.SetFetchSize(n)
		return nil
	case "verbose":
		value, err := parseOnOff(value)
		if err != nil {
			return err
		}
		s.verbose = value
		s.applyVerbose()
		return nil
	case "timing":
		value, err := parseOnOff(value)
		if err != nil {
			return err
		}
		s.timing = value
		return nil
	case "logs":
		value, err := parseOnOff(value)
		if err != nil {
			return err
		}
		s.showLogs = value
		return nil
	case "progress":
		value, err := parseOnOff(value)
		if err != nil {
			return err
		}
		s.showProgress = value
		return nil
	case "header":
		value, err := parseOnOff(value)
		if err != nil {
			return err
		}
		s.noHeader = !value
		return nil
	case "tableprefix", "table-prefix", "showtableprefix", "show-table-prefix":
		value, err := parseOnOff(value)
		if err != nil {
			return err
		}
		s.showTablePrefix = value
		return nil
	case "nullstring":
		s.nullString = value
		return nil
	default:
		return fmt.Errorf("unknown setting %q", args[0])
	}
}

func (s *replState) applyVerbose() {
	if s.verbose {
		s.client.SetLogf(func(format string, args ...any) {
			fmt.Fprintf(os.Stderr, format+"\n", args...)
		})
		return
	}
	s.client.SetLogf(nil)
}

func parseOnOff(value string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "on", "true", "1", "yes":
		return true, nil
	case "off", "false", "0", "no":
		return false, nil
	default:
		return false, fmt.Errorf("expected on or off, got %q", value)
	}
}

func printSettings(s *replState) {
	fmt.Fprintf(os.Stderr, "outputformat = %s\n", s.format)
	fmt.Fprintf(os.Stderr, "delimiterfordsv = %q\n", s.delimiterForDSV)
	fmt.Fprintf(os.Stderr, "fetchsize = %d\n", s.fetchSize)
	fmt.Fprintf(os.Stderr, "verbose = %v\n", s.verbose)
	fmt.Fprintf(os.Stderr, "timing = %v\n", s.timing)
	fmt.Fprintf(os.Stderr, "logs = %v\n", s.showLogs)
	fmt.Fprintf(os.Stderr, "progress = %v\n", s.showProgress)
	fmt.Fprintf(os.Stderr, "header = %v\n", !s.noHeader)
	fmt.Fprintf(os.Stderr, "tableprefix = %v\n", s.showTablePrefix)
	fmt.Fprintf(os.Stderr, "nullstring = %s\n", s.nullString)
	if s.autoWidth {
		fmt.Fprintln(os.Stderr, "maxwidth = auto")
	} else {
		fmt.Fprintf(os.Stderr, "maxwidth = %d\n", s.maxWidth)
	}
	fmt.Fprintf(os.Stderr, "delimiter = %s\n", s.delimiter)
	fmt.Fprintf(os.Stderr, "binaryformat = %s\n", s.opts.binaryFormat)
}

func quoteTable(name string) string {
	name = strings.TrimSpace(name)
	if name == "" || strings.Contains(name, "`") {
		return name
	}
	parts := strings.Split(name, ".")
	for i, part := range parts {
		parts[i] = "`" + strings.ReplaceAll(strings.TrimSpace(part), "`", "``") + "`"
	}
	return strings.Join(parts, ".")
}

func printMetaHelp(w *os.File) {
	fmt.Fprint(w, `Meta commands:
  !schemas                         SHOW DATABASES
  !tables [pattern]                SHOW TABLES [LIKE 'pattern']
  !describe [extended|formatted] T DESCRIBE [EXTENDED|FORMATTED] T (alias: !columns)
  !rehash                          refresh tab-completion database/table cache
  !connect <url|@alias> [u] [p]    connect to another HiveServer2 endpoint
  !reconnect                       reconnect the current HiveServer2 session
  !sh <command>                    run a local shell command
  !outputformat FMT                table, vertical, markdown, csv, tsv, dsv,
                                   json or jsonl
  !delimiter STR                   set the statement delimiter (default ;)
  !run <file>                      execute a script (alias: !source)
  !history                         show command history
  !record [file|off]               record result output to a file
  !script [file|off]               record executed SQL statements to a file
  !reset                           clear the current multi-line SQL buffer
  !dbinfo                          show server, protocol and authentication details
  !set [key value]                 show or change outputformat, delimiterfordsv,
                                   maxwidth, fetchsize, verbose, timing, logs,
                                   progress, header, tableprefix, nullstring,
                                   delimiter and binaryformat
  !fetchsize N                     rows per fetch
  !verbose on|off
  !timing on|off
  !logs on|off                     toggle server operation logs
  !progress on|off                 toggle query progress display
  !help                            this help
  !quit                            exit (quit; and exit; also work)
`)
}
