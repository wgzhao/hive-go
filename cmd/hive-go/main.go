package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"runtime/debug"
	"strings"
	"time"

	"github.com/pborman/getopt"
	"github.com/wgzhao/hive-go"
	"golang.org/x/term"
)

// version is injected at build time with -ldflags "-X main.version=...".
// Binaries installed with `go install module@version` receive no ldflags, so
// fall back to the module version embedded in the Go build info.
var version = "dev"

func versionString() string {
	if version != "" && version != "dev" {
		return version
	}
	if info, ok := debug.ReadBuildInfo(); ok {
		if v := info.Main.Version; v != "" && v != "(devel)" {
			return v
		}
	}
	return "dev"
}

type cliOptions struct {
	url         string
	connection  string
	username    string
	password    string
	proxyUser   string
	auth        string
	transport   string
	httpPath    string
	ssl         bool
	sslSet      bool
	sslCAFile   string
	sslInsecure bool
	protocol    string

	host     string
	port     int
	database string

	execute   []string
	file      string
	initFiles []string
	noHiveRC  bool

	hiveconf []string
	hivevar  []string

	passwordFile string

	fetchSize          int
	format             string
	formatSet          bool
	delimiterForDSV    string
	delimiterForDSVSet bool
	outputFile         string
	nullString         string
	nullStringSeen     bool
	nullEmpty          bool
	noHeader           bool
	showTablePrefix    bool
	verbose            bool
	timing             bool
	silent             bool
	showLogs           bool
	showLogsSet        bool
	progress           string
	force              bool
	delimiter          string
	stream             bool
	maxColumnWidth     int
	maxWidth           string
	binaryFormat       string
	connectTimeout     time.Duration
	socketTimeout      time.Duration
	queryTimeout       int

	historyFile string
	noHistory   bool
	color       string

	showVersion bool
	showHelp    bool
}

func main() {
	os.Exit(runCLI(os.Args[1:]))
}

func runCLI(args []string) int {
	if len(args) > 0 && args[0] == "shim" {
		return runShim(args[1:])
	}
	if len(args) > 0 && args[0] == "help" {
		return runHelpSubcommand(args[1:], os.Stdout, os.Stderr)
	}

	opts, err := parseArgs(args)
	if err != nil {
		fmt.Fprintf(os.Stderr, "hive-go: %v\n", err)
		printUsage(os.Stderr)
		return 2
	}
	if opts.showHelp {
		printUsage(os.Stdout)
		return 0
	}
	if opts.showVersion {
		fmt.Printf("hive-go %s\n", versionString())
		return 0
	}

	resolved, err := resolveOptions(opts)
	if err != nil {
		fmt.Fprintf(os.Stderr, "hive-go: %v\n", err)
		return 2
	}
	if len(resolved.execute) > 0 && resolved.file != "" {
		fmt.Fprintln(os.Stderr, "hive-go: --execute and --file are mutually exclusive")
		return 2
	}

	var outFile *os.File
	var baseOut io.Writer = os.Stdout
	if resolved.outputFile != "" && resolved.outputFile != "-" {
		f, err := os.Create(resolved.outputFile)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: open output file %s: %v\n", resolved.outputFile, err)
			return 1
		}
		outFile = f
		baseOut = f
	}

	client, err := hive.Connect(context.Background(), resolved.cfg)
	if err != nil {
		if outFile != nil {
			_ = outFile.Close()
		}
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		return 1
	}

	if resolved.verbose {
		active := client.Config()
		fmt.Fprintf(os.Stderr, "Connected to %s:%d, database %s, transport %s, ssl %v, protocol %s\n",
			active.Host, active.Port, displayDatabase(active.Database),
			active.Transport, active.SSL, client.Protocol())
	}

	state := newReplState(client, resolved, baseOut)
	defer func() {
		state.close()
		if outFile != nil {
			if err := outFile.Close(); err != nil {
				fmt.Fprintf(os.Stderr, "Error: close output file %s: %v\n", resolved.outputFile, err)
			}
		}
	}()

	initFiles := resolved.initFiles
	if len(initFiles) == 0 && !resolved.noHiveRC {
		initFiles = defaultInitFiles(resolved.hiveConfDir)
	}
	if len(initFiles) > 0 {
		// Run init files silently (matching Hive 3.x CliDriver.processInitFiles)
		// so SET statements in .hiverc/-i do not emit status noise to stderr.
		prevSilent := state.silent
		state.silent = true
		for _, initPath := range initFiles {
			data, err := readScript(initPath)
			if err != nil {
				state.silent = prevSilent
				fmt.Fprintf(os.Stderr, "Error: %v\n", err)
				return 1
			}
			ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
			quit, err := state.runScriptWithOpts(ctx, data, false, true)
			stop()
			if err != nil {
				state.silent = prevSilent
				return reportRunError(err)
			}
			if quit {
				state.silent = prevSilent
				return 0
			}
		}
		state.silent = prevSilent
	}

	if len(resolved.execute) > 0 {
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
		defer stop()
		anyFailed := false
		for _, snippet := range resolved.execute {
			quit, err := state.runScriptWithOpts(ctx, snippet, resolved.force, false)
			if err != nil {
				if errors.Is(err, errScriptFailed) && resolved.force {
					anyFailed = true
				} else {
					return reportRunError(err)
				}
			}
			if quit {
				break
			}
		}
		if anyFailed {
			return 1
		}
		return 0
	}

	var script string
	switch {
	case resolved.file != "":
		data, err := readScript(resolved.file)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			return 1
		}
		script = data
	case !isTerminal(os.Stdin):
		data, err := io.ReadAll(os.Stdin)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: read stdin: %v\n", err)
			return 1
		}
		script = string(data)
	default:
		return runREPL(context.Background(), state)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := state.runScript(ctx, script, resolved.force); err != nil {
		return reportRunError(err)
	}
	return 0
}

