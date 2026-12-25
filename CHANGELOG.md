# Changelog

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

## [0.8.1] - 2026-12-25

### Added

- `!edit [file]` meta command (alias: `!e`) to open the last executed SQL
  statement (preserving its original multi-line formatting) or a specified file
  in `$VISUAL` / `$EDITOR` (falling back to `vi` on Unix/macOS and `notepad` on
  Windows) and execute it after saving. Empty or unchanged buffers are skipped,
  queued `SIGINT` from interactive editors is drained before execution, and
  edited SQL is recorded in REPL history.

### Changed

- Multi-line SQL statements in the interactive REPL are now collapsed into a
  single history entry when completed instead of saving each line separately,
  so pressing Up recalls and re-runs the entire statement in one step. Inline
  `--` comments are stripped safely, multi-line block comments fold cleanly,
  literal newlines inside quoted string literals are escaped as `\n`/`\r`, and
  aborted multi-line buffers (`!reset` or `Ctrl-C`) are not saved to history.

## [0.8.0] - 2026-12-22

### Added

- Offline `hive-go help [topic]` subcommand that prints the command overview or
  focused topic help to stdout (exit 0; unknown topics or extra arguments write
  to stderr and exit 2) without connecting to HiveServer2 or loading `.hiverc`.
- In-session interactive help (`!help [topic]`, `!h [topic]`, `!? [topic]`,
  bare `help [topic]`, and `help()` / `help("topic")` / `help('topic')` when
  the SQL buffer is empty) backed by the same single-source command and topic
  registry, with 80-column display-width wrapping on stderr (sending no server
  queries and never touching stdout, `!record`, or `!script`). Malformed
  `help(...)` calls fail locally with usage guidance instead of being sent as
  SQL.
- Seven focused help topics (`connect`, `describe`, `output`, `script`, `set`,
  `shell`, `sql`), each with usage, notes, copyable examples, and related
  topics.
- `!hints` meta command (included in `!help` overview, `shell` topic, and Tab
  completion) and one-time first-run interactive TTY REPL onboarding checklist
  on stderr, persisted at `<user-config-dir>/hive-go/seen-hints` (`0700`/`0600`)
  with silent degradation when unwritable and suppression under `-S/--silent`
  and non-interactive modes.
- Edit-distance spell suggestions (`Did you mean ...?`) for unknown `!` meta
  commands and unknown help topics (in both in-session help and offline
  `hive-go help <topic>`), breaking ties by distance, primary name over alias,
  and lexicographical order.
- One-line `Hint: run !help <topic> ...` pointers attached to local meta-command
  validation errors (`!outputformat`, `!set`, `!connect`, `!describe`, `!run`,
  `!sh`, etc.) without intercepting HiveServer2 SQL errors or altering exit
  codes.
- Tab completion for `!help`/`!h`/`!?`/`help` topic names and `!hints`, plus an
  `Interactive help:` section in `hive-go --help`.
- Linux `.deb` and `.rpm` packages (`amd64` and `arm64`) built with nFPM
  (`nfpm.yaml`), attached to GitHub Releases with SHA-256 checksums, and
  published to Gemfury.
- Detailed bilingual documentation guides under `docs/` (`configuration`,
  `repl-and-help`, `scripts-and-output`, `go-library`, `development`).

### Changed

- Unknown meta-command errors now suggest
  `try !help for all commands, or !help <topic>` and include a `Did you mean`
  line when a close command exists.
- Interactive REPL startup replaces the repeated single-line hint with the
  one-time first-run `!hints` checklist.
- Streamlined `README.md` and `README.zh-CN.md` to highlight core advantages
  over the official `hive`/Beeline CLI, quick start, and links to `docs/`.

## [0.7.0] - 2026-12-17

### Added

- Built-in compatibility shim management: `hive-go shim install [--dir DIR] [--force]`,
  `hive-go shim uninstall [--dir DIR]`, and `hive-go shim status [--dir DIR]`
  to create, inspect, and safely remove a `hive` symlink pointing to `hive-go`
  with conflict protection, PATH resolution diagnostics, and stable entry-path
  tracking across Homebrew Cellar upgrades.
- Chinese README (`README.zh-CN.md`) with language switcher and Go Reference
  badge.

### Changed

