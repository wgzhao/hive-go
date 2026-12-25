package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const (
	helpWrapWidth      = 80
	hintsStateDirName  = "hive-go"
	hintsStateFileName = "seen-hints"
)

const hintsText = `Next steps:
  !help [topic]          Show all commands or topic help (!hints repeats this)
  SELECT 1;              Run a HiveQL query (terminate statements with ;)
  !tables / !describe T  List tables or inspect a table schema
  !outputformat csv      Switch output format (table, vertical, md, csv, json)
  !help script           Batch scripts (-e/-f), variables, and !run/!source
  Tab completes keywords, ! commands, and tables; !quit exits
`

type helpCommandEntry struct {
	names []string // primary command and aliases (lowercase, with leading !)
	usage string   // display form in !help overview
	desc  string   // concise description
}

type helpCommandGroup struct {
	title    string
	commands []helpCommandEntry
}

type helpTopic struct {
	name     string
	brief    string   // one-line description shown in !help overview
	body     string   // one-line positioning + Usage + Notes
	examples []string // copy-pasteable examples
	related  []string // related topic names
}

// helpCommandGroups is the single source of truth for all "!" meta commands
// and their aliases. Both the !help overview and Tab completion derive from it.
var helpCommandGroups = []helpCommandGroup{
	{
		title: "Metadata",
		commands: []helpCommandEntry{
			{
				names: []string{"!schemas"},
				usage: "!schemas",
				desc:  "SHOW DATABASES",
			},
			{
				names: []string{"!tables"},
				usage: "!tables [pattern]",
				desc:  "SHOW TABLES [LIKE 'pattern']",
			},
			{
				names: []string{"!describe", "!columns"},
				usage: "!describe [extended|formatted] T",
				desc:  "DESCRIBE table (alias: !columns)",
			},
			{
				names: []string{"!rehash"},
				usage: "!rehash",
				desc:  "Refresh tab-completion DB/table cache",
			},
			{
				names: []string{"!dbinfo"},
				usage: "!dbinfo",
				desc:  "Show server, protocol and auth details",
			},
		},
	},
	{
		title: "Connection",
		commands: []helpCommandEntry{
			{
				names: []string{"!connect"},
				usage: "!connect <url|@alias> [u] [p]",
				desc:  "Connect to another HiveServer2 endpoint",
			},
			{
				names: []string{"!reconnect"},
				usage: "!reconnect",
				desc:  "Reconnect the current HiveServer2 session",
			},
		},
	},
	{
		title: "Output & Files",
		commands: []helpCommandEntry{
			{
				names: []string{"!outputformat"},
				usage: "!outputformat <fmt>",
				desc:  "Set output format (table, vertical, markdown, md, csv, tsv, dsv, json, jsonl)",
			},
			{
				names: []string{"!record"},
				usage: "!record [file|off]",
				desc:  "Record query result output to a file",
			},
			{
				names: []string{"!script"},
				usage: "!script [file|off]",
				desc:  "Record executed SQL statements to a file",
			},
		},
	},
	{
		title: "Session Settings",
		commands: []helpCommandEntry{
			{
				names: []string{"!set"},
				usage: "!set [key value]",
				desc:  "Show or change session settings",
			},
			{
				names: []string{"!delimiter"},
				usage: "!delimiter <str>",
				desc:  "Set statement delimiter (default ;)",
			},
			{
				names: []string{"!fetchsize"},
				usage: "!fetchsize [N]",
				desc:  "Show or set rows per fetch",
			},
			{
				names: []string{"!verbose"},
				usage: "!verbose [on|off]",
				desc:  "Show or toggle verbose logging",
			},
			{
				names: []string{"!timing"},
				usage: "!timing [on|off]",
				desc:  "Show or toggle per-statement timing",
			},
			{
				names: []string{"!logs"},
				usage: "!logs [on|off]",
				desc:  "Show or toggle server operation logs",
			},
			{
				names: []string{"!progress"},
				usage: "!progress [on|off]",
				desc:  "Show or toggle live query progress",
			},
		},
	},
	{
		title: "Scripts",
		commands: []helpCommandEntry{
			{
				names: []string{"!run", "!source"},
				usage: "!run <file>",
				desc:  "Execute a script file (alias: !source)",
			},
			{
				names: []string{"!edit", "!e"},
				usage: "!edit [file]",
				desc:  "Edit last SQL or file in $EDITOR (alias: !e)",
			},
		},
	},
	{
		title: "Other",
		commands: []helpCommandEntry{
			{
				names: []string{"!history"},
				usage: "!history",
				desc:  "Show command history",
			},
			{
				names: []string{"!hints"},
				usage: "!hints",
				desc:  "Show the quick-start next-steps checklist",
			},
			{
				names: []string{"!reset"},
				usage: "!reset",
				desc:  "Clear the multi-line SQL buffer",
			},
			{
				names: []string{"!sh"},
				usage: "!sh <command>",
				desc:  "Run a local shell command",
			},
			{
				names: []string{"!help", "!h", "!?"},
				usage: "!help [topic]",
				desc:  "Show overview or topic (aliases: !h, !?)",
			},
			{
				names: []string{"!quit", "!q", "!exit"},
				usage: "!quit",
				desc:  "Exit (aliases: !q, !exit; also quit;/exit;)",
			},
		},
	},
}

