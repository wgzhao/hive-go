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
  <a href="#相比官方-hive--beeline-的优势">核心优势</a> ·
  <a href="#安装">安装</a> ·
  <a href="#快速开始">快速开始</a> ·
  <a href="#详细文档">详细文档</a> ·
  <a href="CONTRIBUTING.md">参与贡献</a>
</p>

<p align="center">
  <a href="README.md">English</a> · <strong>简体中文</strong>
</p>

<p align="center">
  <img src="docs/demo.png" width="760" alt="hive-go running a SELECT query and printing a table">
</p>

## 相比官方 `hive` / Beeline 的优势

官方 `hive` 与 Beeline 依赖 JVM 和数百 MB 的 Hadoop/Hive JAR 包，光启动提示符就需要数秒。`hive-go` 通过单个静态 Go 二进制直连 Thrift `TCLIService` 协议 —— 毫秒级启动、无缝读取现有集群配置，并提供更现代的终端交互体验。

| 维度 | **hive-go** | 官方 `hive` / Beeline |
|---|---|---|
| **运行时与体积** | 单文件静态二进制（`CGO_ENABLED=0`），零 JVM / Hadoop / Hive 依赖 | 依赖 JVM 与大量 Hadoop/Hive JAR |
| **启动速度** | 毫秒级即时启动 | 启动 JVM 与加载 classpath 需数秒 |
| **REPL 体验** | SQL 语法高亮、库/表/关键字/`!` 元命令懒加载 Tab 补全、Ctrl-C 取消查询后保持会话可用 | 无语法高亮，补全能力有限 |
| **交互式帮助** | 离线 `hive-go help [topic]`、会话内 `!help`/`!hints`/`help("t")`、拼写纠错（`Did you mean ...?`）及本地错误 `Hint:` 指引 | 扁平的 `!help` 文本，无拼写建议与上下文指引 |
| **输出与流水线** | 8 种格式（`table`、`vertical`、`markdown`/`md`、`csv`、`tsv`、`dsv`、`json`、`jsonl`）、自适应终端宽度、智能去除 `table.` 前缀、严格 stdout/stderr 隔离、`-o FILE` | 无 GFM Markdown / JSONL；JVM 与日志输出常混入结果流 |
| **集群兼容性** | 自动读取 `hive-site.xml`、`beeline-site.xml`（`-c`）、`.hiverc`、`HIVE_*` 环境变量、多主机故障转移，兼容 `source`/`quit;`/`exit;` | 原生支持 |
| **Go SDK** | 内置零 CLI 依赖的纯 Go 客户端库与标准 `database/sql` 驱动 | 无 |

## 亮点特性

- **零冲突平滑过渡**：默认命令名为 `hive-go`，与官方 Java `hive` 安全共存；需要时可执行 `hive-go shim install` 一键管理 `hive` 兼容软链。
- **原生 HiveServer2 协议**：支持 Binary 与 HTTP/HTTPS 传输、TLS 1.2+、SASL PLAIN（`NONE`/`LDAP`）与 `NOSASL`、协议 V10/V6，完整解码列式/行式/Blob 结果集，已通过 Hive 3.1 与 4.0 端到端验证。
- **兼顾脚本自动化与可读性**：stdout 仅输出纯数据（方便管道给 `jq` 或通过 `-o results.csv` 落盘），stderr 输出服务端日志（`--show-logs`）与原地刷新进度条（`--progress`），退出码语义清晰（`0`/`1`/`2`/`130`）。
- **贴心的上下文交互**：首次进入 TTY REPL 自动展示 `!hints` 快速上手清单，打错命令给出拼写建议（`!histroy` → `Did you mean !history?`），CJK/Emoji 精准对齐，支持 `--stream` 大结果集流式渲染。

## 安装

```bash
# 通过 Go 1.22+ 安装
go install github.com/wgzhao/hive-go/cmd/hive-go@latest
```

