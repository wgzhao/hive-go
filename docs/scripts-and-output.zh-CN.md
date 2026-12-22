[English](scripts-and-output.md) · **简体中文** · [← 返回 README](../README.zh-CN.md)

# 脚本、变量与输出格式

## 脚本与变量

```bash
hive-go ... -i init.sql -f report.sql          # 先执行初始化脚本，再执行主脚本
hive-go ... --force -f cleanup.sql             # 遇错继续执行，结束时退出码为 1
hive-go ... --delimiter ';;' -f statements.sql
hive-go ... --hivevar day=2026-11-07 \
            --hiveconf hive.exec.parallel=true \
            -e 'SELECT * FROM events WHERE dt = "${hivevar:day}"'
```

- **多段脚本与初始化文件**：`-e/--execute` 和 `-i/--init-file` 均支持多次指定；`-f -` 或非 TTY 标准输入可从 stdin 读取脚本。未传 `-i` 时，默认自动加载 `$HIVE_CONF_DIR/.hiverc` 和 `~/.hiverc`（可通过 `--no-hiverc` 禁用）。
- **会话配置与变量**：`--hiveconf K=V` 设置 Hive 会话配置属性；`--hivevar K=V`（或 Hive 3.x 别名 `--define K=V`）定义客户端变量，两者均可重复指定。
- **变量替换**：每条语句在执行前都会替换 `${hivevar:name}`、`${hiveconf:name}`、`${env:NAME}` 和 `${system:name}`。未带前缀的 `${name}` 默认按 `hivevar` 解析。引用未定义变量会报错（退出码 `2`）；如需字面量请写作 `\${...}`。成功执行 `SET hivevar:...`、`SET hiveconf:...`、`SET system:...` 以及 `SET hive.variable.substitute=true|false` 会自动同步客户端的变量替换状态。
- **经典 Hive CLI 兼容**：`quit;`、`exit;` 和 `source <file>;` 会在客户端直接处理，无需加 `!` 前缀。`-S/--silent` 会静默状态信息、操作日志和进度显示。
- **服务端操作日志与实时进度**：`--show-logs` 会将服务端操作日志（`FetchResults(fetchType=1)`）流式输出到 stderr；`--progress auto|always|never` 控制 stderr 上的实时查询进度展示（默认 `auto`：非静默且 stderr 为 TTY 时原地刷新）。
- **容错执行与自定义分隔符**：`--force` 在单条语句出错后继续执行后续语句，最终以状态码 `1` 退出；`--delimiter` 支持引号与注释之外的多字符语句分隔符。

## 输出格式

```bash
hive-go ... --output-format table       # 默认格式，类 Beeline 边框表格
hive-go ... --output-format vertical
hive-go ... --output-format markdown    # GitHub 风格 Markdown 表格（别名：md）
hive-go ... --output-format csv
hive-go ... --output-format tsv
hive-go ... --output-format dsv --delimiter-for-dsv '|'   # 自定义分隔符（如 '\x01'）
hive-go ... --output-format json
hive-go ... --output-format jsonl       # 每行一个 JSON 对象
hive-go ... -o results.csv              # 直接将查询结果写入文件
hive-go ... --no-header --null-string '<null>'
hive-go ... --show-table-prefix         # 在表头中保留 table.column 前缀
hive-go ... --null-empty --max-column-width 40
hive-go ... --max-width auto            # 将表格总宽度限制为终端宽度（或 N 个字符宽度）
hive-go ... --stream                    # 流式输出表格行，而非全量缓冲
hive-go ... --binary-format hex         # text、base64（默认）或 hex
```

### 格式与流式行为说明

- **stdout / stderr 严格隔离**：结果数据写入 stdout（或 `-o/--output-file` 指定的文件）；状态、报错、帮助、提示与耗时信息写入 stderr。
- **默认格式与表头控制**：`HIVE_OUTPUT_FORMAT` 可设置默认输出格式；`hive.cli.print.header`（通过 `hive-site.xml`、`--hiveconf` 或动态 `SET`）可控制是否打印表头（除非指定了 `--no-header`）。
- **智能去除 `table.column` 表名前缀**：HiveServer2 返回的前导 `table.` 前缀（例如 `SELECT *` 返回的 `table.column`）在所有 CLI 输出格式中默认都会去除；如果去除后列名发生冲突（例如 `JOIN` 中的 `a.id` 和 `b.id`），则会保留各自完整的服务端列名。传入 `--show-table-prefix`（或 `!set tableprefix on`）可始终显示原始服务端列名。Go 库（`hive.Column.Name`）始终保留原始列名。
- **Markdown（`markdown` / `md`）**：生成可直接粘贴到文档中的 GFM 管道表格：数值列自动右对齐（`--:`），转义 `|` 和 `\`，并将单元格内嵌换行替换为 `<br>`。单元格内的行内 Markdown 与原始 HTML 保持不转义，以保证原始数据可读性。配合 `--no-header` 时会同时省略表头和分隔行，输出可直接追加到已有 Markdown 表格中的管道分隔行。
- **DSV（`dsv`）**：使用 `--delimiter-for-dsv`（默认为 `|`，支持 `\t`、`\x01` 等转义）格式化分隔值，当单元格包含分隔符、引号或换行时按 RFC 4180 规则用双引号包裹转义。
- **宽度控制与 CJK/Emoji 对齐**：`--max-width auto` 会通过 `term.GetSize` 将交互式 `table`/`vertical` 总宽度限制在终端宽度内（也可传入正整数 `N` 限制为 `N` 个显示单元格）。表格每列至少保留 1 个字符内容，因此在 ASCII 边框下小于 `1 + 4*columns` 的宽度限制不会生效（`vertical` 模式下 `name: value` 行最小宽度为 4 个单元格）。`--max-column-width` 仅对 `table`、`vertical` 和 `markdown` 生效，按终端显示宽度截断（确保中日韩字符与 Emoji 正确对齐，歧义宽度字符按 1 格计算以保持 locale 无关），CSV、TSV、DSV、JSON 和 JSONL 永不截断。
- **控制字符与 CSV/JSON 保真**：`table`、`vertical` 与 `tsv` 会将控制字符转义为可见形式（`\n`、`\t`、`\r`、`\\`）。CSV 遵循 RFC 4180 引号规则并保留引号字段内的原始换行符。JSON 保留 NULL 为 `null`、布尔值为布尔值、整型/浮点型为数字，二进制值默认编码为 base64（增量写入）。由于 HiveServer2 实际以字符串返回 DECIMAL、DATE、TIMESTAMP、CHAR/VARCHAR 以及复杂类型（ARRAY/MAP/STRUCT），这些类型在 JSON 中保留为字符串以避免精度丢失。
- **流式输出与分页**：`table`、`vertical` 和 `markdown` 默认会缓冲结果集以计算最优列宽。开启 `--stream` 后，`table` 与 `markdown` 仅缓冲前 1000 行，随后按行到达即时输出；对于 `table`，后续若出现更宽的值会另起一个新的表格块而不截断内容，而 `markdown` 会保持单张表格直接输出更宽的单元格（除非设置了 `--max-column-width` 或 `--max-width`）。`--fetch-size` 控制每次 `FetchResults` 拉取的行数（默认 `1000`），客户端会持续拉取直到服务端返回空批次（不依赖 `hasMoreRows=false`）。

## 退出码

| 退出码 | 含义 |
|---|---|
| `0` | 成功 |
| `1` | SQL、连接或 I/O 错误 |
| `2` | 用法或配置错误 |
| `130` | 被中断/取消 |