// helpTopicList is the single source of truth for all interactive help topics.
// Overview, topic lookup, unknown-topic errors, Tab completion, and CLI --help
// all read from this list.
var helpTopicList = []helpTopic{
	{
		name:  "connect",
		brief: "Connection URLs, auth/TLS/HTTP, aliases, !connect, !reconnect",
		body: strings.TrimSpace(`
Connect to HiveServer2 endpoints and switch or inspect live sessions.

Usage:
  hive-go -u <url> [-n user] [--auth MODE] [--transport MODE] [--ssl]
  hive-go -c <alias>
  !connect <url|@alias> [user] [pass]
  !reconnect
  !dbinfo

Notes:
  - URL prefixes: hive2://, hive://, and jdbc:hive2://. Comma-separated hosts
    perform sequential failover without ZooKeeper.
  - Auth: --auth none (default), nosasl, or ldap (enable --ssl with ldap).
  - Transport: --transport binary (default port 10000) or http (port 10001,
    --http-path default cliservice). TLS flags: --ssl, --ssl-ca, --ssl-insecure.
  - Aliases: -c/--connection NAME or !connect @alias reads
    beeline.hs2.jdbc.url.<name> from beeline-site.xml or
    beeline-hs2-connection.xml.
  - Password order (highest first): -p/--password or -w/--password-file ->
    URL -> HIVE_PASSWORD -> beeline-hs2-connection.xml -> TTY prompt (for ldap).
    Avoid plaintext passwords in commands; prefer @alias, HIVE_PASSWORD, -w,
    or the interactive prompt.
  - !reconnect reopens the current session (keeping current DB and fetch size);
    !dbinfo prints server version, protocol, transport, SSL, auth, host, and DB.
`),
		examples: []string{
			`!connect @prod`,
			`!connect hive2://hs2.example.com:10000/default;ssl=true`,
			`!reconnect`,
			`!dbinfo`,
		},
		related: []string{"describe", "script", "shell"},
	},
	{
		name:  "describe",
		brief: "Inspect databases, tables, schemas, completion cache, !dbinfo",
		body: strings.TrimSpace(`
Inspect databases, tables, table schemas, and HiveServer2 server details.

Usage:
  !schemas                               SHOW DATABASES
  !tables [pattern]                      SHOW TABLES [LIKE 'pattern']
  !describe [extended|formatted] <table> DESCRIBE table (alias: !columns)
  !rehash                                Refresh DB/table completion cache
  !dbinfo                                Show server, protocol and auth info

Notes:
  - !tables wraps the pattern in LIKE '...' automatically; pass wildcards
    directly without extra quotes (e.g., !tables ods_*).
  - !describe and !columns accept db.table names and quote identifiers.
  - Tab completion lazily caches database and table names and refreshes on
    USE <db> or !rehash.
`),
		examples: []string{
			`!schemas`,
			`!tables ods_*`,
			`!describe extended orders`,
			`!describe formatted analytics.events`,
			`!rehash`,
		},
		related: []string{"sql", "connect", "shell"},
	},
	{
		name:  "output",
		brief: "8 output formats, NULL/headers/widths/binary, -o and !record",
		body: strings.TrimSpace(`
Control query result formatting, column headers, widths, and output files.

Usage:
  hive-go --output-format <fmt> [-o FILE] [format options] ...
  !outputformat <fmt>
  !record [file|off]

Notes:
  - Formats (8): table (default), vertical, markdown (alias md), csv, tsv,
    dsv (--delimiter-for-dsv, default |), json, jsonl.
  - --output-format (or HIVE_OUTPUT_FORMAT) sets the startup format;
    !outputformat (or !set outputformat) switches format mid-session.
  - NULLs: --null-string STR (default NULL), --null-empty, !set nullstring STR.
  - Headers: --no-header, !set header on|off, hive.cli.print.header. Leading
    table. prefixes are stripped unless names collide (--show-table-prefix or
    !set tableprefix on keeps them).
  - Widths (table/vertical/markdown only): --max-column-width N,
    --max-width auto|0|N. Binary: --binary-format text|base64|hex
    (default base64).
  - Streaming: --stream buffers the first 1000 rows then streams rows for
    table and markdown (csv/tsv/dsv/json/jsonl always stream).
  - Result data goes only to stdout (or -o/--output-file). !record tees
    results to a file. Help, status, logs, and errors go to stderr and never
    enter stdout or !record.
`),
		examples: []string{
			`!outputformat vertical`,
			`!record results.csv`,
			`!record off`,
			`hive-go -c prod --output-format csv --null-empty -o out.csv -e "SELECT 1"`,
		},
		related: []string{"set", "script"},
	},
	{
		name:  "script",
		brief: "Batch flags (-e/-f/-i), .hiverc, !run/!source, --force, exits",
		body: strings.TrimSpace(`
Execute SQL scripts, init files, variables, and non-interactive batch jobs.

Usage:
  hive-go -e <sql> [-e <sql> ...]
  hive-go -f <file|-> [-i <init.sql> ...] [--force]
  !run <file>   (alias: !source <file>; classic SQL: source <file>;)

Notes:
  - -e/--execute (repeatable) and -f/--file are mutually exclusive; -f - reads
    stdin. Non-TTY stdin is also executed as a script automatically.
  - -i/--init-file (repeatable) runs silently before the main script or REPL
    and disables automatic loading of $HIVE_CONF_DIR/.hiverc and ~/.hiverc.
    Use --no-hiverc to skip .hiverc files.
  - Scripts support ! meta commands and --hiveconf K=V / --hivevar K=V
    (--define K=V) substitution. !run/!source nesting is limited to depth 10.
  - --force continues after statement/meta errors and exits 1 at the end
    (undefined variables still fail immediately with exit 2).
  - Exit codes: 0 success, 1 SQL/connection/I/O error, 2 usage/config/variable
    error, 130 interrupted (Ctrl-C).
`),
		examples: []string{
			`hive-go -c prod -f load.sql --hivevar dt=2026-01-15`,
			`hive-go -c prod --force -i init.sql -f batch.sql`,
			`!run report.sql`,
		},
		related: []string{"sql", "output", "connect"},
	},
	{
		name:  "set",
		brief: "Session settings (!set keys, values, and shortcut commands)",
		body: strings.TrimSpace(`
View and modify interactive session settings with !set or shortcut commands.

Usage:
  !set                    Show all current settings
  !set <key> <value>      Change a setting

Keys and values:
  outputformat            table, vertical, markdown (md), csv, tsv, dsv,
                          json, jsonl
  delimiterfordsv         DSV field delimiter (default |; \t, \x01 supported)
  maxwidth                auto, 0 (disable), or positive integer N
  fetchsize               positive integer (default 1000)
  verbose                 on|off (also true|false, 1|0, yes|no)
  timing                  on|off
  logs                    on|off (server operation logs)
  progress                on|off (live query progress display)
  header                  on|off
  tableprefix             on|off (keep table.column prefixes)
  nullstring              text rendered for NULL (default NULL)
  delimiter               statement delimiter (default ;)
  binaryformat            text|base64|hex (default base64)

Notes:
  - Shortcuts: !outputformat <fmt>, !delimiter <str>, !fetchsize [N],
    !verbose [on|off], !timing [on|off], !logs [on|off], !progress [on|off].
  - Calling !fetchsize, !verbose, !timing, !logs, or !progress with no argument
    prints the current value.
`),
		examples: []string{
			`!set`,
			`!set maxwidth auto`,
			`!set outputformat json`,
			`!timing on`,
		},
		related: []string{"output", "sql", "shell"},
	},
	{
		name:  "shell",
		brief: "All ! meta commands, completion, history, highlighting, !sh",
		body: strings.TrimSpace(`
Navigate the interactive REPL with meta commands, completion, and history.

Usage:
  !help [topic]     !h / !? / help [topic]   Interactive help (also help("t"))
  !hints                                     Show quick-start checklist
  !schemas          !tables [pat]            !describe / !columns [mod] T
  !rehash           !dbinfo                  Metadata & completion cache
  !connect <t>      !reconnect               Switch or reopen HS2 session
  !outputformat <f> !record [file|off]       !script [file|off]
  !set [k v]        !delimiter <str>         !fetchsize [N]
  !verbose [on|off] !timing [on|off]         !logs / !progress [on|off]
  !run / !source <f> !edit / !e [f]          !history  !reset  !sh <cmd>
  !quit / !q / !exit

Notes:
  - Tab completes SQL keywords, ! meta commands, !help/help topics, !set keys
    and values, @alias connections, and lazily cached DB/table names.
  - History defaults to ~/.hive-go_history (--history-file FILE, --no-history);
    multi-line statements are saved as one entry and !history prints them.
  - Multi-line SQL prompts with "      -> "; !reset clears the pending buffer.
  - !edit (alias !e) opens the last SQL or a file in $VISUAL/$EDITOR and runs
    it after saving (unchanged or empty buffers are not executed).
  - Syntax highlighting is automatic on terminals (--color auto|always|never;
    NO_COLOR=1 disables it).
  - Exit with !quit, !q, !exit, quit;, exit;, or Ctrl-D.
`),
		examples: []string{
			`!edit`,
			`!history`,
			`!sh pwd`,
			`!reset`,
			`!quit`,
		},
		related: []string{"set", "describe", "connect"},
	},
	{
		name:  "sql",
		brief: "Delimiters, multi-line SQL, Ctrl-C cancel, variables, USE/SET",
		body: strings.TrimSpace(`
Execute HiveQL statements, expand client variables, and run classic commands.

Usage:
  SELECT ...;                  Terminate statements with ; (or --delimiter)
  USE <db>;                    Switch database and refresh table completion
  SET <key>=<value>;           Set server/client properties dynamically
  source <file>;               Run a script file (classic Hive CLI form)
  quit; / exit;                Exit the REPL or stop the current script

Notes:
  - Multi-line input continues until the delimiter is reached; multiple
    statements per line or file split outside quotes and -- / /* */ comments.
  - Ctrl-C cancels the active query via CancelOperation and returns to the
    prompt with the session still usable (exits 130 in batch mode).
  - Variables: ${hivevar:name} (or bare ${name}), ${hiveconf:name},
    ${env:NAME}, ${system:name}. Undefined variables fail (exit 2); escape a
    literal reference with \${...}.
  - Successful SET hivevar:..., SET hiveconf:..., SET system:..., and
    SET hive.variable.substitute=true|false sync client substitution state.
`),
		examples: []string{
			`SET hivevar:dt = 2026-01-15;`,
			`SELECT '${hivevar:dt}' AS dt, count(*) FROM events;`,
			`SELECT '\${hivevar:dt}' AS literal_ref;`,
			`USE analytics;`,
		},
		related: []string{"set", "script", "describe"},
	},
}