- **Breaking:** The installed CLI binary, CLI Go submodule, and release archives
  are renamed from `hive` / `cmd/hive` / `hive-<tag>-<os>-<arch>.*` to
  `hive-go` / `cmd/hive-go` / `hive-go-<tag>-<os>-<arch>.*` so `hive-go` can
  coexist safely with the official Java Hive CLI. Install with
  `go install github.com/wgzhao/hive-go/cmd/hive-go@latest`.
  To continue invoking it as `hive`, use `alias hive=hive-go`,
  `hive-go shim install`, or (on Homebrew) prepend
  `$(brew --prefix hive-go)/libexec/compat` to `PATH`.
- `--version`, error prefixes, and the REPL prompt now identify the tool as
  `hive-go` even when invoked through a `hive` shim.

## [0.6.0] - 2026-12-11

### Added

- Importable Go library API (`go get github.com/wgzhao/hive-go`): `ParseDSN`
  for `hive2://`, `hive://`, and `jdbc:hive2://` URLs, plus `Client.Ping`,
  `Client.Exec`, and `Client.IsClosed`.
- Standard `database/sql` driver in the `driver` subpackage:
  `sql.Open("hive", dsn)` or `sql.OpenDB(driver.NewConnector(cfg))`, with
  column type metadata, `driver.ErrBadConn` classification, and lexer-aware
  `?` parameter interpolation that ignores placeholders inside string
  literals, quoted identifiers, and comments.
- Typed `Value` accessors (`Bool`, `Int64`, `Float64`, `Bytes`, `Any`, and
  `String`) that expose the native Go values decoded from Thrift without
  re-parsing the display text.
- `AuthNoSASL` constant; `AuthNosASL` remains as a deprecated alias.
- Real-server E2E suites for the native library and the `database/sql` driver
  (`make e2e-lib`), wired into CI.

### Changed

- `cmd/hive` is now an independent Go submodule
  (`github.com/wgzhao/hive-go/cmd/hive`), so library consumers depend only on
  `apache/thrift`. The `hiveconf` and `sqlsplit` packages moved under
  `cmd/hive/internal`. Install the CLI with
  `go install github.com/wgzhao/hive-go/cmd/hive@latest`.
- Release tags now warm the Go module proxy so new versions appear on
  pkg.go.dev promptly.

## [0.5.0] - 2026-12-10

### Added

- `markdown` output format (alias `md`) that renders a GitHub-Flavored Markdown
  pipe table: numeric columns are right-aligned (`--:`), `|` and `\` are
  escaped, and embedded newlines become `<br>`. `--no-header` omits the header
  and separator rows for appending to an existing table, and
  `--max-column-width`/`--max-width` apply to markdown cells. With `--stream`,
  the first 1000 rows are buffered and later rows are appended to the same
  table.

### Changed

- Strip leading `table.` prefixes from column names across all CLI output
  formats by default (while preserving full names whenever stripped column
  names collide, such as in `JOIN`s). Use `--show-table-prefix` or
  `!set tableprefix on` to always show raw server column names.

## [0.4.0] - 2026-12-09

### Added

- Multi-host connection URLs (`hive2://host1[:port],host2[:port]/db`) and
  `Config.Hosts`, tried sequentially in the listed order without ZooKeeper;
  `Connect` updates `Host`/`Port` to the endpoint that succeeded and reports
  the last failure when every endpoint is unreachable.
- HiveServer2 proxy-user impersonation via `--proxy-user`, `HIVE_PROXY_USER`,
  `;hive.server2.proxy.user=...`, and `Config.ProxyUser`.
- Beeline configuration compatibility: defaults from `beeline-site.xml` and
  `beeline-hs2-connection.xml` (`~/.beeline`, `BEELINE_CONF_DIR`,
  `HIVE_CONF_DIR`) and saved connection aliases selected with
  `-c/--connection`, `HIVE_CONNECTION`, or `!connect @<alias>`.
- `dsv` output format with `--delimiter-for-dsv` / `HIVE_DELIMITER_FOR_DSV`
  (default `|`, supporting escapes such as `\t` and `\x01`) and RFC 4180
  quoting when a value contains the delimiter, quotes, or newlines.
- `-o/--output-file` to write query result data to a file instead of stdout.
- `--max-width auto|N` to cap table and vertical output to the terminal width
  or a display-cell budget, plus `!set maxwidth`.
- `HIVE_OUTPUT_FORMAT` as a default output format and `hive.cli.print.header`
  support from `hive-site.xml`, `--hiveconf`, or dynamic `SET`; an explicit
  `--no-header` always wins.
