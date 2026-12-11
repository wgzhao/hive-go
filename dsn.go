package hive

import (
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// ParseDSN parses a HiveServer2 connection string into a Config.
//
// Supported URL forms:
//
//	hive2://[user[:password]@]host1[:port][,host2[:port]][/database][;k=v...][?k=v...]
//	hive://[user[:password]@]host[:port][/database][;k=v...][?k=v...]
//	jdbc:hive2://host:10000/default;auth=NONE;transportMode=http;httpPath=cliservice;ssl=true
//
// Recognized parameters (in either semicolon or query-string form):
//   - auth: none, nosasl, ldap
//   - user / username, password
//   - hive.server2.proxy.user
//   - transportMode / transport.mode: binary, http
//   - httpPath
//   - ssl, sslCA / sslCAFile, sslInsecure
//   - fetchSize, connectTimeout, socketTimeout, queryTimeout, protocol
//   - saslQop / sasl.qop (auth-int and auth-conf are rejected in binary mode)
//   - hiveconf:<key>=<value> (added to Config.SessionConfig)
//
// Unsupported JDBC parameters such as principal, serviceDiscoveryMode (other
// than none), and zookeeperNamespace return an explicit error.
func ParseDSN(dsn string) (Config, error) {
	raw := strings.TrimSpace(dsn)
	if raw == "" {
		return Config{}, fmt.Errorf("hive: empty DSN")
	}
	if strings.HasPrefix(strings.ToLower(raw), "jdbc:") {
		raw = raw[len("jdbc:"):]
	}
	schemeEnd := strings.Index(raw, "://")
	if schemeEnd < 0 {
		return Config{}, fmt.Errorf("hive: invalid DSN %q: missing scheme (use hive2:// or hive://)", dsn)
	}
	scheme := strings.ToLower(raw[:schemeEnd])
	switch scheme {
	case "hive2", "hive":
	default:
		return Config{}, fmt.Errorf("hive: unsupported DSN scheme %q (use hive2:// or hive://)", raw[:schemeEnd])
	}

	rest := raw[schemeEnd+3:]
	authEnd := strings.IndexAny(rest, "/?;#")
	var authority, suffix string
	if authEnd < 0 {
		authority = rest
	} else {
		authority = rest[:authEnd]
		suffix = rest[authEnd:]
	}

	var userinfo, hostList string
	if at := strings.LastIndexByte(authority, '@'); at >= 0 {
		userinfo = authority[:at]
		hostList = authority[at+1:]
	} else {
		hostList = authority
	}

	hosts, firstHost, firstPort, err := parseDSNHostList(hostList)
	if err != nil {
		return Config{}, fmt.Errorf("hive: DSN %q: %w", dsn, err)
	}

	synthetic := scheme + "://"
	if userinfo != "" {
		synthetic += userinfo + "@"
	}
	synthetic += "placeholder"
	if suffix != "" && suffix[0] == ';' {
		synthetic += "/" + suffix
	} else {
		synthetic += suffix
	}
	u, err := url.Parse(synthetic)
	if err != nil {
		return Config{}, fmt.Errorf("hive: invalid DSN %q: %w", dsn, err)
	}

	cfg := Config{
		Host: firstHost,
		Port: firstPort,
	}
	if len(hosts) > 1 {
		cfg.Hosts = hosts
	}
	if u.User != nil {
		cfg.Username = u.User.Username()
		if pass, ok := u.User.Password(); ok {
			cfg.Password = pass
		}
	}

	var saslQop string
	applyParam := func(key, value string) error {
		lowerKey := strings.ToLower(key)
		switch {
		case lowerKey == "auth":
			if value != "" {
				auth, err := parseDSNAuth(value)
				if err != nil {
					return err
				}
				cfg.Auth = auth
			}
		case lowerKey == "user" || lowerKey == "username":
			cfg.Username = value
		case lowerKey == "password":
			cfg.Password = value
		case lowerKey == "hive.server2.proxy.user":
			cfg.ProxyUser = value
		case lowerKey == "sasl.qop" || lowerKey == "saslqop":
			saslQop = value
		case lowerKey == "transportmode" || lowerKey == "transport.mode":
			if value != "" {
				mode, err := parseDSNTransport(value)
				if err != nil {
					return err
				}
				cfg.Transport = mode
			}
		case lowerKey == "httppath":
			cfg.HTTPPath = value
		case lowerKey == "ssl":
			if value != "" {
				b, err := parseDSNBool(value)
				if err != nil {
					return fmt.Errorf("hive: DSN ssl: %w", err)
				}
				cfg.SSL = b
			}
		case lowerKey == "sslca" || lowerKey == "sslcafile":
			cfg.SSLCAFile = value
			if value != "" {
				cfg.SSL = true
			}
		case lowerKey == "sslinsecure":
			if value != "" {
				b, err := parseDSNBool(value)
				if err != nil {
					return fmt.Errorf("hive: DSN sslInsecure: %w", err)
				}
				cfg.SSLInsecure = b
				if b {
					cfg.SSL = true
				}
			}
		case lowerKey == "fetchsize":
			if value != "" {
				n, err := strconv.Atoi(value)
				if err != nil || n <= 0 {
					return fmt.Errorf("hive: DSN fetchSize: invalid value %q", value)
				}
				cfg.FetchSize = n
			}
		case lowerKey == "connecttimeout":
			if value != "" {
				d, err := parseDSNDuration(value)
				if err != nil {
					return fmt.Errorf("hive: DSN connectTimeout: %w", err)
				}
				cfg.ConnectTimeout = d
			}
		case lowerKey == "sockettimeout":
			if value != "" {
				d, err := parseDSNDuration(value)
				if err != nil {
					return fmt.Errorf("hive: DSN socketTimeout: %w", err)
				}
				cfg.SocketTimeout = d
			}
		case lowerKey == "querytimeout":
			if value != "" {
				n, err := strconv.Atoi(value)
				if err != nil || n < 0 {
					return fmt.Errorf("hive: DSN queryTimeout: invalid value %q", value)
				}
				cfg.QueryTimeout = n
			}
		case lowerKey == "protocol":
			cfg.Protocol = value
		case lowerKey == "servicediscoverymode":
			if value != "" && !strings.EqualFold(value, "none") {
				return fmt.Errorf("hive: ZooKeeper service discovery is not supported; use a single host or comma-separated host list")
			}
		case lowerKey == "zookeepernamespace":
			return fmt.Errorf("hive: ZooKeeper service discovery is not supported; use a single host or comma-separated host list")
		case lowerKey == "principal":
			return fmt.Errorf("hive: Kerberos authentication is not supported")
		case strings.HasPrefix(lowerKey, "hiveconf:"):
			confKey := strings.TrimSpace(key[len("hiveconf:"):])
			if confKey == "" {
				return fmt.Errorf("hive: empty hiveconf key in DSN")
			}
			if cfg.SessionConfig == nil {
				cfg.SessionConfig = make(map[string]string)
			}
			cfg.SessionConfig[confKey] = value
		}
		return nil
	}

	path := strings.TrimPrefix(u.Path, "/")
	parts := strings.Split(path, ";")
	if len(parts) > 0 && parts[0] != "" {
		db, err := url.PathUnescape(parts[0])
		if err != nil {
			return Config{}, fmt.Errorf("hive: invalid database in DSN: %w", err)
		}
		cfg.Database = db
	}
	for _, p := range parts[1:] {
		key, value, ok := strings.Cut(p, "=")
		if !ok {
			continue
		}
		if err := applyParam(strings.TrimSpace(key), strings.TrimSpace(value)); err != nil {
			return Config{}, err
		}
	}

	q := u.Query()
	for key, values := range q {
		value := ""
		if len(values) > 0 {
			value = values[len(values)-1]
		}
		if err := applyParam(strings.TrimSpace(key), strings.TrimSpace(value)); err != nil {
			return Config{}, err
		}
	}

	if saslQop != "" {
		mode := cfg.Transport
		if mode == "" {
			mode = TransportBinary
		}
		auth := cfg.Auth
		if auth == "" {
			auth = AuthNone
		}
		if mode == TransportBinary && auth != AuthNoSASL {
			switch strings.ToLower(strings.TrimSpace(saslQop)) {
			case "", "auth":
			case "auth-int", "auth-conf":
				return Config{}, fmt.Errorf("hive: SASL QOP %q is not supported (only auth is supported; use SSL/TLS for encryption)", saslQop)
			default:
				return Config{}, fmt.Errorf("hive: unsupported SASL QOP %q", saslQop)
			}
		}
	}

	return cfg, nil
}

func parseDSNHostList(hostList string) (hosts []string, firstHost string, firstPort int, err error) {
	hostList = strings.TrimSpace(hostList)
	if hostList == "" {
		return nil, "", 0, fmt.Errorf("has no host")
	}
	rawParts := strings.Split(hostList, ",")
	hosts = make([]string, 0, len(rawParts))
	for i, part := range rawParts {
		part = strings.TrimSpace(part)
		if part == "" {
			return nil, "", 0, fmt.Errorf("empty host entry in host list")
		}
		h, p, err := splitDSNHostPort(part)
		if err != nil {
			return nil, "", 0, err
		}
		if i == 0 {
			firstHost = h
			firstPort = p
		}
		if p != 0 {
			hosts = append(hosts, net.JoinHostPort(h, strconv.Itoa(p)))
		} else {
			hosts = append(hosts, h)
		}
	}
	return hosts, firstHost, firstPort, nil
}

func splitDSNHostPort(entry string) (string, int, error) {
	if strings.HasPrefix(entry, "[") {
		if h, pStr, err := net.SplitHostPort(entry); err == nil {
			if h == "" {
				return "", 0, fmt.Errorf("empty host in %q", entry)
			}
			p, err := parsePortNumber(pStr)
			if err != nil {
				return "", 0, err
			}
			return h, p, nil
		}
		if strings.HasSuffix(entry, "]") {
			h := entry[1 : len(entry)-1]
			if h == "" {
				return "", 0, fmt.Errorf("empty host in %q", entry)
			}
			return h, 0, nil
		}
		return "", 0, fmt.Errorf("invalid host %q", entry)
	}
	if strings.Count(entry, ":") == 1 {
		h, pStr, err := net.SplitHostPort(entry)
		if err != nil || h == "" {
			return "", 0, fmt.Errorf("invalid host %q", entry)
		}
		p, err := parsePortNumber(pStr)
		if err != nil {
			return "", 0, err
		}
		return h, p, nil
	}
	if strings.Contains(entry, ":") {
		return "", 0, fmt.Errorf("invalid host %q (wrap IPv6 addresses in brackets)", entry)
	}
	return entry, 0, nil
}

func parseDSNAuth(s string) (AuthMode, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "none":
		return AuthNone, nil
	case "nosasl":
		return AuthNoSASL, nil
	case "ldap":
		return AuthLDAP, nil
	case "kerberos":
		return "", fmt.Errorf("hive: Kerberos authentication is not supported")
	default:
		return "", fmt.Errorf("hive: unsupported auth %q (use none, nosasl or ldap)", s)
	}
}

func parseDSNTransport(s string) (TransportMode, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "binary":
		return TransportBinary, nil
	case "http", "https":
		return TransportHTTP, nil
	default:
		return "", fmt.Errorf("hive: unsupported transport %q (use binary or http)", s)
	}
}

func parseDSNBool(s string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "1", "t", "true", "yes", "on":
		return true, nil
	case "0", "f", "false", "no", "off":
		return false, nil
	default:
		return false, fmt.Errorf("invalid boolean %q", s)
	}
}

func parseDSNDuration(s string) (time.Duration, error) {
	if d, err := time.ParseDuration(s); err == nil {
		if d < 0 {
			return 0, fmt.Errorf("duration must be non-negative: %q", s)
		}
		return d, nil
	}
	if secs, err := strconv.Atoi(s); err == nil && secs >= 0 {
		return time.Duration(secs) * time.Second, nil
	}
	return 0, fmt.Errorf("invalid duration %q", s)
}