var (
	helpTopicsByName = func() map[string]helpTopic {
		m := make(map[string]helpTopic, len(helpTopicList))
		for _, t := range helpTopicList {
			m[t.name] = t
		}
		return m
	}()

	sortedHelpTopicNames = func() []string {
		names := make([]string, 0, len(helpTopicList))
		for _, t := range helpTopicList {
			names = append(names, t.name)
		}
		sort.Strings(names)
		return names
	}()

	sortedMetaCommandNames = func() []string {
		var names []string
		for _, g := range helpCommandGroups {
			for _, c := range g.commands {
				names = append(names, c.names...)
			}
		}
		return dedupSorted(names)
	}()

	metaCommandCandidates = func() []suggestCandidate {
		var out []suggestCandidate
		for _, g := range helpCommandGroups {
			for _, c := range g.commands {
				for i, name := range c.names {
					out = append(out, suggestCandidate{
						key:     strings.TrimPrefix(strings.ToLower(name), "!"),
						display: name,
						primary: i == 0,
					})
				}
			}
		}
		return out
	}()

	helpTopicCandidates = func() []suggestCandidate {
		out := make([]suggestCandidate, 0, len(helpTopicList))
		for _, t := range helpTopicList {
			out = append(out, suggestCandidate{
				key:     strings.ToLower(t.name),
				display: t.name,
				primary: true,
			})
		}
		return out
	}()

	topicHintDescriptions = map[string]string{
		"connect":  "for connection URLs, aliases, and options",
		"describe": "for schema inspection commands",
		"output":   "for supported formats and output options",
		"script":   "for script execution and !run/!source usage",
		"set":      "for valid settings and values",
		"shell":    "for REPL commands and usage",
		"sql":      "for SQL statements and variables",
	}
)