- REPL tab completion for Hive SQL keywords, `!` meta commands, `!set` keys and
  values, `@alias` connections, and lazily cached database/table names that
  refresh on `USE <db>` or `!rehash`.
- Meta commands: `!describe [extended|formatted]`, `!rehash`, `!connect`,
  `!reconnect`, `!sh`, `!script`, and `!reset`; `!set` gained
  `delimiterfordsv` and `maxwidth`.
- `Config.Hosts` and `Config.ProxyUser` in the public Go API.

### Changed

- Multiple hosts in a JDBC-style URL are parsed as failover endpoints instead
  of being rejected.
- `--url` and `--connection` are mutually exclusive.
- An explicit URL `;saslQop=` overrides the `hive.server2.thrift.sasl.qop`
  site default, and `auth-int`/`auth-conf` fail fast in binary SASL mode.
- `hive-site.xml` `hive.server2.thrift.bind.host` is honored; wildcard bind
  addresses (`0.0.0.0`, `::`) fall back to `localhost`.

### Fixed

- `--no-header` is no longer overridden by a later dynamic
  `SET hive.cli.print.header=true`.
- Vertical output with `--max-width` now truncates column names as well as
  values and keeps `name: value` lines within the requested width.

## [0.3.0] - 2026-12-08

### Added

- Pure-Go TLS (`--ssl`, `--ssl-ca`, `--ssl-insecure`, `;ssl=true`,
  `hive.server2.use.SSL`) and HTTP/HTTPS transport (`--transport http`,
  `--http-path`, `;transportMode=http`, `;httpPath=...`,
  `hive.server2.transport.mode`, `hive.server2.thrift.http.port`,
  `hive.server2.thrift.http.path`) using Go's standard library.
- Live server operation log streaming (`--show-logs`, `!logs`, `!set logs`,
  `Config.OperationLogFunc`) via `FetchResults(fetchType=1)` and live query
  progress reporting (`--progress auto|always|never`, `!progress`,
  `!set progress`, `Config.ProgressFunc`) via `TProgressUpdateResp`.
- Dynamic `SET` synchronization for `SET hivevar:...`, `SET hiveconf:...`,
  `SET system:...`, and `SET hive.variable.substitute=true|false`, with
  per-statement variable expansion and `hive-site.xml` seeding for
  `${hiveconf:...}`.
- Classic Hive 3.x CLI compatibility: `-S` short flag for `--silent`,
  `--define K=V` alias for `--hivevar`, repeatable `-e`/`-i`, automatic
  `$HIVE_CONF_DIR/.hiverc` and `~/.hiverc` loading (`--no-hiverc` to skip),
  and bare `quit;`, `exit;`, and `source <file>;` statements without `!`.
- REPL SQL syntax highlighting (`--color auto|always|never`, `NO_COLOR`).

## [0.2.0] - 2026-11-07

### Added

- `--hiveconf K=V` session properties and `--hivevar K=V` client variables,
  with `${hivevar:...}`, `${hiveconf:...}`, `${env:...}` and `${system:...}`
  substitution in scripts and meta commands. Undefined variables are an error;
  `\${...}` escapes a reference.
- `-i/--init-file` for a startup script, `--force` to continue after statement
  errors, and `--delimiter` for multi-character statement terminators.
- `-w/--password-file`, with a warning when the file is accessible by other
  users.
- `;hiveconf:` and `;hivevar:` JDBC URL parameters. Unsupported options such as
  `serviceDiscoveryMode=zooKeeper`, `ssl=true`, `transportMode=http` and
  `principal=...` now fail with an explicit message instead of being ignored.
- `jsonl` output and incremental JSON/JSONL writing.
- `--stream` table output with re-blocking when later rows are wider, so values
  are never silently truncated.
- `--max-column-width`, `--null-empty` and `--binary-format text|base64|hex`.
- Display-width-aware table and vertical formatting for CJK and emoji.
- REPL commands: `!describe`, `!outputformat`, `!delimiter`, `!run`/`!source`,
  `!history`, `!record` and `!dbinfo`; `!set` gained `delimiter` and
  `binaryformat`.
- E2E coverage for variables, init/force/delimiter scripts, streaming tables,
  URL rejection, password files, new formats and the new REPL commands.

### Changed

- BINARY values now render as base64 by default in table, CSV, and TSV output;
  use `--binary-format` to select text, base64, or hex. JSON already used base64.
- Empty JSON result sets render as `[]`.
- Table and vertical column widths use a fixed display width so output is
  locale-independent; CJK and emoji now align correctly.

