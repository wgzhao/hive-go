package main

import (
	"fmt"
	"io"
	"strings"
)

const usageText = `Usage: hive-go [OPTIONS]
       hive-go help [topic]
       hive-go shim <install|uninstall|status> [--dir DIR] [--force]

A pure-Go HiveServer2 command-line client and replacement for the Java Hive CLI.

Connection options:
  -u, --url URL             hive2://[user[:pass]@]host[:port][,...][/db]
                            (hive://, jdbc:hive2://, and comma-separated host
                            failover lists are accepted)
  -c, --connection NAME     connect using a named alias from beeline-site.xml
  -n, --username NAME       username (default: current OS user)
  -p, --password PASS       password (prefer HIVE_PASSWORD or the prompt)
  -w, --password-file FILE  read the password from FILE
      --proxy-user NAME     HiveServer2 proxy user (hive.server2.proxy.user)
      --auth MODE           none, nosasl or ldap (default: none)
      --transport MODE      binary or http (default: binary)
      --http-path PATH      HTTP endpoint path (default: cliservice)
      --ssl                 enable TLS/SSL
      --ssl-ca FILE         PEM CA certificate bundle (implies --ssl)
      --ssl-insecure        skip TLS certificate verification (implies --ssl)
      --protocol VERSION    auto, v10 or v6 (default: auto)
      --host HOST           server host (default: localhost)
      --port PORT           server port (default: 10000; 10001 for http)
  -d, --database DB         database to USE after connecting
      --connect-timeout D   connection timeout (default: 10s)
      --socket-timeout D    per-RPC socket timeout (default: none)
      --query-timeout N     server query timeout in seconds (default: 0)

Execution options:
  -e, --execute SQL         execute SQL and exit (may be repeated)
  -f, --file FILE           execute statements from FILE ('-' for stdin)
  -i, --init-file FILE      run FILE before the main script or REPL (repeatable;
                            disables automatic .hiverc loading)
      --no-hiverc           skip loading $HIVE_CONF_DIR/.hiverc and ~/.hiverc
      --hiveconf K=V        set a session Hive configuration property
      --hivevar K=V         define a client variable for ${hivevar:K}
      --define K=V          alias for --hivevar K=V
      --fetch-size N        rows per FetchResults call (default: 1000)
      --delimiter STR       statement delimiter (default: ;)
      --force               continue after statement errors; exit 1 at the end
      --verbose             print connection and statement details
      --timing              print per-statement timing
  -S, --silent              suppress non-result status, logs and progress
      --show-logs           stream server operation logs to stderr
      --progress MODE       query progress display: auto, always or never
                            (default: auto)

Output options:
      --output-format FMT   table, vertical, markdown (md), csv, tsv, dsv,
                            json or jsonl (default: table)
      --delimiter-for-dsv S field delimiter for dsv format (default: |; supports
                            escapes such as \t and \x01)
  -o, --output-file FILE    write query results to FILE instead of stdout
      --null-string STR     text used for NULL (default: NULL)
      --null-empty          render NULL as an empty string
      --no-header           omit the header row for tabular output
      --show-table-prefix   keep table.column prefixes in column headers
      --max-column-width N  truncate table/vertical/markdown cells to N display
                            cells
      --max-width SPEC      cap total table width to terminal width (auto) or N
                            display cells (0 disables; default: 0)
      --stream              stream table rows instead of buffering the result
      --binary-format FMT   text, base64 or hex (default: base64)

REPL options:
      --history-file FILE   history file (default: ~/.hive-go_history)
      --no-history          disable history
      --color MODE          SQL syntax highlighting: auto, always or never
                            (default: auto; NO_COLOR disables it)

Other:
  -h, --help                print this help and exit
  -v, --version             print the version and exit

Compatibility shim:
  shim install              create a 'hive' symlink pointing to hive-go
  shim uninstall            remove a 'hive' symlink managed by hive-go
  shim status               show 'hive' shim status and PATH resolution

Environment:
  HIVE_SERVER2_URL, HIVE_CONNECTION, HIVE_HOST, HIVE_PORT, HIVE_DATABASE,
  HIVE_USER, HIVE_PASSWORD, HIVE_PROXY_USER, HIVE_AUTH, HIVE_TRANSPORT,
  HIVE_HTTP_PATH, HIVE_SSL, HIVE_SSL_CA, HIVE_SSL_INSECURE, HIVE_PROTOCOL,
  HIVE_FETCH_SIZE, HIVE_OUTPUT_FORMAT, HIVE_DELIMITER_FOR_DSV,
  HIVE_SHOW_LOGS, HIVE_PROGRESS, HIVE_CONF_DIR, HIVE_HOME, BEELINE_CONF_DIR,
  NO_COLOR

Exit codes:
  0 success, 1 SQL/connection error, 2 usage error, 130 interrupted
`

func printUsage(w io.Writer) {
	fmt.Fprint(w, usageText)
	fmt.Fprintf(w, "\nInteractive help:\n")
	fmt.Fprintf(w, "  Offline:     hive-go help [topic]\n")
	fmt.Fprintf(w, "  In session:  !help [topic], !h, !?, !hints, help [topic], help(\"topic\")\n")
	fmt.Fprintf(w, "%s\n", wrapHelpText("  Topics: "+strings.Join(helpTopicNames(), ", "), helpWrapWidth))
}