type suggestCandidate struct {
	key     string
	display string
	primary bool
}

func helpTopicNames() []string {
	return sortedHelpTopicNames
}

func helpMetaCommandNames() []string {
	return sortedMetaCommandNames
}

func printHints(w io.Writer) {
	fmt.Fprint(w, hintsText)
}

// defaultHintsStatePath returns the per-user first-run marker path under
// os.UserConfigDir (hive-go/seen-hints). It returns "" when no user config
// directory can be resolved.
func defaultHintsStatePath() string {
	dir, err := os.UserConfigDir()
	if err != nil || dir == "" {
		return ""
	}
	return filepath.Join(dir, hintsStateDirName, hintsStateFileName)
}

// claimFirstRunHints reports whether first-run REPL hints should be shown and,
// when possible, records that they have been shown at path. A missing marker
// (or an unwritable/unreadable location) returns true so startup still shows
// hints once; write failures are silent and never block startup. An existing
// marker returns false. The marker directory is created with mode 0700 and the
// marker file with mode 0600.
func claimFirstRunHints(path string) bool {
	if path == "" {
		return true
	}
	if _, err := os.Stat(path); err == nil {
		return false
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return true
	}
	_ = os.Chmod(dir, 0700)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
	if err != nil {
		if errors.Is(err, os.ErrExist) {
			return false
		}
		return true
	}
	_ = f.Chmod(0600)
	_, _ = f.WriteString("1\n")
	_ = f.Close()
	return true
}

