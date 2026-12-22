[English](development.md) · **简体中文** · [← 返回 README](../README.zh-CN.md)

# 开发、端到端测试与协议说明

## 从源码构建

```bash
make build          # 在当前目录生成 ./hive-go
# 或
CGO_ENABLED=0 go build -trimpath -o hive-go ./cmd/hive-go
```

支持面向 Linux、macOS 和 Windows（`amd64` + `arm64`）的交叉编译：

```bash
make cross
```

## 端到端（E2E）测试

本项目不使用单元测试，而是通过连接真实 HiveServer2 的端到端测试进行验证：`make e2e` 会同时运行 CLI E2E 套件（`make e2e-cli`）和 Go 库 / `database/sql` 驱动 E2E 套件（`make e2e-lib`，启用 `-race`）。每个套件都会创建一个唯一命名的临时数据库，执行真实服务端用例，并在结束时删除该临时库。两者均要求显式设置 `HIVE_ALLOW_DDL=1`。

```bash
HIVE_HOST=127.0.0.1 \
HIVE_PORT=10000 \
HIVE_AUTH=none \
HIVE_USER=hive \
HIVE_ALLOW_DDL=1 \
make e2e          # 或 make e2e-cli / make e2e-lib
```

- 请将 `HIVE_HOST`/`HIVE_PORT` 替换为你的目标服务端地址。在已验证环境中，Hive 用户需为 `hive`（或其他对 HDFS warehouse 拥有写权限的用户）；测试库使用 `LOCATION '/tmp/<db>'` 创建，以确保 `DROP DATABASE ... CASCADE` 能彻底清理。
- `E2E_SLOW=1` 会额外运行查询取消测试用例；`UPDATE_GOLDEN=1` 会根据当前服务端输出重新生成 golden 文件。
- GitHub 的 `Tests` 工作流会在 Runner 上启动官方 `apache/hive:4.0.1` 镜像（内嵌 Derby metastore、`NONE` 认证、本地 MR 引擎）运行同一套 E2E 测试，并将每个用例的产物作为附件上传。

测试产物写入 `cmd/hive-go/e2e/artifacts/<UTC timestamp>_<pid>/`：

```text
env.txt            host/port/auth/user/version（不含密码）
commands.log       实际执行的命令
cases/<name>/      cmd、stdout、stderr、exit、diff/failure
report.txt         PASS/FAIL 汇总
report.json        机器可读的测试汇总
cleanup.stdout     清理结果（包含 remaining_databases=0）
```

### 已验证覆盖范围

已针对真实 HiveServer2 完成端到端验证：

- Hive `3.1.0.3.1.4.0-315`，协议 V10，`NONE` 认证
- 针对 Hive `4.0.1` 的 TLS（Binary 传输，含 CA 校验与跳过校验）、HTTP 及 HTTPS 传输链路
- `NONE`、`NOSASL` 与 `LDAP` 代码路径（仓库自带的 E2E 套件使用 `NONE` 运行；其余两种需在对应认证环境执行）
- 列式结果集、行式结果集以及 Hive 的 blob rowset（`binaryColumns` + `TCompactProtocol`）
- `--fetch-size 7` 分页读取 5000 行结果集
- NULL 位图、Unicode、字段内嵌换行/制表符、DECIMAL/DATE/TIMESTAMP、ARRAY/MAP/STRUCT 文本值、协议 V6 回退以及查询取消
- 会话属性与变量、初始化脚本、`--force`、自定义分隔符、流式表格、JSONL、Markdown、DSV、二进制格式、交互式帮助以及扩展 REPL 命令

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

生成后的代码已提交到仓库，日常构建无需安装 Thrift 编译器。如需从 `internal/tcliservice/TCLIService.thrift`（Apache Hive 4.0.0）重新生成：

```bash
sudo apt-get install thrift-compiler   # 0.19.0
make generate
```

## 已知限制

- 暂不支持 Kerberos/GSSAPI、ZooKeeper 服务发现或自定义 SASL 机制（因此无法连接大多数开启了 Kerberos 认证的生产集群）。
- HiveServer2 返回的复杂类型元数据仅包含基础的 `ARRAY`/`MAP`/`STRUCT` 标识，因此 CLI 会显示这些类型名而非 `ARRAY<STRING>`。
- 除非开启 `--stream`，否则 `table`、`vertical` 与 `markdown` 会全量缓冲结果集；CSV、TSV、DSV、JSON 和 JSONL 始终为流式输出。
- 客户端不包含 SQL 解析器，语句按原样发送到服务端执行。
