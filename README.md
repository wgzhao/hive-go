<p align="center">
  <img src="docs/logo.png" width="96" alt="hive-go logo">
</p>

<h1 align="center">hive-go</h1>

<p align="center">
  <strong>A pure-Go HiveServer2 client and CLI.</strong><br>
  Query Apache Hive from a single static binary — no JVM, no Hadoop client<br>
  libraries, no CGO, and no local Hive installation.
</p>

<p align="center">
  <a href="https://github.com/wgzhao/hive-go/actions/workflows/tests.yml"><img alt="Tests" src="https://github.com/wgzhao/hive-go/actions/workflows/tests.yml/badge.svg"></a>
  <a href="https://pkg.go.dev/github.com/wgzhao/hive-go"><img alt="Go Reference" src="https://pkg.go.dev/badge/github.com/wgzhao/hive-go.svg"></a>
  <a href="https://github.com/wgzhao/hive-go/releases/latest"><img alt="Latest release" src="https://img.shields.io/github/v/release/wgzhao/hive-go?sort=semver"></a>
  <a href="LICENSE"><img alt="License: MIT" src="https://img.shields.io/github/license/wgzhao/hive-go"></a>
  <a href="go.mod"><img alt="Go 1.22+" src="https://img.shields.io/github/go-mod/go-version/wgzhao/hive-go"></a>
  <a href="https://github.com/wgzhao/hive-go/releases"><img alt="Platforms: Linux, macOS, Windows" src="https://img.shields.io/badge/platform-linux%20%7C%20macOS%20%7C%20Windows-blue"></a>
</p>

<p align="center">
  <a href="#install">Install</a> ·
  <a href="#quick-start">Quick start</a> ·
  <a href="#why-another-client">Why hive-go</a> ·
  <a href="#configuration">Configuration</a> ·
  <a href="#repl">REPL</a> ·
  <a href="CONTRIBUTING.md">Contributing</a>
</p>

<p align="center">
  <strong>English</strong> · <a href="README.zh-CN.md">简体中文</a>
</p>

<p align="center">
  <img src="docs/demo.png" width="760" alt="hive-go running a SELECT query and printing a table">
</p>