func withTopicHint(err error, topic string) error {
	if err == nil {
		return nil
	}
	if desc, ok := topicHintDescriptions[topic]; ok {
		return fmt.Errorf("%w\nHint: run !help %s %s.", err, topic, desc)
	}
	return fmt.Errorf("%w\nHint: run !help %s for details.", err, topic)
}

func suggestMetaCommand(raw string) string {
	key := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(raw)), "!")
	return suggestClosest(key, metaCommandCandidates)
}

func suggestHelpTopic(raw string) string {
	key := strings.ToLower(strings.TrimSpace(raw))
	return suggestClosest(key, helpTopicCandidates)
}

// suggestClosest finds the closest candidate within edit distance <= 2 using
// restricted Damerau-Levenshtein distance. Short inputs/candidates (<= 3 runes)
// require distance <= 1 and single-character inputs/aliases are excluded to
// prevent noisy false positives. Ties break by smallest distance, primary name
// over alias, then lexicographical order.
func suggestClosest(got string, candidates []suggestCandidate) string {
	gl := len([]rune(got))
	if gl < 2 {
		return ""
	}
	var best suggestCandidate
	bestDist := 3
	found := false

	for _, cand := range candidates {
		cl := len([]rune(cand.key))
		if cl < 2 || cand.key == got {
			continue
		}
		maxDist := 2
		if gl <= 3 || cl <= 3 {
			maxDist = 1
		}
		d := damerauLevenshtein(got, cand.key)
		if d > maxDist {
			continue
		}
		if !found ||
			d < bestDist ||
			(d == bestDist && cand.primary && !best.primary) ||
			(d == bestDist && cand.primary == best.primary && cand.display < best.display) {
			best = cand
			bestDist = d
			found = true
		}
	}
	if !found {
		return ""
	}
	return best.display
}