## [0.1.0] - 2026-11-06

The first public preview. `hive-go` is functional and verified against real
HiveServer2 instances, but it is pre-1.0: CLI flags and the Go API may still
change, and it has not been hardened for every production environment.

### Added

- A pure-Go HiveServer2 client (`package hive`) and the `hive` CLI, with no JVM,
  Hadoop client libraries, CGO, or local Hive installation.
- Direct Thrift `TCLIService` transport with SASL PLAIN for `NONE` and `LDAP`,
  `NOSASL`, protocol V10, and V6 fallback.
- Asynchronous statement execution, status polling, and cancellation through
  the Go context or Ctrl-C, with a reusable session after cancellation.
- Result decoding for blob rowsets (`binaryColumns` via `TCompactProtocol`),
  columnar batches, and legacy row-based batches, including NULL bitmaps,
  Unicode, and embedded newlines/tabs.
- Output formats: Beeline-like table, vertical, RFC 4180 CSV, TSV, and JSON,
  with `--null-string` and `--no-header`.
- Lazy `FetchResults` paging controlled by `--fetch-size`, terminating on an
  empty batch for compatibility with Hive 3's `hasMoreRows` behavior.
- An interactive REPL with history, multi-statement input, `!` meta commands,
  and configurable output, fetch size, verbosity, timing, header, and null text.
- Batch execution with `-e`, `-f` (including `-f -`), and non-TTY stdin, plus
  stable exit codes for success, SQL/connection errors, usage errors, and
  interruption.
- `hive --version` reports the release tag for prebuilt archives and the module
  version embedded by Go for `go install` builds.
- Configuration precedence across flags, URL parameters, `HIVE_*` environment
  variables, `hive-site.xml`, and defaults, with explicit rejection of
  unsupported HTTP/SSL configurations.
- An E2E suite that runs against a real HiveServer2, creates a uniquely named
  temporary database, drops it with `CASCADE`, and writes stdout/stderr/exit,
  `report.txt`, and `report.json` artifacts.

### Verified

- Hive `3.1.0.3.1.4.0-315`, auth `NONE`, protocol V10, against a private
  endpoint.
- Apache Hive `4.0.1` in GitHub Actions, using the official `apache/hive` image
  with embedded Derby and `NONE` auth.
- 5000-row result sets at `--fetch-size 7`, columnar, row-based, and blob
  rowset batches, DECIMAL/DATE/TIMESTAMP and ARRAY/MAP/STRUCT text values,
  protocol V6, and cancellation.
- Cross-compilation for Linux, macOS, and Windows on `amd64` and `arm64` with
  `CGO_ENABLED=0`.

### Known limitations

- No Kerberos/GSSAPI, TLS, HTTP transport, or custom SASL mechanisms. LDAP
  credentials cross the network in cleartext without TLS.
- Complex type metadata is reported as a primitive `ARRAY`/`MAP`/`STRUCT`
  entry rather than the full parameterized type.
- Table, vertical, and JSON output buffer the full result set; CSV and TSV
  stream.
- No SQL parser, autocomplete, or syntax highlighting; statements are sent to
  the server as written.
- Kerberized production clusters are not supported.

### Install

```bash
go install github.com/wgzhao/hive-go/cmd/hive@v0.1.0
```

Prebuilt archives for Linux, macOS, and Windows (`amd64` and `arm64`) are
attached to the release, together with `checksums.txt`.

[Unreleased]: https://github.com/wgzhao/hive-go/compare/v0.8.1...HEAD
[0.8.1]: https://github.com/wgzhao/hive-go/compare/v0.8.0...v0.8.1
[0.8.0]: https://github.com/wgzhao/hive-go/compare/v0.7.0...v0.8.0
[0.7.0]: https://github.com/wgzhao/hive-go/compare/v0.6.0...v0.7.0
[0.6.0]: https://github.com/wgzhao/hive-go/compare/v0.5.0...v0.6.0
[0.5.0]: https://github.com/wgzhao/hive-go/compare/v0.4.0...v0.5.0
[0.4.0]: https://github.com/wgzhao/hive-go/compare/v0.3.0...v0.4.0
[0.3.0]: https://github.com/wgzhao/hive-go/compare/v0.2.0...v0.3.0
[0.2.0]: https://github.com/wgzhao/hive-go/releases/tag/v0.2.0
[0.1.0]: https://github.com/wgzhao/hive-go/releases/tag/v0.1.0
