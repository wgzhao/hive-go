[English](configuration.md) · **简体中文** · [← 返回 README](../README.zh-CN.md)

# 配置、连接与认证

## 连接 URL 格式

`hive-go` 支持三种 URL 前缀：

```text
hive2://[user[:password]@]host1[:port][,host2[:port]][/database]
hive://[user[:password]@]host[:port][/database]
jdbc:hive2://host:10000/default;auth=NONE
```

- **多主机故障转移**：逗号分隔的多个主机地址支持按顺序自动故障转移（failover），无需依赖 ZooKeeper。
- **支持的 URL 参数**（`;` 或 `?` 形式）：`;auth=...`、`;transportMode=...`、`;httpPath=...`、`;ssl=...`、`;hive.server2.proxy.user=...`、`;hiveconf:KEY=VALUE` 以及 `;hivevar:NAME=VALUE`。
- **不支持的参数**：未知属性会被忽略；已知但明确不支持的属性（如 `principal`、`serviceDiscoveryMode`、`zookeeperNamespace` 以及 `saslQop=auth-int|auth-conf`）会快速失败并给出明确提示。

## 认证方式

| 模式 | 参数 | 行为 |
|---|---|---|
| `none` | `--auth none`（默认） | 使用 SASL PLAIN；服务端不校验密码，未提供密码时客户端自动发送 `x`。 |
| `nosasl` | `--auth nosasl` | 不进行 SASL 握手，直接使用标准 Thrift Binary 传输。 |
| `ldap` | `--auth ldap` | 使用提供的用户名和密码进行 SASL PLAIN 认证。 |

- `-w/--password-file` 从文件读取密码（不能与 `-p` 同时使用）。若该文件对其他用户可读，会打印安全警告。
- **安全提示**：使用 LDAP 认证时，请务必开启 TLS（`--ssl`、`;ssl=true` 或 `--ssl-ca`），避免凭据以明文传输。
- Kerberos/GSSAPI、ZooKeeper 服务发现和自定义 SASL 机制目前不在支持范围内。

## 传输模式与 TLS

```bash
# 基于 TLS 的 Binary 传输
hive-go -u "hive2://127.0.0.1:10000/default;ssl=true" --ssl-ca ca.pem -e "SELECT 1"

# HTTP / HTTPS 传输（例如经过 Apache Knox 或 Ingress Controller 代理）
hive-go -u "jdbc:hive2://127.0.0.1:10001/default;transportMode=http;httpPath=cliservice;ssl=true" \
  -n alice -w ~/.hive-pass -e "SELECT 1"
```

- `--transport binary|http`（也可在 `--url` 中指定 `;transportMode=http`，或在 `hive-site.xml` 中配置 `hive.server2.transport.mode`）。Binary 默认端口为 `10000`，HTTP 默认端口为 `10001`；`--http-path` 默认为 `cliservice`。
- `--ssl`（或 `;ssl=true` / `hive.server2.use.SSL=true`）使用 Go 标准库 `crypto/tls` 启用 TLS 1.2+。
- `--ssl-ca FILE` 用于加载 PEM 格式 CA 证书；`--ssl-insecure` 可跳过自签名证书校验。

## 配置优先级

配置按以下顺序解析（从高到低）：

1. 命令行参数
2. `--url`（或 `-c/--connection` 别名）中的参数
3. 环境变量
4. `beeline-hs2-connection.xml` / `beeline-site.xml`（依次查找 `~/.beeline`、`BEELINE_CONF_DIR`、`HIVE_CONF_DIR`）
5. `hive-site.xml`（依次查找 `HIVE_CONF_DIR`、`$HIVE_HOME/conf`）
6. 默认值（`localhost:10000`、`none`）

## 环境变量

```text
HIVE_SERVER2_URL  HIVE_URL  HIVE_CONNECTION
HIVE_HOST  HIVE_PORT  HIVE_DATABASE  HIVE_USER  HIVE_PASSWORD  HIVE_PROXY_USER
HIVE_AUTH  HIVE_TRANSPORT  HIVE_HTTP_PATH
HIVE_SSL  HIVE_SSL_CA  HIVE_SSL_INSECURE
HIVE_PROTOCOL  HIVE_FETCH_SIZE  HIVE_OUTPUT_FORMAT  HIVE_DELIMITER_FOR_DSV
HIVE_SHOW_LOGS  HIVE_PROGRESS
HIVE_CONF_DIR  HIVE_HOME  BEELINE_CONF_DIR  NO_COLOR
```

## Hadoop 与 Beeline XML 配置文件

- **`hive-site.xml`**：自动读取 `hive.server2.thrift.bind.host`、`hive.server2.thrift.port`、`hive.server2.thrift.http.port`、`hive.server2.thrift.http.path`、`hive.server2.authentication`、`hive.server2.transport.mode`、`hive.server2.use.SSL` 以及 `hive.server2.thrift.sasl.qop`（若 Binary SASL 模式要求 `auth-int` 或 `auth-conf` 则快速失败），并将所有属性注入 `${hiveconf:...}` 查找表。
- **`beeline-site.xml`**：保存的连接别名（`beeline.hs2.jdbc.url.<name>`）可通过 `-c/--connection <name>` 或会话内 `!connect @<name>` 选用。
- **`beeline-hs2-connection.xml`**：默认连接属性（`beeline.hs2.connection.*`）会自动加载。

## 作为 `hive` 命令使用（兼容软链 shim）

默认二进制名为 `hive-go`，方便在已有 Java 版 `hive` 的机器上安全共存与并行试用，不会意外覆盖现有命令或脚本。

如需直接以 `hive` 名称调用，提供两种方式：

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