// damerauLevenshtein computes the Optimal String Alignment (restricted
// Damerau-Levenshtein) distance between two lowercase strings, treating
// adjacent transpositions (e.g. histroy <-> history, conenct <-> connect) as
// edit distance 1.
func damerauLevenshtein(a, b string) int {
	ra := []rune(a)
	rb := []rune(b)
	la, lb := len(ra), len(rb)
	if la == 0 {
		return lb
	}
	if lb == 0 {
		return la
	}

	d := make([][]int, la+1)
	for i := range d {
		d[i] = make([]int, lb+1)
		d[i][0] = i
	}
	for j := 0; j <= lb; j++ {
		d[0][j] = j
	}

	for i := 1; i <= la; i++ {
		for j := 1; j <= lb; j++ {
			cost := 0
			if ra[i-1] != rb[j-1] {
				cost = 1
			}
			m := min(d[i-1][j]+1, min(d[i][j-1]+1, d[i-1][j-1]+cost))
			if i > 1 && j > 1 && ra[i-1] == rb[j-2] && ra[i-2] == rb[j-1] {
				if t := d[i-2][j-2] + 1; t < m {
					m = t
				}
			}
			d[i][j] = m
		}
	}
	return d[la][lb]
}

func (s *replState) handleHelp(topic string) error {
	return printHelp(os.Stderr, topic)
}

// runHelpSubcommand handles the standalone offline `hive-go help [topic]`
// command without connecting to HiveServer2 or loading init/config files.
func runHelpSubcommand(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		printHelpOverview(stdout)
		return 0
	}
	if len(args) > 1 {
		fmt.Fprintf(stderr, "hive-go help: unexpected argument %q (usage: hive-go help [topic])\n", args[1])
		return 2
	}
	if err := printHelpTopic(stdout, args[0]); err != nil {
		fmt.Fprintf(stderr, "hive-go help: %v\n", err)
		return 2
	}
	return 0
}

func printHelp(w io.Writer, topic string) error {
	t := strings.TrimSpace(topic)
	if t == "" {
		printHelpOverview(w)
		return nil
	}
	return printHelpTopic(w, t)
}

func printHelpOverview(w io.Writer) {
	var b strings.Builder
	b.WriteString("Help:\n")
	b.WriteString("  !help [topic] / !? [topic]  Show this overview or topic help (alias: !h)\n")
	b.WriteString("  help [topic] / help(\"t\")    Same when SQL buffer is empty (trailing ; ok)\n")

	const cmdColWidth = 34
	for _, group := range helpCommandGroups {
		b.WriteByte('\n')
		b.WriteString(group.title)
		b.WriteString(":\n")
		for _, cmd := range group.commands {
			padN := cmdColWidth - displayWidth(cmd.usage)
			if padN < 2 {
				padN = 2
			}
			b.WriteString("  ")
			b.WriteString(cmd.usage)
			b.WriteString(strings.Repeat(" ", padN))
			b.WriteString(cmd.desc)
			b.WriteByte('\n')
		}
	}

	b.WriteString("\nHelp topics:\n")
	const topicColWidth = 12
	for _, name := range sortedHelpTopicNames {
		t := helpTopicsByName[name]
		padN := topicColWidth - displayWidth(t.name)
		if padN < 2 {
			padN = 2
		}
		b.WriteString("  ")
		b.WriteString(t.name)
		b.WriteString(strings.Repeat(" ", padN))
		b.WriteString(t.brief)
		b.WriteByte('\n')
	}

	b.WriteString("\nMore help:\n")
	b.WriteString("  Try:    !help connect   !help set   !help output\n")
	b.WriteString("  Topics: ")
	b.WriteString(strings.Join(sortedHelpTopicNames, ", "))
	b.WriteByte('\n')

	fmt.Fprint(w, wrapHelpText(b.String(), helpWrapWidth))
}