func reportRunError(err error) int {
	var ve *variableError
	if errors.As(err, &ve) {
		fmt.Fprintf(os.Stderr, "hive-go: %v\n", err)
		return 2
	}
	if errors.Is(err, hive.ErrCanceled) || errors.Is(err, context.Canceled) {
		fmt.Fprintln(os.Stderr, "Query canceled")
		return 130
	}
	if errors.Is(err, errScriptFailed) {
		return 1
	}
	fmt.Fprintf(os.Stderr, "Error: %v\n", err)
	return 1
}

func parseArgs(args []string) (*cliOptions, error) {
	o := &cliOptions{
		format:          "table",
		delimiterForDSV: "|",
		nullString:      "NULL",
		connectTimeout:  10 * time.Second,
	}

	set := getopt.New()
	set.SetProgram("hive-go")

	url := set.StringLong("url", 'u', "", "hive2 URL")
	connection := set.StringLong("connection", 'c', "", "saved connection alias from beeline-site.xml")
	username := set.StringLong("username", 'n', "", "username")
	password := set.StringLong("password", 'p', "", "password")
	proxyUser := set.StringLong("proxy-user", 0, "", "HiveServer2 proxy user (hive.server2.proxy.user)")
	passwordFile := set.StringLong("password-file", 'w', "", "password file")
	auth := set.StringLong("auth", 0, "", "auth mode")
	transportMode := set.StringLong("transport", 0, "", "transport mode: binary or http")
	httpPath := set.StringLong("http-path", 0, "", "HTTP endpoint path (default: cliservice)")
	ssl := set.BoolLong("ssl", 0, "enable TLS/SSL")
	sslCA := set.StringLong("ssl-ca", 0, "", "PEM CA certificate file")
	sslInsecure := set.BoolLong("ssl-insecure", 0, "skip TLS certificate verification")
	protocol := set.StringLong("protocol", 0, "", "protocol version")
	host := set.StringLong("host", 0, "", "server host")
	port := set.IntLong("port", 0, 0, "server port")
	database := set.StringLong("database", 'd', "", "database")
	var execute stringList
	set.VarLong(&execute, "execute", 'e', "SQL to execute")
	file := set.StringLong("file", 'f', "", "SQL file")
	var initFiles stringList
	set.VarLong(&initFiles, "init-file", 'i', "init script")
	noHiveRC := set.BoolLong("no-hiverc", 0, "skip loading ~/.hiverc and $HIVE_CONF_DIR/.hiverc")
	var hiveconf stringList
	var hivevar stringList
	set.VarLong(&hiveconf, "hiveconf", 0, "property=value")
	set.VarLong(&hivevar, "hivevar", 0, "name=value")
	set.VarLong(&hivevar, "define", 0, "alias for --hivevar")
	fetchSize := set.IntLong("fetch-size", 0, 0, "fetch size")
	format := set.StringLong("output-format", 0, "table", "output format")
	delimiterForDSV := set.StringLong("delimiter-for-dsv", 0, "|", "field delimiter for dsv format")
	outputFile := set.StringLong("output-file", 'o', "", "write query results to file")
	nullString := set.StringLong("null-string", 0, "NULL", "NULL text")
	nullEmpty := set.BoolLong("null-empty", 0, "render NULL as an empty string")
	noHeader := set.BoolLong("no-header", 0, "omit header")
	showTablePrefix := set.BoolLong("show-table-prefix", 0, "keep table.column prefixes in column headers")
	verbose := set.BoolLong("verbose", 0, "verbose output")
	timing := set.BoolLong("timing", 0, "print timing")
	silent := set.BoolLong("silent", 'S', "suppress status")
	showLogs := set.BoolLong("show-logs", 0, "stream server operation logs to stderr")
	progress := set.StringLong("progress", 0, "", "query progress display: auto, always or never")
	force := set.BoolLong("force", 0, "continue after statement errors")
	delimiter := set.StringLong("delimiter", 0, ";", "statement delimiter")
	stream := set.BoolLong("stream", 0, "stream table output")
	maxColumnWidth := set.IntLong("max-column-width", 0, 0, "maximum column width")
	maxWidth := set.StringLong("max-width", 0, "", "cap total table width (auto or N)")
	binaryFormat := set.StringLong("binary-format", 0, "base64", "binary display: text, base64 or hex")
	connectTimeout := set.DurationLong("connect-timeout", 0, 10*time.Second, "connect timeout")
	socketTimeout := set.DurationLong("socket-timeout", 0, 0, "socket timeout")
	queryTimeout := set.IntLong("query-timeout", 0, 0, "query timeout seconds")
	historyFile := set.StringLong("history-file", 0, "", "history file")
	noHistory := set.BoolLong("no-history", 0, "disable history")
	color := set.StringLong("color", 0, "auto", "REPL syntax highlighting: auto, always or never")
	help := set.BoolLong("help", 'h', "print help")
	showVersion := set.BoolLong("version", 'v', "print version")

	if err := set.Getopt(append([]string{"hive-go"}, args...), nil); err != nil {
		return nil, err
	}
	if rest := set.Args(); len(rest) > 0 {
		return nil, fmt.Errorf("unexpected argument %q (use -e or -f)", rest[0])
	}

	o.url = *url
	o.connection = *connection
	o.username = *username
	o.password = *password
	o.proxyUser = *proxyUser
	o.passwordFile = *passwordFile
	o.auth = *auth
	o.transport = *transportMode
	o.httpPath = *httpPath
	o.ssl = *ssl
	o.sslSet = set.IsSet("ssl")
	o.sslCAFile = *sslCA
	o.sslInsecure = *sslInsecure
	o.protocol = *protocol
	o.host = *host
	o.port = *port
	o.database = *database
	o.execute = []string(execute)
	o.file = *file
	o.initFiles = []string(initFiles)
	o.noHiveRC = *noHiveRC
	o.hiveconf = []string(hiveconf)
	o.hivevar = []string(hivevar)
	o.fetchSize = *fetchSize
	o.format = *format
	o.formatSet = set.IsSet("output-format")
	o.delimiterForDSV = *delimiterForDSV
	o.delimiterForDSVSet = set.IsSet("delimiter-for-dsv")
	o.outputFile = *outputFile
	o.nullString = *nullString
	o.nullStringSeen = set.IsSet("null-string")
	o.nullEmpty = *nullEmpty
	o.noHeader = *noHeader
	o.showTablePrefix = *showTablePrefix
	o.verbose = *verbose
	o.timing = *timing
	o.silent = *silent
	o.showLogs = *showLogs
	o.showLogsSet = set.IsSet("show-logs")
	o.progress = *progress
	o.force = *force
	o.delimiter = *delimiter
	o.stream = *stream
	o.maxColumnWidth = *maxColumnWidth
	o.maxWidth = *maxWidth
	o.binaryFormat = *binaryFormat
	o.connectTimeout = *connectTimeout
	o.socketTimeout = *socketTimeout
	o.queryTimeout = *queryTimeout
	o.historyFile = *historyFile
	o.noHistory = *noHistory
	o.color = *color
	o.showHelp = *help
	o.showVersion = *showVersion
	return o, nil
}

// stringList is a repeatable option that keeps values verbatim. getopt's List
// splits on commas, which would corrupt hiveconf values containing commas.
type stringList []string

func (s *stringList) Set(value string, _ getopt.Option) error {
	*s = append(*s, value)
	return nil
}

func (s *stringList) String() string {
	return strings.Join(*s, ",")
}

func readScript(path string) (string, error) {
	if path == "-" {
		data, err := io.ReadAll(os.Stdin)
		if err != nil {
			return "", fmt.Errorf("read stdin: %w", err)
		}
		return string(data), nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("read %s: %w", path, err)
	}
	return string(data), nil
}

func isTerminal(f *os.File) bool {
	return term.IsTerminal(int(f.Fd()))
}

func displayDatabase(db string) string {
	if db == "" {
		return "default"
	}
	return db
}
