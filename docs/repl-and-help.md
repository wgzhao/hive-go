**English** · [简体中文](repl-and-help.zh-CN.md) · [← Back to README](../README.md)

# Interactive REPL & Help System

## REPL Basics

- **Prompt:** `hive-go (database)> `; continuation lines use `      -> `.
- **History:** Defaults to `~/.hive-go_history` (`--history-file FILE` to change, `--no-history` to disable). Multi-line SQL statements are collapsed into a single history entry when completed, so pressing Up recalls the whole query at once.
- **External editor (`!edit` / `!e`):** Opens the last executed SQL (preserving its original multi-line formatting) or a specified file in `$VISUAL` / `$EDITOR` (falling back to `vi` or `notepad`) and executes it after saving; unchanged or empty buffers are skipped.
- **Tab auto-completion:** Covers Hive SQL keywords, `!` meta commands, `!help`/`help` topics, `!set` keys/values, saved `@alias` connections, and lazily cached database/table names (automatically refreshed on `USE <db>` or manually via `!rehash`).
- **Syntax highlighting:** Highlights Hive 3.1/4.0 SQL keywords and `!` meta commands on terminals (`--color auto|always|never`; `NO_COLOR=1` disables it). Highlighting never affects batch output, history files, or the SQL sent to the server.
- **Multi-line SQL:** Statements end with `;` (or `--delimiter`). Multiple statements per line or file work; the splitter handles single/double quotes, backticks, `--` comments, `/* */` comments, backslash escapes, and doubled quotes.
- **Ctrl-C cancellation:** Cancels the running query via `CancelOperation` and returns to the prompt with the session still usable (exits `130` in batch mode).

## Interactive Help & First-Run Onboarding

- **Offline help (no server connection):** Run `hive-go help [topic]` to print the command overview or a focused topic to stdout without connecting to HiveServer2 or loading `.hiverc`/init files (unknown topics or extra arguments write to stderr and exit `2`). Use `hive-go --help` for CLI flags.
- **In-session help (REPL or scripts):** Run `!help`, `!h`, `!?`, bare `help`, or `help()` / `help("topic")` / `help('topic')` (case-insensitive; bare and call forms accept an optional trailing `;` and are only recognized when the SQL buffer is empty). Malformed `help(...)` calls fail locally with usage guidance instead of being sent as SQL.
- **First-run onboarding & `!hints`:** On the first interactive TTY REPL startup (without `-S/--silent`), `hive-go` prints a short `Next steps:` quick-start checklist on stderr and records a marker at `<user-config-dir>/hive-go/seen-hints` (`0700`/`0600`) so later sessions stay quiet. Run `!hints` at any time to repeat it, or delete the marker file to re-enable it.
- **Spell suggestions & contextual hints:** Mistyped `!` commands and help topics suggest the closest match (`Did you mean ...?`), and local meta-command validation errors include a one-line `Hint: run !help <topic> ...` pointer without intercepting HiveServer2 SQL errors.

Help output is plain text wrapped to 80 display columns. In-session help and `!hints` send no server queries, preserve current DB and settings, work even after query errors or cancellation, and write only to stderr (never touching stdout, `!record`, or `!script`).

### Available Help Topics

| Topic | Covers |
|---|---|
| `connect` | Connection URLs, auth/transport/TLS, `-c` aliases, `!connect`, `!reconnect`, `!dbinfo`, password precedence |
| `describe` | `!schemas`, `!tables [pattern]`, `!describe`/`!columns`, `!rehash`, `!dbinfo` |
| `output` | All 8 output formats, NULL/header/width/binary options, `--stream`, `-o`, `!record` |
| `script` | `-e`/`-f`/`-f -`, `-i`/`.hiverc`/`--no-hiverc`, `!run`/`!source`, `--force`, exit codes |
| `set` | All `!set` keys/values and shortcut toggles (`!outputformat`, `!delimiter`, `!fetchsize`, `!verbose`, `!timing`, `!logs`, `!progress`) |
| `shell` | All `!` meta commands, Tab completion, history, highlighting, `!sh`, `!reset`, `!quit` |
| `sql` | Delimiters, multi-line input, Ctrl-C cancellation, `${...}` variable substitution, `USE`, `SET`, `source`, `quit`/`exit` |

## Meta Commands Reference

```text
!schemas                         SHOW DATABASES
!tables [pattern]                SHOW TABLES [LIKE 'pattern']
!describe [extended|formatted] T DESCRIBE [EXTENDED|FORMATTED] T (alias: !columns)
!rehash                          refresh cached DB/table names for completion
!connect <url|@alias> [u] [p]    connect to another HiveServer2 endpoint
!reconnect                       reopen the current HiveServer2 session
!sh <command>                    run a local shell command
!outputformat FMT                table, vertical, markdown, md, csv, tsv, dsv, json, or jsonl
!delimiter STR                   set the statement delimiter (default ;)
!run <file>                      execute a script (alias: !source)
!edit [file]                     edit last SQL or file in $VISUAL/$EDITOR and run (alias: !e)
!history                         show command history
!hints                           show the quick-start next-steps checklist
!record [file|off]               record result output to a file
!script [file|off]               record executed SQL statements to a file
!reset                           clear the current multi-line SQL buffer
!dbinfo                          show server, protocol, and auth info
!set                             print current settings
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
