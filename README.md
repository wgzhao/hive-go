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
  <a href="#why-hive-go-vs-official-hive--beeline">Why hive-go</a> ·
  <a href="#install">Install</a> ·
  <a href="#quick-start">Quick start</a> ·
  <a href="#documentation">Docs</a> ·
  <a href="CONTRIBUTING.md">Contributing</a>
</p>

<p align="center">
  <strong>English</strong> · <a href="README.zh-CN.md">简体中文</a>
</p>

<p align="center">
  <img src="docs/demo.png" width="760" alt="hive-go running a SELECT query and printing a table">
</p>

## Why `hive-go` vs. official `hive` / Beeline?

Official `hive` and Beeline require a JVM, hundreds of megabytes of Hadoop/Hive
JARs, and several seconds just to print a prompt. `hive-go` speaks Thrift
`TCLIService` directly from one static Go binary — so it starts instantly,
drops straight into existing clusters, and gives you a modern terminal workflow.

| Capability | **hive-go** | Official `hive` / Beeline |
|---|---|---|
| **Runtime & footprint** | Single static binary (`CGO_ENABLED=0`); no JVM, Hadoop, or Hive install | Requires JVM + Hadoop/Hive JARs |
| **Startup latency** | Instant (milliseconds) | Multi-second JVM & classpath bootstrap |
| **REPL experience** | SQL syntax highlighting, lazy DB/table/keyword/`!` Tab completion, Ctrl-C cancel without killing the session | No syntax highlighting; basic completion |
| **Interactive help** | Offline `hive-go help [topic]`, in-session `!help`/`!hints`/`help("t")`, spell suggestions (`Did you mean ...?`), and `Hint:` pointers on local errors | Flat `!help` wall of text; no spell suggestions or contextual hints |
| **Output & pipelines** | 8 formats (`table`, `vertical`, `markdown`/`md`, `csv`, `tsv`, `dsv`, `json`, `jsonl`), auto-width, smart `table.column` prefix stripping, strict stdout/stderr isolation, `-o FILE` | No GFM Markdown or JSONL; noisy JVM/log lines often mix into output |
| **Cluster compatibility** | Reads `hive-site.xml`, `beeline-site.xml` (`-c`), `.hiverc`, `HIVE_*` env vars, multi-host failover, and classic `source`/`quit;`/`exit;` | Native |
| **Go SDK** | Built-in zero-CLI-dep Go library + standard `database/sql` driver | None |

## Standout Features

- **Zero-friction drop-in:** Coexists safely alongside Java `hive` as `hive-go`, or run `hive-go shim install` to manage a `hive` compatibility symlink.
- **Native HiveServer2 protocol:** Binary and HTTP/HTTPS transport, TLS 1.2+, SASL PLAIN (`NONE`/`LDAP`) and `NOSASL`, protocol V10/V6, and columnar/row/blob rowset decoding — verified E2E against Hive 3.1 and 4.0.
- **Built for scripts & humans alike:** Clean stdout for data (`jq`, pipes, `-o results.csv`), stderr for live operation logs (`--show-logs`), in-place progress (`--progress`), and stable exit codes (`0`/`1`/`2`/`130`).
- **Context-aware REPL:** First-run `!hints` onboarding, typo suggestions (`!histroy` → `Did you mean !history?`), CJK/emoji-aligned tables, and `--stream` mode for large result sets.

## Install

```bash
# With Go 1.22+
go install github.com/wgzhao/hive-go/cmd/hive-go@latest
```

- **Prebuilt binaries:** Download `tar.gz` (Linux/macOS) or `zip` (Windows) for `amd64`/`arm64` from [Releases](https://github.com/wgzhao/hive-go/releases).
- **Optional `hive` shim:** Run `hive-go shim install` (or `alias hive=hive-go`) to invoke it as `hive`. See [Configuration & Shim](docs/configuration.md#using-as-hive-compatibility-shim).

## Quick Start

```bash
# Run a query (NONE auth automatically supplies a non-empty password)
hive-go -u hive2://127.0.0.1:10000/default -n hive -e "SELECT 1 AS x, 'hello' AS s"

# Launch the interactive REPL (with syntax highlighting, Tab completion, and !help)
hive-go -u hive2://127.0.0.1:10000/default -n hive

# Export directly as GitHub-Flavored Markdown or JSONL
hive-go -u hive2://127.0.0.1:10000/default --output-format md -e "SELECT * FROM demo LIMIT 5"
hive-go -u hive2://127.0.0.1:10000/default --output-format jsonl -e "SELECT * FROM demo LIMIT 5" | jq .

# Use a saved beeline-site.xml alias or inspect help offline without connecting
hive-go -c prod -f report.sql
hive-go help output
```

### As a Go `database/sql` Driver

```go
import (
	"database/sql"
	_ "github.com/wgzhao/hive-go/driver"
)

db, err := sql.Open("hive", "hive2://hive@127.0.0.1:10000/default")
```

The root module depends only on `github.com/apache/thrift` — CLI dependencies stay isolated in `cmd/hive-go`. See the [Go Library Guide](docs/go-library.md).

## Documentation

| Guide | What's inside |
|---|---|
| [Configuration, Connection & Auth](docs/configuration.md) | URLs, multi-host failover, `NONE`/`NOSASL`/`LDAP`, HTTP & TLS, `hive-site.xml`, `beeline-site.xml`, env vars, `hive-go shim` |
| [Interactive REPL & Help System](docs/repl-and-help.md) | Tab completion, syntax highlighting, `!help` / `!hints` / `help()`, spell suggestions, and full `!` meta-command reference |
| [Scripts, Variables & Output Formats](docs/scripts-and-output.md) | `-e`/`-f`/`-i`/`.hiverc`, `--hivevar`/`--hiveconf`, `--show-logs`, `--progress`, all 8 output formats, `--stream`, exit codes |
| [Go Library & `database/sql` Driver](docs/go-library.md) | `database/sql` driver, native `hive.Client`, typed `hive.Value` accessors, operation logs, and progress callbacks |
| [Development, E2E Tests & Protocol](docs/development.md) | Building from source, real-server E2E suites (`make e2e`), Thrift protocol notes, code generation, and limitations |

## Status & Limitations

`hive-go` is pre-1.0 (latest release in [CHANGELOG.md](CHANGELOG.md)) and verified end-to-end against Apache Hive 3.1 and 4.0. Kerberos/GSSAPI, ZooKeeper service discovery, and custom SASL mechanisms are not currently supported.

## Community & License

- **Discussions & issues:** [GitHub Discussions](https://github.com/wgzhao/hive-go/discussions) · [Issues](https://github.com/wgzhao/hive-go/issues)
- **Contributing & security:** [CONTRIBUTING.md](CONTRIBUTING.md) · [SECURITY.md](SECURITY.md) · [CODE_OF_CONDUCT.md](CODE_OF_CONDUCT.md)
- **License:** MIT ([LICENSE](LICENSE)); `TCLIService` IDL is Apache-2.0 ([NOTICE](NOTICE)).
