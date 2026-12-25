[English](repl-and-help.md) · **简体中文** · [← 返回 README](../README.zh-CN.md)

# 交互式 REPL 与帮助体系

## REPL 基础体验

- **提示符**：`hive-go (database)> `，续行提示符为 `      -> `。
- **命令历史**：默认保存在 `~/.hive-go_history`（可通过 `--history-file FILE` 指定路径或 `--no-history` 禁用）。多行 SQL 在语句完整后会自动合并为单条历史记录，按一次上方向键即可召回整条 SQL。
- **外部编辑器（`!edit` / `!e`）**：使用 `$VISUAL` / `$EDITOR`（默认回退到 `vi` 或 `notepad`）打开上一条执行过的原始多行 SQL 或指定脚本文件，保存退出后自动执行；未修改或清空内容时不会误执行。
- **Tab 自动补全**：支持 Hive SQL 关键字、`!` 元命令、`!help`/`help` 帮助主题、`!set` 键/值、已保存的 `@alias` 连接别名以及懒加载缓存的库名/表名（执行 `USE <db>` 时自动刷新，也可随时通过 `!rehash` 手动刷新）。
- **SQL 语法高亮**：基于 Hive 3.1/4.0 关键字集在终端中默认开启着色（`--color auto|always|never`，可通过 `NO_COLOR=1` 关闭），`!` 元命令同样支持高亮。语法高亮不会影响批处理输出、历史文件或实际发送给服务端的 SQL 内容。
- **多行与多语句 SQL**：语句以 `;`（或 `--delimiter` 指定的分隔符）结尾，支持单行/文件多语句；SQL 切分器能正确识别单/双引号、反引号、`--` 与 `/* */` 注释、反斜杠转义和双写引号转义。
- **Ctrl-C 取消查询**：按下 Ctrl-C 会通过 `CancelOperation` 取消正在执行的查询并返回提示符，会话依然保持可用（批处理模式下以退出码 `130` 退出）。

## 交互式帮助与首次引导

- **离线查看（无需连接服务端）**：直接运行 `hive-go help [topic]` 即可将命令概览或主题帮助输出到 stdout，不会连接 HiveServer2，也不加载 `.hiverc` 或初始化脚本（未知主题或多余参数向 stderr 报错并以退出码 `2` 退出）。CLI 命令行参数说明仍使用 `hive-go --help`。
- **会话内查看（REPL 或脚本）**：输入 `!help`、`!h`、`!?`、裸写 `help` 或兼容调用形式 `help()` / `help("topic")` / `help('topic')`（大小写不敏感；裸写与调用形式均支持可选尾部 `;`，且仅在 SQL 缓冲区为空时识别）。非法的 `help(...)` 调用会在本地给出用法提示，不会当作 SQL 发送给服务端。
- **首次启动引导与 `!hints`**：首次进入交互式 TTY REPL 且未指定 `-S/--silent` 时，会在 stderr 展示一份简短的 `Next steps:` 快速上手清单，并在 `<user-config-dir>/hive-go/seen-hints`（目录 `0700`、文件 `0600`）写入已读标记以避免后续重复刷屏；之后随时可执行 `!hints` 重新查看，删除标记文件即可恢复首次展示。
- **拼写建议与错误指引**：拼错 `!` 命令或帮助主题时会自动给出最接近的拼写建议（`Did you mean ...?`），本地元命令参数校验失败也会附带一行 `Hint: run !help <topic> ...` 主题指引，同时不拦截或改写 HiveServer2 返回的 SQL 错误。

帮助输出均为 80 列显示宽度折行的纯文本。在会话内执行 `!help` 和 `!hints` 时不发起服务端查询、不改变当前库或设置、在查询报错或取消后仍可使用，且只输出到 stderr，不会污染 stdout、`!record` 或 `!script`。

### 帮助主题一览

| 主题 | 涵盖内容 |
|---|---|
| `connect` | 连接 URL 三种前缀、认证/传输/TLS、`-c` 别名、`!connect`、`!reconnect`、`!dbinfo` 与密码来源优先级 |
| `describe` | `!schemas`、`!tables [pattern]`、`!describe`/`!columns`、`!rehash`、`!dbinfo` |
| `output` | 8 种输出格式、NULL/表头/列宽/二进制选项、`--stream`、`-o` 与 `!record` |
| `script` | `-e`/`-f`/`-f -`、`-i`/`.hiverc`/`--no-hiverc`、`!run`/`!source`、`--force` 与退出码 |
| `set` | `!set` 全部键值及快捷命令（`!outputformat`、`!delimiter`、`!fetchsize`、`!verbose`、`!timing`、`!logs`、`!progress`） |
| `shell` | 全部 `!` 元命令速查、Tab 补全、命令历史、语法高亮、`!sh`、`!reset`、`!quit` |
| `sql` | 语句分隔符、多行输入、Ctrl-C 取消、`${...}` 变量替换、`USE`、`SET`、`source`、`quit`/`exit` |

## 元命令完整参考

```text
!schemas                         SHOW DATABASES
!tables [pattern]                SHOW TABLES [LIKE 'pattern']
!describe [extended|formatted] T DESCRIBE [EXTENDED|FORMATTED] T（别名：!columns）
!rehash                          刷新 Tab 补全的库名/表名缓存
!connect <url|@alias> [u] [p]    连接到另一个 HiveServer2 实例
!reconnect                       重新连接当前 HiveServer2 会话
!sh <command>                    执行本地 shell 命令
!outputformat FMT                table、vertical、markdown、md、csv、tsv、dsv、json 或 jsonl
!delimiter STR                   设置语句分隔符（默认 ;）
!run <file>                      执行脚本文件（别名：!source）
!edit [file]                     在 $VISUAL/$EDITOR 中编辑上条 SQL 或文件并执行（别名：!e）
!history                         显示命令历史
!hints                           显示快速上手“下一步”清单
!record [file|off]               将查询结果输出录制到文件
!script [file|off]               将执行过的 SQL 语句录制到文件
!reset                           清空当前多行 SQL 缓冲区
!dbinfo                          显示服务端、协议及认证信息
!set                             显示当前设置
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
!help [topic]                    显示帮助概览或主题详情（别名：!h、!?；也支持 help [topic] / help("topic")）
!quit                            退出（别名：!q、!exit；也支持 quit;/exit;）
```
