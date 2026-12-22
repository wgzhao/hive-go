**English** · [简体中文](configuration.zh-CN.md) · [← Back to README](../README.md)

# Configuration, Connection & Authentication

## Connection URLs

`hive-go` accepts three URL schemes:

```text
hive2://[user[:password]@]host1[:port][,host2[:port]][/database]
hive://[user[:password]@]host[:port][/database]
jdbc:hive2://host:10000/default;auth=NONE
```

- **Multi-host failover:** Comma-separated host lists perform sequential failover without requiring ZooKeeper.
- **Supported URL parameters** (`;` or `?` form): `;auth=...`, `;transportMode=...`, `;httpPath=...`, `;ssl=...`, `;hive.server2.proxy.user=...`, `;hiveconf:KEY=VALUE`, and `;hivevar:NAME=VALUE`.
- **Unsupported parameters:** Unknown properties are ignored; known unsupported ones (`principal`, `serviceDiscoveryMode`, `zookeeperNamespace`, and `saslQop=auth-int|auth-conf`) fail fast with an explicit error.

## Authentication

| Mode | Flag | Behavior |
|---|---|---|
| `none` | `--auth none` (default) | SASL PLAIN; the server does not verify the password. The client sends `x` if none is given. |
| `nosasl` | `--auth nosasl` | No SASL handshake; plain Thrift binary transport. |
| `ldap` | `--auth ldap` | SASL PLAIN with the supplied username and password. |

- `-w/--password-file` reads the password from a file (mutually exclusive with `-p`). A warning is printed if the file is accessible by other users.
- **Security note:** Enable TLS (`--ssl`, `;ssl=true`, or `--ssl-ca`) when using LDAP authentication so credentials are not sent in cleartext.
- Kerberos/GSSAPI, ZooKeeper service discovery, and custom SASL mechanisms are not currently supported.

## Transport & TLS

```bash
# Binary transport over TLS
hive-go -u "hive2://127.0.0.1:10000/default;ssl=true" --ssl-ca ca.pem -e "SELECT 1"

# HTTP / HTTPS transport (e.g. behind Apache Knox or an ingress controller)
hive-go -u "jdbc:hive2://127.0.0.1:10001/default;transportMode=http;httpPath=cliservice;ssl=true" \
  -n alice -w ~/.hive-pass -e "SELECT 1"
```

- `--transport binary|http` (or `;transportMode=http` in `--url`, or `hive.server2.transport.mode` in `hive-site.xml`). Default port is `10000` for binary and `10001` for HTTP; `--http-path` defaults to `cliservice`.
- `--ssl` (or `;ssl=true` or `hive.server2.use.SSL=true`) enables TLS 1.2+ using Go's standard `crypto/tls`.
- `--ssl-ca FILE` loads a PEM CA bundle; `--ssl-insecure` skips certificate verification for self-signed endpoints.

## Configuration Precedence

Settings are resolved in the following order (highest first):

1. Command-line flags
2. Values in `--url` (or `-c/--connection` alias)
3. Environment variables
4. `beeline-hs2-connection.xml` / `beeline-site.xml` (`~/.beeline`, `BEELINE_CONF_DIR`, `HIVE_CONF_DIR`)
5. `hive-site.xml` (`HIVE_CONF_DIR`, then `$HIVE_HOME/conf`)
6. Defaults (`localhost:10000`, `none`)

## Environment Variables

```text
HIVE_SERVER2_URL  HIVE_URL  HIVE_CONNECTION
HIVE_HOST  HIVE_PORT  HIVE_DATABASE  HIVE_USER  HIVE_PASSWORD  HIVE_PROXY_USER
HIVE_AUTH  HIVE_TRANSPORT  HIVE_HTTP_PATH
HIVE_SSL  HIVE_SSL_CA  HIVE_SSL_INSECURE
HIVE_PROTOCOL  HIVE_FETCH_SIZE  HIVE_OUTPUT_FORMAT  HIVE_DELIMITER_FOR_DSV
HIVE_SHOW_LOGS  HIVE_PROGRESS
HIVE_CONF_DIR  HIVE_HOME  BEELINE_CONF_DIR  NO_COLOR
```

## Hadoop & Beeline XML Config Files

- **`hive-site.xml`:** Reads `hive.server2.thrift.bind.host`, `hive.server2.thrift.port`, `hive.server2.thrift.http.port`, `hive.server2.thrift.http.path`, `hive.server2.authentication`, `hive.server2.transport.mode`, `hive.server2.use.SSL`, and `hive.server2.thrift.sasl.qop` (failing fast if `auth-int` or `auth-conf` is required in binary SASL mode). All properties are also seeded into `${hiveconf:...}` lookup.
- **`beeline-site.xml`:** Saved connection aliases (`beeline.hs2.jdbc.url.<name>`) can be selected via `-c/--connection <name>` or in-session `!connect @<name>`.
- **`beeline-hs2-connection.xml`:** Default connection properties (`beeline.hs2.connection.*`) are loaded automatically.

## Using as `hive` (Compatibility Shim)

The binary is named `hive-go` by default so it can safely coexist with the official Java `hive` CLI without overwriting existing binaries or scripts.

If you want to invoke it as `hive`:

- **Interactive shell only (safest — leaves scripts untouched):**

  ```bash
  alias hive=hive-go
  ```

- **Symlink shim (for both shells and scripts):**

  ```bash
  hive-go shim install              # creates 'hive' symlink next to hive-go
  hive-go shim install --dir ~/.local/bin
  hive-go shim status               # check symlink & PATH resolution
  hive-go shim uninstall            # remove only symlinks managed by hive-go
  ```

`shim install` refuses to overwrite an existing file or foreign symlink unless `--force` is passed. `hive --version` always identifies itself as `hive-go`.