- **预编译二进制**：前往 [Releases](https://github.com/wgzhao/hive-go/releases) 下载对应平台（Linux / macOS `.tar.gz`，Windows `.zip`，支持 `amd64`/`arm64`）压缩包。
- **可选 `hive` 软链**：执行 `hive-go shim install`（或 `alias hive=hive-go`）即可直接以 `hive` 名称调用，详见 [配置与兼容软链](docs/configuration.zh-CN.md#作为-hive-命令使用兼容软链-shim)。

## 快速开始

```bash
# 执行单条查询（NONE 认证下客户端会自动补全非空密码）
hive-go -u hive2://127.0.0.1:10000/default -n hive -e "SELECT 1 AS x, 'hello' AS s"

# 进入交互式 REPL（带语法高亮、Tab 补全与 !help / !hints）
hive-go -u hive2://127.0.0.1:10000/default -n hive

# 直接导出 GitHub 风格 Markdown 表格或 JSONL 管道给 jq
hive-go -u hive2://127.0.0.1:10000/default --output-format md -e "SELECT * FROM demo LIMIT 5"
hive-go -u hive2://127.0.0.1:10000/default --output-format jsonl -e "SELECT * FROM demo LIMIT 5" | jq .

# 使用 beeline-site.xml 中保存的连接别名，或离线查看帮助文档
hive-go -c prod -f report.sql
hive-go help output
```

### 作为 Go `database/sql` 驱动使用

```go
import (
	"database/sql"
	_ "github.com/wgzhao/hive-go/driver"
)

db, err := sql.Open("hive", "hive2://hive@127.0.0.1:10000/default")
```

根模块仅依赖 `github.com/apache/thrift`，CLI 专属依赖隔离在独立的 `cmd/hive-go` 子模块中。完整用法请参阅 [Go 库与驱动指南](docs/go-library.zh-CN.md)。

## 详细文档

| 文档 | 内容概览 |
|---|---|
| [配置、连接与认证](docs/configuration.zh-CN.md) | 连接 URL、多主机故障转移、`NONE`/`NOSASL`/`LDAP`、HTTP 与 TLS、`hive-site.xml`、`beeline-site.xml`、环境变量、`hive-go shim` |
| [交互式 REPL 与帮助体系](docs/repl-and-help.zh-CN.md) | Tab 补全、语法高亮、`!help` / `!hints` / `help()`、拼写建议与错误指引、全部 `!` 元命令参考 |
| [脚本、变量与输出格式](docs/scripts-and-output.zh-CN.md) | `-e`/`-f`/`-i`/`.hiverc`、`--hivevar`/`--hiveconf`、`--show-logs`、`--progress`、8 种输出格式、`--stream` 与退出码 |
| [Go 库与 `database/sql` 驱动](docs/go-library.zh-CN.md) | `database/sql` 驱动、原生 `hive.Client`、`hive.Value` 类型访问器、操作日志与进度回调 |
| [开发、端到端测试与协议说明](docs/development.zh-CN.md) | 源码编译与交叉编译、真实服务端 E2E 套件（`make e2e`）、Thrift 协议细节、代码生成与已知限制 |

## 当前状态与已知限制

`hive-go` 处于 1.0 之前的演进阶段（版本变更见 [CHANGELOG.md](CHANGELOG.md)），已针对 Apache Hive 3.1 与 4.0 完成端到端验证。当前暂不支持 Kerberos/GSSAPI、ZooKeeper 服务发现和自定义 SASL 机制。

## 社区与开源协议

- **讨论与反馈**：[GitHub Discussions](https://github.com/wgzhao/hive-go/discussions) · [Issues](https://github.com/wgzhao/hive-go/issues)
- **参与贡献与安全报告**：[CONTRIBUTING.md](CONTRIBUTING.md) · [SECURITY.md](SECURITY.md) · [CODE_OF_CONDUCT.md](CODE_OF_CONDUCT.md)
- **开源协议**：MIT（[LICENSE](LICENSE)）；`TCLIService` IDL 为 Apache-2.0（[NOTICE](NOTICE)）。
