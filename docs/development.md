**English** · [简体中文](development.zh-CN.md) · [← Back to README](../README.md)

# Development, Testing & Protocol Notes

## Building from Source

```bash
make build          # produces ./hive-go
# or
CGO_ENABLED=0 go build -trimpath -o hive-go ./cmd/hive-go
```

Cross-compilation for Linux, macOS, and Windows (`amd64` + `arm64`):

```bash
make cross
```

## End-to-End (E2E) Tests

No unit tests are used. The project verifies behavior with E2E suites against a real HiveServer2: `make e2e` runs both the CLI E2E suite (`make e2e-cli`) and the Go library / `database/sql` driver E2E suite (`make e2e-lib`, executed with `-race`). Each suite creates a uniquely named temporary database, runs cases against a real server, and drops the database at the end. Both require `HIVE_ALLOW_DDL=1`.

```bash
HIVE_HOST=127.0.0.1 \
HIVE_PORT=10000 \
HIVE_AUTH=none \
HIVE_USER=hive \
HIVE_ALLOW_DDL=1 \
make e2e          # or make e2e-cli / make e2e-lib
```

- Replace `HIVE_HOST`/`HIVE_PORT` with your endpoint. In the verified environment, the Hive user must be `hive` (or another user with write access to the HDFS warehouse). The test database is created with `LOCATION '/tmp/<db>'` so `DROP DATABASE ... CASCADE` cleans it up completely.
- `E2E_SLOW=1` adds the query cancellation case. `UPDATE_GOLDEN=1` regenerates golden files from the current server output.
- The `Tests` GitHub workflow starts the official `apache/hive:4.0.1` image on the runner (embedded Derby metastore, `NONE` auth, local MR engine) and runs the same E2E suite, uploading per-case artifacts to the workflow run.

Artifacts are written to `cmd/hive-go/e2e/artifacts/<UTC timestamp>_<pid>/`:

```text
env.txt            host/port/auth/user/version, no password
commands.log       commands executed
cases/<name>/      cmd, stdout, stderr, exit, diff/failure
report.txt         PASS/FAIL summary
report.json        machine-readable summary
cleanup.stdout     cleanup result (including remaining_databases=0)
```

### Verified Coverage

Verified end-to-end against real HiveServer2 instances:

- Hive `3.1.0.3.1.4.0-315`, protocol V10, auth `NONE`
- TLS (binary transport, with and without CA verification), HTTP, and HTTPS transport against Hive `4.0.1`
- `NONE`, `NOSASL`, and `LDAP` code paths (the repository E2E suite runs with `NONE`; the other two require a matching endpoint)
- Columnar results, row-based results, and Hive's blob rowset (`binaryColumns` + `TCompactProtocol`)
- 5000-row result sets at `--fetch-size 7`
- NULL bitmaps, Unicode, embedded newlines/tabs, DECIMAL/DATE/TIMESTAMP, ARRAY/MAP/STRUCT textual values, protocol V6 fallback, and query cancellation
- Session properties and variables, init scripts, `--force`, custom delimiters, streaming tables, JSONL, Markdown, DSV, binary formats, interactive help, and extended REPL commands

## Protocol Notes

The implementation uses Apache Thrift `TCLIService` generated from Hive 4.0.0's IDL and pins the Thrift Go runtime to `v0.19.0`:

- `OpenSession` requests protocol V10; `--protocol v6` forces V6.
- `NONE`/`LDAP` perform a SASL PLAIN handshake (Thrift status byte + 4-byte big-endian length framing), then reuse stock `TFramedTransport`.
- `NOSASL` uses `TBufferedTransport` with no SASL framing.
- Query execution is asynchronous; the client polls `GetOperationStatus` with backoff and cancels via `CancelOperation` when the context is canceled.
- Result batches are decoded in order: blob `binaryColumns` (`TCompactProtocol`), columnar `columns`, then legacy `rows`.
- NULL bitmaps use `nulls[i/8] & (1 << (i%8)) != 0`.
- Hive returns TIMESTAMP, DATE, DECIMAL, CHAR/VARCHAR, INTERVAL, ARRAY, MAP, and STRUCT values as strings in practice; the client prints them as returned.

## Code Generation

Generated files are committed, so normal builds do not need the Thrift compiler. To regenerate from `internal/tcliservice/TCLIService.thrift` (Apache Hive 4.0.0):

```bash
sudo apt-get install thrift-compiler   # 0.19.0
make generate
```

## Known Limitations

- No Kerberos/GSSAPI, ZooKeeper service discovery, or custom SASL mechanisms (which means `hive-go` cannot connect to most Kerberized production clusters).
- Complex type metadata from HiveServer2 is a primitive `ARRAY`/`MAP`/`STRUCT` entry, so the CLI displays those names rather than `ARRAY<STRING>`.
- `table`, `vertical`, and `markdown` output buffer the full result set unless `--stream` is used; CSV, TSV, DSV, JSON, and JSONL always stream.
- No client-side SQL parser; statements are sent to the server as written.