func printHelpTopic(w io.Writer, topic string) error {
	trimmed := strings.TrimSpace(topic)
	key := strings.ToLower(trimmed)
	entry, ok := helpTopicsByName[key]
	if !ok {
		if sug := suggestHelpTopic(trimmed); sug != "" {
			return fmt.Errorf("unknown help topic %q\nDid you mean %s?\nAvailable topics: %s",
				trimmed, sug, strings.Join(sortedHelpTopicNames, ", "))
		}
		return fmt.Errorf("unknown help topic %q\nAvailable topics: %s",
			trimmed, strings.Join(sortedHelpTopicNames, ", "))
	}

	var b strings.Builder
	fmt.Fprintf(&b, "Help: %s\n", entry.name)
	b.WriteString(wrapHelpText(entry.body, helpWrapWidth))
	b.WriteString("\n\nExamples:\n")
	for _, ex := range entry.examples {
		b.WriteString("  ")
		b.WriteString(ex)
		b.WriteByte('\n')
	}
	if len(entry.related) > 0 {
		refs := make([]string, len(entry.related))
		for i, r := range entry.related {
			refs[i] = "!help " + r
		}
		b.WriteByte('\n')
		b.WriteString(wrapHelpText("Related: "+strings.Join(refs, ", "), helpWrapWidth))
		b.WriteByte('\n')
	}

	fmt.Fprint(w, b.String())
	return nil
}

// parseBareHelp recognizes standalone help forms when the multi-line SQL buffer
// is empty: "help", "help <topic>", "help()", "help(\"topic\")", and
// "help('topic')" (case-insensitive, with an optional trailing ";" or active
// delimiter). Malformed call forms such as help("a","b"), help("sql, or
// help(sql) return ok=true with a usage error so they are never sent as SQL.
func parseBareHelp(trimmed, delimiter string) (topic string, ok bool, err error) {
	s := strings.TrimSpace(trimmed)
	if s == "" {
		return "", false, nil
	}
	if delimiter != "" && delimiter != ";" && strings.HasSuffix(s, delimiter) {
		s = strings.TrimSpace(strings.TrimSuffix(s, delimiter))
	} else if strings.HasSuffix(s, ";") {
		s = strings.TrimSpace(strings.TrimSuffix(s, ";"))
	}
	if len(s) < 4 || !strings.EqualFold(s[:4], "help") {
		return "", false, nil
	}
	rest := s[4:]
	if rest == "" {
		return "", true, nil
	}
	switch rest[0] {
	case '(':
		topic, err := parseHelpCall(rest)
		return topic, true, err
	case ' ', '\t':
		after := strings.TrimSpace(rest)
		if after == "" {
			return "", true, nil
		}
		if strings.HasPrefix(after, "(") {
			topic, err := parseHelpCall(after)
			return topic, true, err
		}
		if strings.HasPrefix(after, "=") {
			return "", false, nil
		}
		fields := strings.Fields(after)
		if len(fields) == 1 {
			return fields[0], true, nil
		}
		return "", false, nil
	default:
		return "", false, nil
	}
}

func parseHelpCall(rest string) (string, error) {
	if !strings.HasSuffix(rest, ")") {
		return "", helpCallUsageError()
	}
	inner := strings.TrimSpace(rest[1 : len(rest)-1])
	if inner == "" {
		return "", nil
	}
	if len(inner) < 2 {
		return "", helpCallUsageError()
	}
	quote := inner[0]
	if (quote != '"' && quote != '\'') || inner[len(inner)-1] != quote {
		return "", helpCallUsageError()
	}
	content := inner[1 : len(inner)-1]
	if strings.ContainsRune(content, rune(quote)) {
		return "", helpCallUsageError()
	}
	topic := strings.TrimSpace(content)
	if topic == "" {
		return "", helpCallUsageError()
	}
	return topic, nil
}

func helpCallUsageError() error {
	return fmt.Errorf("usage: help() or help(\"<topic>\")\nHint: run !help for all commands and topics.")
}