The project and installed command are both called **`hive-go`** (matching
`mongo-go`), so it can safely coexist with the official Java `hive` CLI. If you
want to invoke it as `hive`, use the built-in
[`hive-go shim install`](#using-as-hive-compatibility-shim) command or a shell
alias. It speaks the Thrift `TCLIService` protocol directly, so the machine
running it does not need a JVM, Hadoop client libraries, `hive-jdbc`, or a Hive
installation.

`hive-go` is intentionally narrower than Beeline: it connects, runs SQL, streams
result sets, supports a REPL and scripts, and prints results as tables,
vertical blocks, Markdown tables, CSV, TSV, DSV, or JSON.

## Highlights

- **Zero runtime dependencies.** One statically linked binary; `CGO_ENABLED=0`
  builds work, including cross-compilation.
- **Speaks HiveServer2 natively.** Thrift `TCLIService` over binary or
  HTTP/HTTPS transport, optional TLS, SASL PLAIN (`NONE`/`LDAP`), `NOSASL`, and
  protocol V10 or V6.
- **Script-friendly by design.** Result data goes to stdout (or `-o FILE`),
  diagnostics to stderr, with stable exit codes and eight output formats.
- **A REPL you can live in.** Tab auto-completion, syntax highlighting, history,
  `!` meta commands, multiple statements, and Ctrl-C query cancellation that
  keeps the session usable.
- **Fits an existing cluster.** Reads `hive-site.xml` and `HIVE_*` environment
  variables, with flags taking precedence.
- **Proven against real servers.** The E2E suite runs against Hive 3.1 and 4.0,
  covering columnar, row-based, and blob rowset results.

## Install

### With Go

Requires Go 1.22+:

```bash
go install github.com/wgzhao/hive-go/cmd/hive-go@latest
```

The binary lands in `$(go env GOPATH)/bin` (usually `~/go/bin`). Add that
directory to `PATH` if it is not there already.

### Prebuilt binaries

Tagged releases publish `hive-go-<tag>-<os>-<arch>.tar.gz` for Linux and macOS and
`.zip` for Windows, covering `amd64` and `arm64`. Download the archive for your
platform from [Releases](https://github.com/wgzhao/hive-go/releases), extract
it, and put `hive-go` on `PATH`.

### From source

```bash
make build          # produces ./hive-go
# or
CGO_ENABLED=0 go build -trimpath -o hive-go ./cmd/hive-go
```

Cross-compilation is supported:

```bash
make cross          # linux/darwin/windows, amd64+arm64
```

### Using as `hive` (compatibility shim)

By default the binary is named `hive-go` so you can install and evaluate it
alongside an existing Java `hive` CLI without overwriting scripts or binaries.

When you want to run it as `hive`:

- **Interactive shell only (safest — leaves scripts untouched):**

  ```bash
  alias hive=hive-go
  ```

- **Symlink shim (for both shells and scripts):**

  ```bash
  hive-go shim install              # creates 'hive' symlink next to hive-go
  hive-go shim install --dir ~/.local/bin
  hive-go shim status               # check symlink & PATH resolution
  hive-go shim uninstall            # remove only symlinks managed by hive-go
  ```

  `shim install` refuses to overwrite an existing file or foreign symlink unless
  `--force` is passed. `hive --version` always identifies itself as `hive-go`.

## Go library

`hive-go` can be imported directly as a pure-Go library. The root module depends
only on `github.com/apache/thrift` — the CLI lives in an independent `cmd/hive-go`
submodule so CLI dependencies (`readline`, `getopt`, `runewidth`, `term`) are
not pulled into library consumers.

```bash
go get github.com/wgzhao/hive-go
```

### Standard `database/sql` driver

Import the `driver` subpackage to register the `"hive"` driver with
`database/sql` (standard connection pooling, `Scan`, column type metadata, and
lexer-aware `?` parameter binding):

```go
package main

import (
	"context"
	"database/sql"
	"fmt"
	"log"

	hivedriver "github.com/wgzhao/hive-go/driver"
)

func main() {
	db, err := sql.Open("hive", "hive2://hive@127.0.0.1:10000/default")
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()

	// Or open with programmatic hive.Config via sql.OpenDB(hivedriver.NewConnector(cfg)).
	_ = hivedriver.NewConnector

	var x int64
	var s string
	if err := db.QueryRowContext(context.Background(), "SELECT ?, ?", 1, "hello").Scan(&x, &s); err != nil {
		log.Fatal(err)
	}
	fmt.Println(x, s)
}
```

### Native client

Use `github.com/wgzhao/hive-go` directly when you need per-session control over
operation logs (`OperationLogFunc`), live progress callbacks (`ProgressFunc`),
or streaming `hive.Value` cells with typed accessors (`Bool`, `Int64`,
`Float64`, `Bytes`, `Any`):

```go
cfg, err := hive.ParseDSN("hive2://hive@127.0.0.1:10000/default")
if err != nil {
	log.Fatal(err)
}
client, err := hive.Connect(ctx, cfg)
if err != nil {
	log.Fatal(err)
}
defer client.Close()

if err := client.Ping(ctx); err != nil {
	log.Fatal(err)
}
res, err := client.Execute(ctx, "SELECT 1 AS x, 'hello' AS s")
if err != nil {
	log.Fatal(err)
}
defer res.Close()
```

## Quick start

```bash
# NONE auth. Hive ignores the password but requires a non-empty one; the
# client supplies "x" automatically.
hive-go -u hive2://127.0.0.1:10000/default -n hive \
  -e "SELECT 1 AS x, 'hello' AS s"

# Interactive REPL
hive-go -u hive2://127.0.0.1:10000/default -n hive

# Script file
hive-go -u hive2://127.0.0.1:10000/default -n hive -f query.sql

# Non-TTY stdin
printf 'SELECT 1;\n' | hive-go -u hive2://127.0.0.1:10000/default

# JSON output for another tool
hive-go -u hive2://127.0.0.1:10000/default -n hive \
  --output-format json -e "SELECT * FROM default.demo LIMIT 10"
```

URL forms accepted:

```
hive2://[user[:password]@]host1[:port][,host2[:port]][/database]
hive://[user[:password]@]host[:port][/database]
jdbc:hive2://host:10000/default;auth=NONE
```

Comma-separated host lists perform sequential failover without requiring
ZooKeeper. `;auth=...`, `;transportMode=...`, `;httpPath=...`, `;ssl=...`,
`;hive.server2.proxy.user=...`, and `;hiveconf:...`/`;hivevar:...` parameters
are recognized in `;` or `?` form. Unknown properties are ignored; known
unsupported ones (for example `principal`, `serviceDiscoveryMode`,
`zookeeperNamespace`, and `saslQop=auth-int|auth-conf`) fail with an explicit
error.

## Why another client?

| Tool | Form | Pure Go | CLI | Notes |
|---|---|---|---|---|
| **hive-go** (this project) | HiveServer2 TCLIService client + CLI | yes | yes | No JVM/Hadoop/CGO; focused Hive UX |
| Apache Beeline | Java CLI | no | yes | The reference client; requires JVM + jars |
| `usql` + `gohive/v2` | generic SQL CLI + Go driver | yes | yes | General psql-style tool; Hive is one driver among many |
| `beltran/gohive/v2` | Go `database/sql` driver | yes | no | Library; Kerberos variant uses CGO |
| DBeaver / DataGrip | JDBC GUI | no | GUI | Heavy, JVM-dependent |

The point of this project is a single static binary that behaves like a small
Beeline for the common case: connect to HiveServer2, run SQL, read results.

## Status

**v0.7.0 is the current release.** It renames the CLI binary and independent
`cmd/hive-go` submodule from `hive` to `hive-go` for safe coexistence with the
official Java Hive CLI, and adds the built-in `hive-go shim` command for
managing optional `hive` compatibility symlinks. The root module remains an
importable pure-Go library (`ParseDSN`, typed `Value` accessors, and the
`database/sql` driver) depending only on `apache/thrift`. The client is
functional and verified, but the project is pre-1.0: CLI flags and the Go API
may change, and it has not been hardened for every production environment. See
the [changelog](CHANGELOG.md) for release contents.

Verified end-to-end against a real HiveServer2:

- Hive `3.1.0.3.1.4.0-315`, protocol V10, auth `NONE`
- TLS (binary transport, with and without CA verification), HTTP, and HTTPS
  transport against Hive `4.0.1` over the same query path
- `NONE`, `NOSASL`, and `LDAP` code paths (the E2E suite in this repository was
  run with `NONE`; the other two need a matching endpoint to be exercised)
- columnar results, row-based results, and Hive's blob rowset
  (`binaryColumns` + `TCompactProtocol`)
- 5000-row result sets at `--fetch-size 7`
- NULL bitmaps, Unicode, embedded newlines/tabs, DECIMAL/DATE/TIMESTAMP,
  ARRAY/MAP/STRUCT textual values, protocol V6 fallback, and query cancellation
- session properties and variables, init scripts, `--force`, custom delimiters,
  streaming tables, JSONL, binary formats, and the extended REPL commands

No unit tests are used. The verification mechanism is the E2E suite under
`cmd/hive-go/e2e/`, which talks to a real server and writes a repeatable
artifact directory.

## Authentication

| Mode | Flag | Behavior |
|---|---|---|
| `none` | `--auth none` (default) | SASL PLAIN; the server does not verify the password. The client sends `x` if none is given. |
| `nosasl` | `--auth nosasl` | No SASL handshake; plain Thrift binary transport. |
| `ldap` | `--auth ldap` | SASL PLAIN with the supplied username/password. |

**Security note:** enable TLS (`--ssl`, `;ssl=true`, or `--ssl-ca`) when using
LDAP authentication so credentials are not sent in cleartext.

Kerberos, ZooKeeper service discovery, and custom SASL mechanisms remain out of
scope for now.

## Transport and TLS

```bash
# Binary transport over TLS
hive -u "hive2://127.0.0.1:10000/default;ssl=true" --ssl-ca ca.pem -e "SELECT 1"

# HTTP / HTTPS transport (e.g. behind Apache Knox or an ingress controller)
hive -u "jdbc:hive2://127.0.0.1:10001/default;transportMode=http;httpPath=cliservice;ssl=true" \
  -n alice -w ~/.hive-pass -e "SELECT 1"
```

- `--transport binary|http` (or `;transportMode=http` in `--url`, or
  `hive.server2.transport.mode` in `hive-site.xml`). Default port is `10000`
  for binary and `10001` for HTTP; `--http-path` defaults to `cliservice`.
- `--ssl` (or `;ssl=true` or `hive.server2.use.SSL=true`) enables TLS 1.2+
  using Go's standard `crypto/tls`. `--ssl-ca FILE` loads a PEM CA bundle;
  `--ssl-insecure` skips certificate verification for self-signed endpoints.

## Configuration

Precedence (highest first):

1. command-line flags
2. values in `--url` (or `-c/--connection` alias)
3. environment variables
4. `beeline-hs2-connection.xml` / `beeline-site.xml` (`~/.beeline`,
   `BEELINE_CONF_DIR`, `HIVE_CONF_DIR`)
5. `hive-site.xml` (`HIVE_CONF_DIR`, then `$HIVE_HOME/conf`)
6. defaults (`localhost:10000`, `none`)

Environment variables:

```
HIVE_SERVER2_URL  HIVE_URL  HIVE_CONNECTION
HIVE_HOST  HIVE_PORT  HIVE_DATABASE  HIVE_USER  HIVE_PASSWORD  HIVE_PROXY_USER
HIVE_AUTH  HIVE_TRANSPORT  HIVE_HTTP_PATH
HIVE_SSL  HIVE_SSL_CA  HIVE_SSL_INSECURE
HIVE_PROTOCOL  HIVE_FETCH_SIZE  HIVE_OUTPUT_FORMAT  HIVE_DELIMITER_FOR_DSV
HIVE_SHOW_LOGS  HIVE_PROGRESS
HIVE_CONF_DIR  HIVE_HOME  BEELINE_CONF_DIR  NO_COLOR
```

`hive-site.xml` is read for `hive.server2.thrift.bind.host`,
`hive.server2.thrift.port`, `hive.server2.thrift.http.port`,
`hive.server2.thrift.http.path`, `hive.server2.authentication`,
`hive.server2.transport.mode`, `hive.server2.use.SSL`, and
`hive.server2.thrift.sasl.qop` (failing fast if `auth-int` or `auth-conf` is
required in binary SASL mode), and all properties are seeded into
`${hiveconf:...}` lookup.

Saved connection aliases from `beeline-site.xml` (`beeline.hs2.jdbc.url.<name>`)
can be selected with `-c/--connection <name>` or `!connect @<name>`, and default
connection properties in `beeline-hs2-connection.xml` (`beeline.hs2.connection.*`)
are loaded automatically.

## Scripts and variables

```bash
hive ... -i init.sql -f report.sql          # init script, then the main script
hive ... --force -f cleanup.sql             # keep going after errors; exit 1
hive ... --delimiter ';;' -f statements.sql
hive ... --hivevar day=2026-11-07 \
        --hiveconf hive.exec.parallel=true \
        -e 'SELECT * FROM events WHERE dt = "${hivevar:day}"'
```

- `--hiveconf K=V` sets a Hive session configuration property. `--hivevar K=V`
  (or Hive 3.x alias `--define K=V`) defines a client-side variable. Both
  options may be repeated.
- `${hivevar:name}`, `${hiveconf:name}`, `${env:NAME}` and `${system:name}` are
  substituted per statement before execution. A bare `${name}` means a hivevar.
  Undefined variables are an error; write `\${...}` for a literal reference.
  Successful `SET hivevar:...`, `SET hiveconf:...`, `SET system:...`, and
  `SET hive.variable.substitute=true|false` statements update client-side
  substitution state automatically.
- `-e/--execute` and `-i/--init-file` may be repeated. When `-i` is not passed,
  `$HIVE_CONF_DIR/.hiverc` and `~/.hiverc` are loaded automatically unless
  `--no-hiverc` is set.
- Classic Hive CLI statements `quit;`, `exit;`, and `source <file>;` are
  handled client-side without requiring the `!` prefix. `-S/--silent`
  suppresses status messages, operation logs, and progress output.
- `--show-logs` streams server operation logs (`FetchResults(fetchType=1)`) to
  stderr; `--progress auto|always|never` controls live query progress display
  on stderr (default `auto`: in-place progress on TTY stderr when not silent).
- `--force` continues after statement errors and exits 1 at the end.
  `--delimiter` accepts a multi-character terminator outside quotes and
  comments.
- `-w/--password-file` reads the password from a file (the file must not also
  be passed with `-p`). A warning is printed when the file is accessible by
  other users.
- Unsupported JDBC URL options such as `serviceDiscoveryMode=zooKeeper` and
  `principal=...` are rejected with an explicit error. `;transportMode=`,
  `;httpPath=`, `;ssl=`, `;hiveconf:KEY=VALUE`, and `;hivevar:NAME=VALUE` URL
  parameters are accepted.

## Output

```bash
hive ... --output-format table       # default, Beeline-like borders
hive ... --output-format vertical
hive ... --output-format markdown    # GitHub-Flavored Markdown table (alias: md)
hive ... --output-format csv
hive ... --output-format tsv
hive ... --output-format dsv --delimiter-for-dsv '|'   # custom delimiter (e.g. '\x01')
hive ... --output-format json
hive ... --output-format jsonl       # one JSON object per line
hive ... -o results.csv              # write query results directly to a file
hive ... --no-header --null-string '<null>'
hive ... --show-table-prefix         # keep table.column prefixes in headers
hive ... --null-empty --max-column-width 40
hive ... --max-width auto            # cap table width to terminal width (or N cells)
hive ... --stream                    # stream table rows instead of buffering
hive ... --binary-format hex         # text, base64 (default) or hex
```

- Result data goes to stdout (or the file given by `-o/--output-file`); status,
  errors, info, and timing go to stderr.
- `HIVE_OUTPUT_FORMAT` sets the default output format, and
  `hive.cli.print.header` (via `hive-site.xml`, `--hiveconf`, or dynamic `SET`)
  toggles column headers unless `--no-header` is set.
- Leading `table.` prefixes returned by HiveServer2 (e.g. `table.column` from
  `SELECT *`) are stripped in all CLI output formats by default; when two
  columns would collide after stripping (such as `a.id` and `b.id` in a `JOIN`),
  both keep their full server-provided names. Pass `--show-table-prefix` (or
  `!set tableprefix on`) to always show the raw server column names. The Go
  library (`hive.Column.Name`) always preserves the raw server names.
- `markdown` (alias `md`) renders a GitHub-Flavored Markdown pipe table ready
  to paste into documents, right-aligning numeric columns (`--:`), escaping `|`
  and `\`, and replacing embedded newlines with `<br>`. Inline Markdown and raw
  HTML in cell values are left unescaped to keep raw output readable. With
  `--no-header`, both the header and separator rows are omitted, producing
  pipe-delimited rows for appending to an existing Markdown table rather than a
  standalone GFM table.
- `dsv` formats delimiter-separated values using `--delimiter-for-dsv` (default
  `|`, supporting escapes like `\t` and `\x01`) with RFC 4180 double-quote
  escaping when a cell contains the delimiter, quotes, or newlines.
- `--max-width auto` caps total interactive table/vertical width to the
  terminal width via `term.GetSize` (or pass a positive integer `N` to cap to
  `N` display cells). Each table column keeps at least one cell of content, so
  values smaller than `1 + 4*columns` cannot be honored with the ASCII border
  style (and vertical `name: value` lines have a minimum of 4 cells).
- Table/vertical/TSV escape control characters visibly (`\n`, `\t`, `\r`, `\\`).
  Column widths use terminal display width, so CJK and emoji align correctly.
  Ambiguous-width characters count as one cell so layout is locale-independent.
- CSV follows RFC 4180 quoting and keeps embedded newlines inside quoted fields.
- JSON preserves NULL as `null`, booleans as booleans, integer/float values as
  numbers, and binary values as base64 by default. JSON and JSONL are written
  incrementally. HiveServer2 returns DECIMAL, DATE, TIMESTAMP, CHAR/VARCHAR,
  and complex values (ARRAY/MAP/STRUCT) as strings, so those remain JSON
  strings; this avoids precision loss and matches the server representation.
- Table, vertical, and markdown output buffer the result for optimal column
  widths. With `--stream`, table and markdown output buffer the first 1000 rows
  and then write rows as they arrive; for `table`, a wider later value starts a
  new table block instead of truncating, while `markdown` keeps a single table
  and writes wider cells untruncated unless `--max-column-width` or
  `--max-width` is set.
- `--max-column-width` truncates table/vertical/markdown cells to a display
  width and applies only to those formats; CSV, TSV, DSV, JSON and JSONL are
  never truncated.
- `--fetch-size` controls rows per `FetchResults` call (default 1000). The client
  keeps fetching until the server returns an empty batch; Hive 3 has been
  observed to return `hasMoreRows=false` while more rows exist, so
  `hasMoreRows` alone is not used as the termination condition.

## REPL

Prompt: `hive-go (database)> `; continuation lines use `      -> `.
On the first interactive TTY REPL startup (without `-S/--silent`), `hive-go`
prints a short "Next steps:" quick-start checklist on stderr and records a
marker at `<user-config-dir>/hive-go/seen-hints` so later sessions stay quiet
(run `!hints` anytime to repeat it, or delete the marker to re-enable it).
History defaults to `~/.hive-go_history` (use `--no-history` to disable).
Tab auto-completion covers Hive SQL keywords, `!` meta commands, `!help`/`help`
topics, `!set` keys/values, saved `@alias` connections, and lazily cached
database/table names (refreshed automatically on `USE <db>` or on demand via
`!rehash`).
SQL input is syntax-highlighted using the Hive 3.1/4.0 keyword set. Coloring is
enabled automatically on a terminal (disable with `--color=never` or
`NO_COLOR=1`); meta commands (`!...`) are highlighted too. Highlighting never
affects batch output, the history file, or the SQL sent to the server.

### Interactive help

- **Offline (no connection required):** run `hive-go help [topic]` to print the
  command overview or a topic to stdout without connecting to HiveServer2 or
  loading `.hiverc`/init files (unknown topics or extra arguments write to
  stderr and exit 2). Use `hive-go --help` for CLI flag reference.
- **In a session (REPL or scripts):** run `!help`, `!h`, `!?`, bare `help`, or
  `help()` / `help("topic")` / `help('topic')` (case-insensitive; bare and
  call forms accept an optional trailing `;` and are only recognized when the
  SQL buffer is empty) to print the same grouped overview or topic help to
  stderr without sending any HiveServer2 queries. Run `!hints` at any time to
  repeat the short quick-start checklist. Mistyped `!` commands and help topics
  suggest the closest match (`Did you mean ...?`), and local meta-command
  validation errors include a one-line `Hint: run !help <topic> ...` pointer:

- `connect` — connection URLs, auth/transport/TLS, `-c` aliases, `!connect`, `!reconnect`, `!dbinfo`, password precedence
- `describe` — `!schemas`, `!tables [pattern]`, `!describe`/`!columns`, `!rehash`, `!dbinfo`
- `output` — all 8 output formats, NULL/header/width/binary options, `--stream`, `-o`, `!record`
- `script` — `-e`/`-f`/`-f -`, `-i`/`.hiverc`/`--no-hiverc`, `!run`/`!source`, `--force`, exit codes
- `set` — `!set` keys/values and shortcut commands (`!outputformat`, `!delimiter`, `!fetchsize`, `!verbose`, `!timing`, `!logs`, `!progress`)
- `shell` — full `!` meta-command quick reference, Tab completion, history, highlighting, `!sh`, `!reset`, `!quit`
- `sql` — delimiters, multi-line input, Ctrl-C cancellation, `${...}` variables, `USE`, `SET`, `source`, `quit`/`exit`

Help output is plain text wrapped to 80 display columns. Inside a session, it
writes to stderr without issuing server queries, never pollutes stdout,
`!record`, or `!script`, works after query errors or cancellation without
changing session state, and is not suppressed by `-S/--silent`.

Meta commands:

```
!schemas                         SHOW DATABASES
!tables [pattern]                SHOW TABLES [LIKE 'pattern']
!describe [extended|formatted] T DESCRIBE [EXTENDED|FORMATTED] T (alias: !columns)
!rehash                          refresh tab-completion database/table cache
!connect <url|@alias> [u] [p]    connect to another HiveServer2 endpoint
!reconnect                       reconnect the current HiveServer2 session
!sh <command>                    run a local shell command
!outputformat FMT                table, vertical, markdown, md, csv, tsv, dsv, json or jsonl
!delimiter STR                   set the statement delimiter (default ;)
!run <file>                      execute a script (alias: !source)
!history                         show command history
!hints                           show the quick-start next-steps checklist
!record [file|off]               record result output to a file
!script [file|off]               record executed SQL statements to a file
!reset                           clear the current multi-line SQL buffer
!dbinfo                          show server, protocol and authentication details
!set                             show settings
!set outputformat csv
!set delimiterfordsv |
!set maxwidth auto|0|N
!set fetchsize 500
!set verbose on|off
!set timing on|off
!set logs on|off
!set progress on|off
!set header on|off
!set tableprefix on|off
!set nullstring <s>
!set delimiter STR
!set binaryformat text|base64|hex
!fetchsize [N]
!verbose [on|off]
!timing [on|off]
!logs [on|off]
!progress [on|off]
!help [topic]                    show overview or topic help (aliases: !h, !?; also help [topic] / help("topic"))
!quit                            exit (aliases: !q, !exit; also quit;/exit;)
```

SQL statements end with `;` (or the delimiter set with `--delimiter`).
Multiple statements in one line/file work. The splitter understands
single/double quotes, backticks, `--` comments, `/* */` comments, backslash
escapes, and doubled quotes.

Ctrl-C cancels the running query through `CancelOperation` and returns to the
prompt. In batch mode it exits with status 130. The session remains usable after
cancellation.

## Exit codes

| Code | Meaning |
|---|---|
| 0 | success |
| 1 | SQL, connection, or I/O error |
| 2 | usage/configuration error |
| 130 | interrupted/canceled |

## E2E tests

`make e2e` runs both the CLI E2E suite (`make e2e-cli`) and the Go library /
`database/sql` driver E2E suite (`make e2e-lib`, executed with `-race`). Each
suite creates a uniquely named temporary database, runs real-server cases, and
drops the database at the end. Both refuse to run unless `HIVE_ALLOW_DDL=1` is
set.

```bash
HIVE_HOST=127.0.0.1 \
HIVE_PORT=10000 \
HIVE_AUTH=none \
HIVE_USER=hive \
HIVE_ALLOW_DDL=1 \
make e2e          # or make e2e-cli / make e2e-lib
```

Replace `HIVE_HOST`/`HIVE_PORT` with your endpoint. In the verified
environment, the Hive user must be `hive` (or another user with write access to
the HDFS warehouse); the default OS user cannot create tables in the managed
warehouse. The test database is created with `LOCATION '/tmp/<db>'` so the test
user owns the data and `DROP DATABASE ... CASCADE` removes it.

`E2E_SLOW=1` adds the cancellation case. `UPDATE_GOLDEN=1` regenerates golden
files from the current server output.

The `Tests` GitHub workflow runs the same suite against the official
`apache/hive:4.0.1` image started on the runner (embedded Derby metastore,
`NONE` auth, local MR engine); its per-case artifacts are attached to the
workflow run. The verified private endpoint is not reachable from hosted
runners, so runs against other servers remain manual or belong on a
self-hosted runner.

Artifacts are written to `cmd/hive-go/e2e/artifacts/<UTC timestamp>_<pid>/`:

```
env.txt            host/port/auth/user/version, no password
commands.log       commands executed
cases/<name>/      cmd, stdout, stderr, exit, diff/failure
report.txt         PASS/FAIL summary
report.json        machine-readable summary
cleanup.stdout     cleanup result (including remaining_databases=0)
```

## Protocol notes

The implementation uses Apache Thrift `TCLIService` generated from Hive 4.0.0's
IDL and the Thrift Go runtime `v0.19.0`.

- `OpenSession` requests protocol V10; `--protocol v6` forces V6.
- NONE/LDAP perform a SASL PLAIN handshake (Thrift status byte + 4-byte
  big-endian length framing), then reuse the stock `TFramedTransport`.
- NOSASL uses `TBufferedTransport` with no SASL framing.
- Query execution is asynchronous; the client polls `GetOperationStatus` with
  backoff and cancels via `CancelOperation` when the context is canceled.
- Result batches are decoded in this order: blob `binaryColumns`
  (TCompactProtocol), columnar `columns`, then legacy `rows`.
- NULL bitmaps use `nulls[i/8] & (1 << (i%8)) != 0`.
- Hive returns TIMESTAMP, DATE, DECIMAL, CHAR/VARCHAR, INTERVAL, ARRAY, MAP, and
  STRUCT values as strings in practice; the client prints them as returned.

## Code generation

Generated files are committed, so a normal build does not need the Thrift
compiler. To regenerate:

```bash
sudo apt-get install thrift-compiler   # 0.19.0
make generate
```

The IDL is `internal/tcliservice/TCLIService.thrift` (Apache Hive 4.0.0).

## Limitations

- No Kerberos/GSSAPI, ZooKeeper service discovery, or custom SASL mechanisms.
- Complex type metadata from HiveServer2 is a primitive `ARRAY`/`MAP`/`STRUCT`
  entry, so the CLI displays those names rather than `ARRAY<STRING>`.
- Table, vertical, and markdown output buffer the full result set unless
  `--stream` is used; CSV, TSV, DSV, JSON and JSONL stream.
- No SQL parser; statements are sent to the server as written.
- No Kerberos means this cannot connect to most Kerberized production clusters.

## Community and contributing

- **Questions and ideas:** use
  [GitHub Discussions](https://github.com/wgzhao/hive-go/discussions).
- **Bugs and feature requests:** open an issue; the templates ask for the
  version, server details, and a reproduction.
- **Security reports:** do not open a public issue. Follow
  [SECURITY.md](SECURITY.md).
- **Pull requests:** read [CONTRIBUTING.md](CONTRIBUTING.md) first. The project
  is verified by E2E tests against a real HiveServer2, not unit tests, and all
  participants are expected to follow the
  [Code of Conduct](CODE_OF_CONDUCT.md).

## License

MIT. See `LICENSE`. The TCLIService IDL is Apache-2.0; see `NOTICE`.
