<p align="center">
  <img src="docs/logo.png" width="96" alt="hive-go logo">
</p>

<h1 align="center">hive-go</h1>

<p align="center">
  <strong>纯 Go 实现的 HiveServer2 客户端与命令行工具。</strong><br>
  单个静态二进制文件即可查询 Apache Hive —— 无需 JVM、无需 Hadoop 客户端库、<br>
  无需 CGO，也无需在本地安装 Hive。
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
  <a href="#安装">安装</a> ·
  <a href="#快速开始">快速开始</a> ·
  <a href="#为什么再造一个客户端">为什么选择 hive-go</a> ·
  <a href="#配置">配置</a> ·
  <a href="#repl">REPL</a> ·
  <a href="CONTRIBUTING.md">参与贡献</a>
</p>

<p align="center">
  <a href="README.md">English</a> · <strong>简体中文</strong>
</p>

<p align="center">
  <img src="docs/demo.png" width="760" alt="hive-go running a SELECT query and printing a table">
</p>

本项目与安装后的命令行程序均名为 **`hive-go`**（与 `mongo-go` 保持统一），可与官方 Java 版 `hive` 安全共存。如需继续使用 `hive` 命令名，可使用内置的 [`hive-go shim install`](#作为-hive-命令使用兼容软链-shim) 创建软链接或配置 Shell 别名。它直接基于 Thrift `TCLIService` 协议与 HiveServer2 通信，因此运行机器上完全不需要 JVM、Hadoop 客户端库、`hive-jdbc` 或 Hive 安装环境。

与 Beeline 相比，`hive-go` 的定位更加聚焦：连接服务、执行 SQL、流式读取结果集、支持交互式 REPL 和脚本执行，并将结果输出为表格、竖排块、Markdown 表格、CSV、TSV、DSV 或 JSON。

## 核心特性

- **零运行时依赖**：编译为单个静态链接二进制文件，支持 `CGO_ENABLED=0` 及跨平台交叉编译。
- **原生支持 HiveServer2 协议**：支持 Binary 与 HTTP/HTTPS 两种传输模式、可选 TLS、SASL PLAIN（`NONE`/`LDAP`）、`NOSASL`，以及 V10/V6 协议版本。
- **专为脚本与流水线设计**：查询结果输出到 stdout（或通过 `-o FILE` 写入文件），诊断与状态信息输出到 stderr；退出码语义明确，支持 8 种输出格式。
- **好用的交互式 REPL**：支持 Tab 自动补全、SQL 语法高亮、命令历史、`!` 元命令、单行/文件多语句执行，以及 Ctrl-C 取消查询后保持会话可继续使用。
- **无缝融入现有集群**：自动读取 `hive-site.xml`、`beeline-site.xml` 及 `HIVE_*` 环境变量，命令行参数优先级最高。
- **真实服务端验证**：E2E 测试套件针对 Hive 3.1 与 4.0 真实服务端运行，覆盖列式（columnar）、行式（row-based）和二进制块（blob rowset）结果集。

## 安装

### 通过 Go 安装

需要 Go 1.22+：

```bash
go install github.com/wgzhao/hive-go/cmd/hive-go@latest
```

编译后的二进制文件会安装在 `$(go env GOPATH)/bin`（通常为 `~/go/bin`），如尚未加入 `PATH` 请手动添加。

### 下载预编译二进制

每个 Tag 版本都会在 [Releases](https://github.com/wgzhao/hive-go/releases) 发布 `amd64` 与 `arm64` 架构的预编译包（Linux / macOS 为 `hive-go-<tag>-<os>-<arch>.tar.gz`，Windows 为 `.zip`）。下载对应平台压缩包解压后，将 `hive-go` 放入 `PATH` 即可。

### 从源码构建

```bash
make build          # 在当前目录生成 ./hive-go
# 或
CGO_ENABLED=0 go build -trimpath -o hive-go ./cmd/hive-go
```

支持交叉编译：

```bash
make cross          # 构建 linux/darwin/windows 的 amd64+arm64 版本
```

### 作为 `hive` 命令使用（兼容软链 shim）

默认二进制名为 `hive-go`，方便在已有 Java 版 `hive` 的机器上并行试用与对比，不会意外覆盖现有命令或脚本。

当你希望直接以 `hive` 名称调用时，提供两种方式：

- **仅在交互式终端生效（最安全，不影响后台脚本）：**

  ```bash
  alias hive=hive-go
  ```

- **软链兼容层（同时对交互终端与脚本生效）：**

  ```bash
  hive-go shim install              # 在 hive-go 同目录创建 hive 软链
  hive-go shim install --dir ~/.local/bin
  hive-go shim status               # 查看软链状态及 PATH 实际解析路径
  hive-go shim uninstall            # 仅卸载由 hive-go 管理的软链
  ```

  `shim install` 默认不会覆盖已存在的普通文件或非受控软链（除非显式传入 `--force`）；即使通过 `hive` 软链调用，`hive --version` 也会明确输出 `hive-go`。

## 作为 Go 库使用

`hive-go` 也可以直接作为纯 Go 库引入项目。根模块仅依赖 `github.com/apache/thrift` —— CLI 工具位于独立的 `cmd/hive-go` 子模块中，因此引入库时不会拉取 CLI 专属依赖（`readline`、`getopt`、`runewidth`、`term`）。

```bash
go get github.com/wgzhao/hive-go
```

### 标准 `database/sql` 驱动

导入 `driver` 子包即可向 `database/sql` 注册 `"hive"` 驱动（支持标准连接池、`Scan`、列类型元数据以及基于词法分析的 `?` 参数绑定）：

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

	// 也可以通过 hive.Config 以编程方式打开：sql.OpenDB(hivedriver.NewConnector(cfg))
	_ = hivedriver.NewConnector

	var x int64
	var s string
	if err := db.QueryRowContext(context.Background(), "SELECT ?, ?", 1, "hello").Scan(&x, &s); err != nil {
		log.Fatal(err)
	}
	fmt.Println(x, s)
}
```

### 原生客户端

如果你需要针对每次查询精细控制服务端操作日志（`OperationLogFunc`）、实时进度回调（`ProgressFunc`），或直接流式读取带类型访问器（`Bool`、`Int64`、`Float64`、`Bytes`、`Any`）的 `hive.Value` 单元格，可以直接使用 `github.com/wgzhao/hive-go`：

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

## 快速开始

```bash
# NONE 认证模式。Hive 会忽略密码内容但要求非空，客户端会自动填充 "x"。
hive-go -u hive2://127.0.0.1:10000/default -n hive \
  -e "SELECT 1 AS x, 'hello' AS s"

# 启动交互式 REPL
hive-go -u hive2://127.0.0.1:10000/default -n hive

# 执行 SQL 脚本文件
hive-go -u hive2://127.0.0.1:10000/default -n hive -f query.sql

# 从非 TTY 标准输入读取并执行
printf 'SELECT 1;\n' | hive-go -u hive2://127.0.0.1:10000/default

# 输出 JSON 供其他工具消费
hive-go -u hive2://127.0.0.1:10000/default -n hive \
  --output-format json -e "SELECT * FROM default.demo LIMIT 10"
```

支持的连接 URL 格式：

```
hive2://[user[:password]@]host1[:port][,host2[:port]][/database]
hive://[user[:password]@]host[:port][/database]
jdbc:hive2://host:10000/default;auth=NONE
```

逗号分隔的多个主机地址支持按顺序故障转移（failover），无需依赖 ZooKeeper。URL 中支持以 `;` 或 `?` 形式传入 `;auth=...`、`;transportMode=...`、`;httpPath=...`、`;ssl=...`、`;hive.server2.proxy.user=...` 以及 `;hiveconf:...` / `;hivevar:...` 参数。未知属性会被忽略；已知但明确不支持的属性（如 `principal`、`serviceDiscoveryMode`、`zookeeperNamespace` 以及 `saslQop=auth-int|auth-conf`）会直接报错并给出明确提示。

## 为什么再造一个客户端

| 工具 | 形态 | 纯 Go | CLI | 说明 |
|---|---|---|---|---|
| **hive-go**（本项目） | HiveServer2 TCLIService 客户端 + CLI | 是 | 是 | 无 JVM/Hadoop/CGO 依赖，专注 Hive 使用体验 |
| Apache Beeline | Java CLI | 否 | 是 | 官方参考客户端，依赖 JVM 与大量 JAR 包 |
| `usql` + `gohive/v2` | 通用 SQL CLI + Go 驱动 | 是 | 是 | 类似 psql 的通用工具，Hive 只是其中一种驱动 |
| `beltran/gohive/v2` | Go `database/sql` 驱动 | 是 | 否 | 仅提供驱动库，Kerberos 分支依赖 CGO |
| DBeaver / DataGrip | JDBC 图形客户端 | 否 | GUI | 较重，依赖 JVM |

本项目的核心目标很单纯：提供一个单文件静态二进制工具，在最常见的使用场景下像轻量化 Beeline 一样工作 —— 连接 HiveServer2、执行 SQL、读取结果。

## 当前状态

**当前最新版本为 v0.7.0。** 该版本将 CLI 二进制与独立子模块从 `hive` / `cmd/hive` 更名为 `hive-go` / `cmd/hive-go`，以便与官方 Java 版 Hive CLI 安全共存，并新增内置 `hive-go shim` 命令用于管理可选的 `hive` 兼容软链；根模块继续作为仅依赖 `apache/thrift` 的纯 Go 库与 `database/sql` 驱动提供。目前客户端功能完整且经过端到端验证，但仍处于 1.0 之前的演进阶段：CLI 参数和 Go API 仍可能调整，也尚未针对所有生产环境完成全面加固。版本变更详情请参阅 [更新日志](CHANGELOG.md)。

已针对真实 HiveServer2 完成端到端（E2E）验证：

- Hive `3.1.0.3.1.4.0-315`，协议 V10，`NONE` 认证
- 针对 Hive `4.0.1` 的 TLS（Binary 传输，含 CA 校验与跳过校验）、HTTP 及 HTTPS 传输链路
- `NONE`、`NOSASL` 与 `LDAP` 代码路径（仓库自带的 E2E 套件使用 `NONE` 运行；其余两种需在对应认证环境执行）
- 列式结果集、行式结果集以及 Hive 的 blob rowset（`binaryColumns` + `TCompactProtocol`）
- `--fetch-size 7` 分页读取 5000 行结果集
- NULL 位图、Unicode、字段内嵌换行/制表符、DECIMAL/DATE/TIMESTAMP、ARRAY/MAP/STRUCT 文本值、协议 V6 回退以及查询取消
- 会话属性与变量、初始化脚本、`--force`、自定义分隔符、流式表格输出、JSONL、二进制格式以及扩展 REPL 命令

本项目不使用单元测试，而是通过 `cmd/hive-go/e2e/` 下的端到端测试套件连接真实服务端进行验证，并生成可复现的测试产物目录。

## 认证方式

| 模式 | 参数 | 行为 |
|---|---|---|
| `none` | `--auth none`（默认） | 使用 SASL PLAIN；服务端不校验密码，未提供密码时客户端自动发送 `x`。 |
| `nosasl` | `--auth nosasl` | 不进行 SASL 握手，直接使用标准 Thrift Binary 传输。 |
| `ldap` | `--auth ldap` | 使用提供的用户名/密码进行 SASL PLAIN 认证。 |

**安全提示：** 使用 LDAP 认证时，请务必开启 TLS（`--ssl`、`;ssl=true` 或 `--ssl-ca`），避免凭据以明文传输。

Kerberos、ZooKeeper 服务发现和自定义 SASL 机制目前不在支持范围内。

## 传输模式与 TLS

```bash
# 基于 TLS 的 Binary 传输
hive -u "hive2://127.0.0.1:10000/default;ssl=true" --ssl-ca ca.pem -e "SELECT 1"

# HTTP / HTTPS 传输（例如经过 Apache Knox 或 Ingress Controller 代理）
hive -u "jdbc:hive2://127.0.0.1:10001/default;transportMode=http;httpPath=cliservice;ssl=true" \
  -n alice -w ~/.hive-pass -e "SELECT 1"
```

- `--transport binary|http`（也可在 `--url` 中指定 `;transportMode=http`，或在 `hive-site.xml` 中配置 `hive.server2.transport.mode`）。Binary 默认端口为 `10000`，HTTP 默认端口为 `10001`；`--http-path` 默认为 `cliservice`。
- `--ssl`（或 `;ssl=true` / `hive.server2.use.SSL=true`）使用 Go 标准库 `crypto/tls` 启用 TLS 1.2+。`--ssl-ca FILE` 用于加载 PEM 格式 CA 证书；`--ssl-insecure` 可跳过自签名证书校验。

## 配置

配置优先级（从高到低）：

1. 命令行参数
2. `--url`（或 `-c/--connection` 别名）中的参数
3. 环境变量
4. `beeline-hs2-connection.xml` / `beeline-site.xml`（依次查找 `~/.beeline`、`BEELINE_CONF_DIR`、`HIVE_CONF_DIR`）
5. `hive-site.xml`（依次查找 `HIVE_CONF_DIR`、`$HIVE_HOME/conf`）
6. 默认值（`localhost:10000`、`none`）

支持的环境变量：

```
HIVE_SERVER2_URL  HIVE_URL  HIVE_CONNECTION
HIVE_HOST  HIVE_PORT  HIVE_DATABASE  HIVE_USER  HIVE_PASSWORD  HIVE_PROXY_USER
HIVE_AUTH  HIVE_TRANSPORT  HIVE_HTTP_PATH
HIVE_SSL  HIVE_SSL_CA  HIVE_SSL_INSECURE
HIVE_PROTOCOL  HIVE_FETCH_SIZE  HIVE_OUTPUT_FORMAT  HIVE_DELIMITER_FOR_DSV
HIVE_SHOW_LOGS  HIVE_PROGRESS
HIVE_CONF_DIR  HIVE_HOME  BEELINE_CONF_DIR  NO_COLOR
```

程序会自动从 `hive-site.xml` 读取 `hive.server2.thrift.bind.host`、`hive.server2.thrift.port`、`hive.server2.thrift.http.port`、`hive.server2.thrift.http.path`、`hive.server2.authentication`、`hive.server2.transport.mode`、`hive.server2.use.SSL` 以及 `hive.server2.thrift.sasl.qop`（若 Binary SASL 模式要求 `auth-int` 或 `auth-conf` 则快速失败），并将所有属性注入 `${hiveconf:...}` 查找表。

`beeline-site.xml` 中保存的连接别名（`beeline.hs2.jdbc.url.<name>`）可通过 `-c/--connection <name>` 或 `!connect @<name>` 选用；`beeline-hs2-connection.xml` 中的默认连接属性（`beeline.hs2.connection.*`）也会自动加载。

## 脚本与变量

```bash
hive ... -i init.sql -f report.sql          # 先执行初始化脚本，再执行主脚本
hive ... --force -f cleanup.sql             # 遇错继续执行，结束时退出码为 1
hive ... --delimiter ';;' -f statements.sql
hive ... --hivevar day=2026-11-07 \
        --hiveconf hive.exec.parallel=true \
        -e 'SELECT * FROM events WHERE dt = "${hivevar:day}"'
```

- `--hiveconf K=V` 设置 Hive 会话配置属性；`--hivevar K=V`（或 Hive 3.x 别名 `--define K=V`）定义客户端变量。两者均可重复指定。
- 每条语句在执行前都会进行 `${hivevar:name}`、`${hiveconf:name}`、`${env:NAME}` 和 `${system:name}` 变量替换。未带前缀的 `${name}` 默认按 `hivevar` 解析。引用未定义变量会报错；如需字面量请写作 `\${...}`。成功执行 `SET hivevar:...`、`SET hiveconf:...`、`SET system:...` 以及 `SET hive.variable.substitute=true|false` 会自动更新客户端的变量替换状态。
- `-e/--execute` 和 `-i/--init-file` 均支持多次指定。未传 `-i` 时，默认会自动加载 `$HIVE_CONF_DIR/.hiverc` 和 `~/.hiverc`（可通过 `--no-hiverc` 禁用）。
- 经典 Hive CLI 语句 `quit;`、`exit;` 和 `source <file>;` 会在客户端直接处理，无需加 `!` 前缀。`-S/--silent` 会静默状态信息、操作日志和进度显示。
- `--show-logs` 会将服务端操作日志（`FetchResults(fetchType=1)`）流式输出到 stderr；`--progress auto|always|never` 控制 stderr 上的实时查询进度展示（默认 `auto`：非静默且 stderr 为 TTY 时原地刷新）。
- `--force` 在单条语句出错后继续执行后续语句，最终以状态码 1 退出。`--delimiter` 支持引号与注释之外的多字符语句分隔符。
- `-w/--password-file` 从文件读取密码（不能与 `-p` 同时使用）。若该文件对其他用户可读，会打印安全警告。
- 不支持的 JDBC URL 参数（如 `serviceDiscoveryMode=zooKeeper`、`principal=...`）会明确报错拒绝；`;transportMode=`、`;httpPath=`、`;ssl=`、`;hiveconf:KEY=VALUE` 与 `;hivevar:NAME=VALUE` 均受支持。

## 输出格式

```bash
hive ... --output-format table       # 默认格式，类 Beeline 边框表格
hive ... --output-format vertical
hive ... --output-format markdown    # GitHub 风格 Markdown 表格（别名：md）
hive ... --output-format csv
hive ... --output-format tsv
hive ... --output-format dsv --delimiter-for-dsv '|'   # 自定义分隔符（如 '\x01'）
hive ... --output-format json
hive ... --output-format jsonl       # 每行一个 JSON 对象
hive ... -o results.csv              # 直接将查询结果写入文件
hive ... --no-header --null-string '<null>'
hive ... --show-table-prefix         # 在表头中保留 table.column 前缀
hive ... --null-empty --max-column-width 40
hive ... --max-width auto            # 将表格总宽度限制为终端宽度（或 N 个字符宽度）
hive ... --stream                    # 流式输出表格行，而非全量缓冲
hive ... --binary-format hex         # text、base64（默认）或 hex
```

- 结果数据写入 stdout（或 `-o/--output-file` 指定的文件）；状态、报错、提示与耗时信息写入 stderr。
- `HIVE_OUTPUT_FORMAT` 可设置默认输出格式；`hive.cli.print.header`（通过 `hive-site.xml`、`--hiveconf` 或动态 `SET`）可控制是否打印表头（除非指定了 `--no-header`）。
- HiveServer2 返回的前导 `table.` 前缀（例如 `SELECT *` 返回的 `table.column`）在所有 CLI 输出格式中默认都会去除；如果去除后列名发生冲突（例如 `JOIN` 中的 `a.id` 和 `b.id`），则会保留各自完整的服务端列名。传入 `--show-table-prefix`（或 `!set tableprefix on`）可始终显示原始服务端列名。Go 库（`hive.Column.Name`）始终保留原始列名。
- `markdown`（别名 `md`）会生成可直接粘贴到文档中的 GFM 管道表格：数值列自动右对齐（`--:`），转义 `|` 和 `\`，并将单元格内嵌换行替换为 `<br>`。单元格内的行内 Markdown 与原始 HTML 保持不转义，以保证原始数据可读性。配合 `--no-header` 时会同时省略表头和分隔行，输出可直接追加到已有 Markdown 表格中的管道分隔行。
- `dsv` 使用 `--delimiter-for-dsv`（默认为 `|`，支持 `\t`、`\x01` 等转义）格式化分隔值，当单元格包含分隔符、引号或换行时按 RFC 4180 规则用双引号包裹转义。
- `--max-width auto` 会通过 `term.GetSize` 将交互式 `table`/`vertical` 总宽度限制在终端宽度内（也可传入正整数 `N` 限制为 `N` 个显示单元格）。表格每列至少保留 1 个字符内容，因此在 ASCII 边框下小于 `1 + 4*columns` 的宽度限制不会生效（`vertical` 模式下 `name: value` 行最小宽度为 4 个单元格）。
- `table`、`vertical` 与 `tsv` 会将控制字符转义为可见形式（`\n`、`\t`、`\r`、`\\`）。列宽按终端显示宽度计算，确保中日韩字符（CJK）与 Emoji 正确对齐；歧义宽度字符按 1 个单元格计算，保证布局不受 locale 影响。
- CSV 遵循 RFC 4180 引号规则，并保留引号字段内的原始换行符。
- JSON 会保留 NULL 为 `null`、布尔值为布尔值、整型/浮点型为数字，二进制值默认编码为 base64。JSON 与 JSONL 均为增量写入。由于 HiveServer2 实际以字符串返回 DECIMAL、DATE、TIMESTAMP、CHAR/VARCHAR 以及复杂类型（ARRAY/MAP/STRUCT），这些类型在 JSON 中保留为字符串，既避免精度丢失，也与服务端表示保持一致。
- `table`、`vertical` 和 `markdown` 默认会缓冲结果集以计算最优列宽。开启 `--stream` 后，`table` 与 `markdown` 仅缓冲前 1000 行，随后按行到达即时输出；对于 `table`，后续若出现更宽的值会另起一个新的表格块而不截断内容，而 `markdown` 会保持单张表格直接输出更宽的单元格（除非设置了 `--max-column-width` 或 `--max-width`）。
- `--max-column-width` 仅对 `table`、`vertical` 和 `markdown` 生效，按显示宽度截断单元格；CSV、TSV、DSV、JSON 和 JSONL 永不截断。
- `--fetch-size` 控制每次 `FetchResults` 调用拉取的行数（默认 1000）。客户端会持续拉取直到服务端返回空批次；由于已知 Hive 3 在仍有数据时也可能返回 `hasMoreRows=false`，因此客户端不会仅以 `hasMoreRows` 作为结束条件。

## REPL

提示符为 `hive-go (database)> `，续行提示符为 `      -> `。
首次进入交互式 TTY REPL 且未指定 `-S/--silent` 时，会在 stderr 展示一份简短的「Next steps」快速上手清单，并在用户配置目录（`<user-config-dir>/hive-go/seen-hints`）写入已读标记以避免后续重复刷屏；之后随时可执行 `!hints` 重新查看，删除标记文件即可恢复首次展示。
历史记录默认保存在 `~/.hive-go_history`（可通过 `--no-history` 禁用）。
Tab 自动补全支持 Hive SQL 关键字、`!` 元命令、`!help`/`help` 帮助主题、`!set` 键/值、已保存的 `@alias` 连接别名以及懒加载缓存的库名/表名（执行 `USE <db>` 时自动刷新，也可随时通过 `!rehash` 手动刷新）。
SQL 输入基于 Hive 3.1/4.0 关键字集进行语法高亮。在终端中默认开启着色（可通过 `--color=never` 或 `NO_COLOR=1` 关闭），`!...` 元命令同样支持高亮。语法高亮不会影响批处理输出、历史文件或实际发送给服务端的 SQL 内容。

### 交互式帮助

- **离线查看（无需连接服务端）**：直接运行 `hive-go help [topic]` 即可将命令概览或主题帮助输出到 stdout，不会连接 HiveServer2，也不加载 `.hiverc` 或初始化脚本（未知主题或多余参数向 stderr 报错并以退出码 2 退出）。CLI 命令行参数说明仍使用 `hive-go --help`。
- **会话内查看（REPL 或脚本）**：输入 `!help`、`!h`、`!?`、裸写 `help` 或兼容调用形式 `help()` / `help("topic")` / `help('topic')`（大小写不敏感；裸写与调用形式均支持可选尾部 `;`，且仅在 SQL 缓冲区为空时识别），将同一份按用途分组的概览或主题详情输出到 stderr，不发起任何服务端查询；输入 `!hints` 可随时重新查看快速上手清单。拼错 `!` 命令或帮助主题时会自动给出最接近的拼写建议（`Did you mean ...?`），本地元命令参数校验失败也会附带一行 `Hint: run !help <topic> ...` 主题指引：

- `connect`：连接 URL 三种前缀、认证/传输/TLS、`-c` 别名、`!connect`、`!reconnect`、`!dbinfo` 与密码来源优先级
- `describe`：`!schemas`、`!tables [pattern]`、`!describe`/`!columns`、`!rehash`、`!dbinfo`
- `output`：8 种输出格式、NULL/表头/列宽/二进制选项、`--stream`、`-o` 与 `!record`
- `script`：`-e`/`-f`/`-f -`、`-i`/`.hiverc`/`--no-hiverc`、`!run`/`!source`、`--force` 与退出码
- `set`：`!set` 全部键值及快捷命令（`!outputformat`、`!delimiter`、`!fetchsize`、`!verbose`、`!timing`、`!logs`、`!progress`）
- `shell`：全部 `!` 元命令速查、Tab 补全、命令历史、语法高亮、`!sh`、`!reset`、`!quit`
- `sql`：语句分隔符、多行输入、Ctrl-C 取消、`${...}` 变量替换、`USE`、`SET`、`source`、`quit`/`exit`

帮助输出为 80 列显示宽度折行的纯文本。在会话内执行时不发起服务端查询、不改变当前库或设置、在查询报错或取消后仍可使用，且写入 stderr 不会污染 stdout、`!record` 或 `!script`，显式调用时不受 `-S/--silent` 抑制。

元命令列表：

```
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

SQL 语句以 `;`（或通过 `--delimiter` 指定的分隔符）结尾。支持单行或多行内包含多条语句。SQL 切分器能够正确识别单/双引号、反引号、`--` 注释、`/* */` 注释、反斜杠转义以及双写引号转义。

按下 Ctrl-C 会通过 `CancelOperation` 取消正在执行的查询并返回提示符；在批处理模式下则以状态码 130 退出。取消查询后会话依然保持可用。

## 退出码

| 退出码 | 含义 |
|---|---|
| 0 | 成功 |
| 1 | SQL、连接或 I/O 错误 |
| 2 | 用法或配置错误 |
| 130 | 被中断/取消 |

## 端到端（E2E）测试

`make e2e` 会同时运行 CLI E2E 套件（`make e2e-cli`）和 Go 库 / `database/sql` 驱动 E2E 套件（`make e2e-lib`，启用 `-race`）。每个套件都会创建一个唯一命名的临时数据库，针对真实服务端执行测试用例，并在结束时删除该临时库。两者均要求显式设置 `HIVE_ALLOW_DDL=1` 才会运行。

```bash
HIVE_HOST=127.0.0.1 \
HIVE_PORT=10000 \
HIVE_AUTH=none \
HIVE_USER=hive \
HIVE_ALLOW_DDL=1 \
make e2e          # 或 make e2e-cli / make e2e-lib
```

请将 `HIVE_HOST`/`HIVE_PORT` 替换为你的目标服务端地址。在已验证环境中，Hive 用户需为 `hive`（或其他对 HDFS warehouse 拥有写权限的用户），默认系统用户无法在托管 warehouse 中建表。测试数据库会以 `LOCATION '/tmp/<db>'` 创建，以确保测试用户拥有数据目录权限，从而可以通过 `DROP DATABASE ... CASCADE` 彻底清理。

设置 `E2E_SLOW=1` 会额外运行查询取消测试用例；设置 `UPDATE_GOLDEN=1` 会根据当前服务端输出重新生成 golden 文件。

GitHub 的 `Tests` 工作流会在 Runner 上启动官方 `apache/hive:4.0.1` 镜像（内嵌 Derby metastore、`NONE` 认证、本地 MR 引擎）并运行同一套 E2E 测试，每个用例的产物都会作为工作流附件上传。由于托管 Runner 无法访问私有验证环境，针对其他服务端的测试需手动或在自托管 Runner 上运行。

测试产物写入 `cmd/hive-go/e2e/artifacts/<UTC timestamp>_<pid>/`：

```
env.txt            host/port/auth/user/version（不含密码）
commands.log       实际执行的命令
cases/<name>/      cmd、stdout、stderr、exit、diff/failure
report.txt         PASS/FAIL 汇总
report.json        机器可读的测试汇总
cleanup.stdout     清理结果（包含 remaining_databases=0）
```

## 协议实现说明

本项目基于 Apache Hive 4.0.0 的 `TCLIService` IDL 生成代码，并固定使用 Thrift Go 运行时 `v0.19.0`：

- `OpenSession` 默认请求协议 V10，可通过 `--protocol v6` 强制降级为 V6。
- `NONE`/`LDAP` 会执行 SASL PLAIN 握手（1 字节 Thrift 状态码 + 4 字节大端长度帧），随后复用标准 `TFramedTransport`。
- `NOSASL` 直接使用 `TBufferedTransport`，无 SASL 帧头。
- 查询执行采用异步模式；客户端使用退避策略轮询 `GetOperationStatus`，当上下文被取消时通过 `CancelOperation` 取消服务端任务。
- 结果批次按以下优先级解码：blob `binaryColumns`（`TCompactProtocol`）、列式 `columns`、旧版行式 `rows`。
- NULL 位图判定公式为 `nulls[i/8] & (1 << (i%8)) != 0`。
- Hive 实际会将 TIMESTAMP、DATE、DECIMAL、CHAR/VARCHAR、INTERVAL、ARRAY、MAP 和 STRUCT 作为字符串返回，客户端按服务端原始文本直接输出。

## 代码生成

生成后的代码已提交到仓库，日常构建无需安装 Thrift 编译器。如需重新生成：

```bash
sudo apt-get install thrift-compiler   # 0.19.0
make generate
```

IDL 文件位于 `internal/tcliservice/TCLIService.thrift`（来自 Apache Hive 4.0.0）。

## 已知限制

- 暂不支持 Kerberos/GSSAPI、ZooKeeper 服务发现或自定义 SASL 机制。
- HiveServer2 返回的复杂类型元数据仅包含基础的 `ARRAY`/`MAP`/`STRUCT` 标识，因此 CLI 会显示这些类型名而非 `ARRAY<STRING>`。
- 除非开启 `--stream`，否则 `table`、`vertical` 与 `markdown` 会全量缓冲结果集；CSV、TSV、DSV、JSON 和 JSONL 始终为流式输出。
- 客户端不包含 SQL 解析器，语句按原样发送到服务端执行。
- 由于暂不支持 Kerberos，无法连接大多数开启了 Kerberos 认证的生产集群。

## 社区与贡献

- **问题咨询与想法交流**：欢迎前往 [GitHub Discussions](https://github.com/wgzhao/hive-go/discussions)。
- **Bug 反馈与功能请求**：请提交 Issue，并按模板提供版本、服务端环境及复现方式。
- **安全漏洞报告**：请勿提交公开 Issue，请遵循 [SECURITY.md](SECURITY.md) 指引。
- **提交 Pull Request**：请先阅读 [CONTRIBUTING.md](CONTRIBUTING.md)。本项目通过针对真实 HiveServer2 的 E2E 测试而非单元测试进行验证，所有参与者均需遵守 [行为准则](CODE_OF_CONDUCT.md)。

## 开源协议

MIT 协议，详见 `LICENSE`。`TCLIService` IDL 文件采用 Apache-2.0 协议，详见 `NOTICE`。