// wrapHelpText wraps lines to at most width terminal display columns while
// preserving explicit newlines, blank lines, and leading indentation.
// Two-column aligned rows wrap continuation lines under the description column
// when it fits cleanly.
func wrapHelpText(s string, width int) string {
	if width <= 0 {
		return s
	}
	lines := strings.Split(s, "\n")
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		if strings.TrimSpace(line) == "" || displayWidth(line) <= width {
			out = append(out, line)
			continue
		}
		out = append(out, wrapHelpLine(line, width)...)
	}
	return strings.Join(out, "\n")
}

func wrapHelpLine(line string, width int) []string {
	trimmed := strings.TrimLeft(line, " ")
	leading := len(line) - len(trimmed)
	prefix := strings.Repeat(" ", leading)
	contPrefix := prefix

	if idx := findHelpColumnGap(trimmed); idx > 0 {
		descStart := leading + displayWidth(trimmed[:idx])
		if descStart <= 38 && width-descStart >= 30 {
			contPrefix = strings.Repeat(" ", descStart)
			head := prefix + strings.TrimRight(trimmed[:idx], " ")
			gap := strings.Repeat(" ", descStart-displayWidth(head))
			body := trimmed[idx:]
			return wrapHelpWords(head+gap, contPrefix, body, width)
		}
	}

	// Preserve hanging indent on bullet lines ("  - ...") and keep the bullet
	// attached to the first line so long words do not leave a bare "-".
	if strings.HasPrefix(trimmed, "- ") {
		return wrapHelpWords(prefix+"- ", prefix+"  ", trimmed[2:], width)
	}

	return wrapHelpWords(prefix, contPrefix, trimmed, width)
}

func findHelpColumnGap(s string) int {
	run := 0
	for i := 0; i < len(s); i++ {
		if s[i] == ' ' {
			run++
		} else {
			if run >= 2 && i > run {
				return i
			}
			run = 0
		}
	}
	return -1
}

func wrapHelpWords(firstPrefix, contPrefix, text string, width int) []string {
	words := strings.Fields(text)
	if len(words) == 0 {
		return []string{strings.TrimRight(firstPrefix, " ")}
	}
	var lines []string
	cur := firstPrefix
	curW := displayWidth(cur)
	hasWord := false

	for _, w := range words {
		ww := displayWidth(w)
		if !hasWord {
			if curW+ww > width && containsWideRune(w) {
				lines, cur, curW = appendSplitWideWord(lines, cur, contPrefix, w, width)
				hasWord = curW > displayWidth(contPrefix)
				continue
			}
			cur += w
			curW += ww
			hasWord = true
			continue
		}
		if curW+1+ww <= width {
			cur += " " + w
			curW += 1 + ww
			continue
		}
		if containsWideRune(w) {
			if curW+1+firstRuneWidth(w) <= width {
				lines, cur, curW = appendSplitWideWord(lines, cur+" ", contPrefix, w, width)
				hasWord = curW > displayWidth(contPrefix)
				continue
			}
			lines = append(lines, cur)
			lines, cur, curW = appendSplitWideWord(lines, contPrefix, contPrefix, w, width)
			hasWord = curW > displayWidth(contPrefix)
			continue
		}
		lines = append(lines, cur)
		cur = contPrefix + w
		curW = displayWidth(cur)
	}
	lines = append(lines, cur)
	return lines
}

func firstRuneWidth(s string) int {
	for _, r := range s {
		return widthCondition.RuneWidth(r)
	}
	return 0
}

func containsWideRune(s string) bool {
	for _, r := range s {
		if widthCondition.RuneWidth(r) > 1 {
			return true
		}
	}
	return false
}

func appendSplitWideWord(lines []string, cur, contPrefix, word string, width int) ([]string, string, int) {
	curW := displayWidth(cur)
	lineStartW := curW
	contW := displayWidth(contPrefix)
	for _, r := range word {
		rw := widthCondition.RuneWidth(r)
		if curW > lineStartW && curW+rw > width {
			lines = append(lines, cur)
			cur = contPrefix
			curW = contW
			lineStartW = contW
		}
		cur += string(r)
		curW += rw
	}
	return lines, cur, curW
}
