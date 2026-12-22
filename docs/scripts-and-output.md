**English** · [简体中文](scripts-and-output.zh-CN.md) · [← Back to README](../README.md)

# Scripts, Variables & Output Formats

## Scripts & Variables

```bash
hive-go ... -i init.sql -f report.sql          # init script, then the main script
hive-go ... --force -f cleanup.sql             # keep going after errors; exit 1
hive-go ... --delimiter ';;' -f statements.sql
hive-go ... --hivevar day=2026-11-07 \
            --hiveconf hive.exec.parallel=true \
            -e 'SELECT * FROM events WHERE dt = "${hivevar:day}"'
```

- **Repeatable execution & init files:** `-e/--execute` and `-i/--init-file` may be repeated. `-f -` or non-TTY stdin reads a script from stdin. When `-i` is not passed, `$HIVE_CONF_DIR/.hiverc` and `~/.hiverc` are loaded automatically unless `--no-hiverc` is set.
- **Session properties & variables:** `--hiveconf K=V` sets a Hive session configuration property; `--hivevar K=V` (or Hive 3.x alias `--define K=V`) defines a client-side variable. Both may be repeated.
- **Variable substitution:** `${hivevar:name}`, `${hiveconf:name}`, `${env:NAME}`, and `${system:name}` are substituted per statement before execution. A bare `${name}` refers to a `hivevar`. Undefined variables fail with exit code `2`; escape a literal reference with `\${...}`. Successful `SET hivevar:...`, `SET hiveconf:...`, `SET system:...`, and `SET hive.variable.substitute=true|false` statements update client-side substitution state automatically.
- **Classic Hive CLI compatibility:** `quit;`, `exit;`, and `source <file>;` are handled client-side without requiring the `!` prefix. `-S/--silent` suppresses status messages, operation logs, and progress output.
- **Live server logs & progress:** `--show-logs` streams server operation logs (`FetchResults(fetchType=1)`) to stderr; `--progress auto|always|never` controls live query progress display on stderr (default `auto`: in-place progress on TTY stderr when not silent).
- **Error handling & custom delimiters:** `--force` continues after statement errors and exits `1` at the end. `--delimiter` accepts a multi-character terminator outside quotes and comments.

## Output Formats

```bash
hive-go ... --output-format table       # default, Beeline-like borders
hive-go ... --output-format vertical
hive-go ... --output-format markdown    # GitHub-Flavored Markdown table (alias: md)
hive-go ... --output-format csv
hive-go ... --output-format tsv
hive-go ... --output-format dsv --delimiter-for-dsv '|'   # custom delimiter (e.g. '\x01')
hive-go ... --output-format json
hive-go ... --output-format jsonl       # one JSON object per line
hive-go ... -o results.csv              # write query results directly to a file
hive-go ... --no-header --null-string '<null>'
hive-go ... --show-table-prefix         # keep table.column prefixes in headers
hive-go ... --null-empty --max-column-width 40
hive-go ... --max-width auto            # cap table width to terminal width (or N cells)
hive-go ... --stream                    # stream table rows instead of buffering
hive-go ... --binary-format hex         # text, base64 (default) or hex
```

### Formatting & Stream Behavior

- **stdout / stderr isolation:** Result data goes to stdout (or `-o/--output-file`); status, errors, info, help, and timing go to stderr.
- **Default format & headers:** `HIVE_OUTPUT_FORMAT` sets the default output format, and `hive.cli.print.header` (via `hive-site.xml`, `--hiveconf`, or dynamic `SET`) toggles column headers unless `--no-header` is set.
- **Smart `table.column` prefix stripping:** Leading `table.` prefixes returned by HiveServer2 (such as `table.column` from `SELECT *`) are stripped in all CLI output formats by default. When two columns would collide after stripping (such as `a.id` and `b.id` in a `JOIN`), both keep their full server-provided names. Pass `--show-table-prefix` (or `!set tableprefix on`) to always show raw server column names. The Go library (`hive.Column.Name`) always preserves raw server names.
- **Markdown (`markdown` / `md`):** Renders a GitHub-Flavored Markdown pipe table ready to paste into documents, right-aligning numeric columns (`--:`), escaping `|` and `\`, and replacing embedded newlines with `<br>`. Inline Markdown and raw HTML in cell values are left unescaped to keep raw output readable. With `--no-header`, both header and separator rows are omitted so rows can be appended to an existing Markdown table.
- **DSV (`dsv`):** Formats delimiter-separated values using `--delimiter-for-dsv` (default `|`, supporting escapes like `\t` and `\x01`) with RFC 4180 double-quote escaping when a cell contains the delimiter, quotes, or newlines.
- **Width control & CJK alignment:** `--max-width auto` caps total interactive `table`/`vertical` width to the terminal width via `term.GetSize` (or pass a positive integer `N` to cap to `N` display cells). Each table column keeps at least one cell of content, so values smaller than `1 + 4*columns` cannot be honored with ASCII borders (and vertical `name: value` lines have a minimum of 4 cells). `--max-column-width` truncates `table`/`vertical`/`markdown` cells by terminal display width (CJK and emoji align accurately; ambiguous-width characters count as one cell for locale-independent layout) and never truncates CSV, TSV, DSV, JSON, or JSONL.
- **Control characters & CSV/JSON fidelity:** `table`, `vertical`, and `tsv` escape control characters visibly (`\n`, `\t`, `\r`, `\\`). CSV follows RFC 4180 quoting and preserves embedded newlines inside quoted fields. JSON preserves NULL as `null`, booleans as booleans, integer/float values as numbers, and binary values as base64 by default (written incrementally). HiveServer2 returns DECIMAL, DATE, TIMESTAMP, CHAR/VARCHAR, and complex values (ARRAY/MAP/STRUCT) as strings, so those remain JSON strings to avoid precision loss.
- **Streaming & paging:** `table`, `vertical`, and `markdown` buffer the result for optimal column widths by default. With `--stream`, `table` and `markdown` buffer the first 1000 rows and then write rows as they arrive; for `table`, a wider later value starts a new table block instead of truncating, while `markdown` keeps a single table and writes wider cells untruncated unless `--max-column-width` or `--max-width` is set. `--fetch-size` controls rows per `FetchResults` call (default `1000`); the client fetches until an empty batch (never stopping early on `hasMoreRows=false`).

## Exit Codes

| Code | Meaning |
|---|---|
| `0` | Success |
| `1` | SQL, connection, or I/O error |
| `2` | Usage or configuration error |
| `130` | Interrupted / canceled |
