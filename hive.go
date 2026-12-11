// Package hive implements a small, dependency-light HiveServer2 client.
//
// It speaks the Thrift TCLIService protocol directly (binary or HTTP
// transport, with optional TLS) and supports NONE, NOSASL and LDAP
// authentication. Kerberos and ZooKeeper discovery are out of scope.
package hive

import (
	"fmt"
	"net"
	"os"
	"os/user"
	"strconv"
	"strings"
	"time"
)

// AuthMode selects the HiveServer2 authentication mechanism.
type AuthMode string

const (
	// AuthNone uses SASL PLAIN without a server-side password check.
	AuthNone AuthMode = "none"
	// AuthNoSASL skips SASL entirely.
	AuthNoSASL AuthMode = "nosasl"
	// AuthNosASL is a deprecated alias for AuthNoSASL.
	AuthNosASL AuthMode = AuthNoSASL
	// AuthLDAP uses SASL PLAIN with LDAP-backed credentials.
	AuthLDAP AuthMode = "ldap"
)

// TransportMode selects the HiveServer2 Thrift transport mode.
type TransportMode string

const (
	// TransportBinary uses Thrift over TCP (SASL PLAIN or NOSASL).
	TransportBinary TransportMode = "binary"
	// TransportHTTP uses Thrift over HTTP/HTTPS POST requests.
	TransportHTTP TransportMode = "http"
)

// Protocol selects the TCLIService protocol version requested from the server.
const (
	ProtocolAuto = "auto"
	ProtocolV10  = "v10"
	ProtocolV6   = "v6"
)

// ProgressUpdate holds a server-reported query progress snapshot.
type ProgressUpdate struct {
	Headers       []string
	Rows          [][]string
	Percentage    float64 // 0..100
	Status        string
	FooterSummary string
	StartTime     int64
}

// Config describes a HiveServer2 connection and client defaults.
type Config struct {
	Host string
	Port int
	// Hosts is an optional ordered list of "host" or "host:port" endpoints for
	// basic multi-host failover without ZooKeeper. When set, Connect tries each
	// host in order and updates Host/Port to the endpoint that succeeds.
	Hosts    []string
	Database string
	Auth     AuthMode
	// Transport is "binary" (default) or "http".
	Transport TransportMode
	// HTTPPath is the HTTP endpoint path (default "cliservice") when Transport
	// is TransportHTTP.
	HTTPPath string
	// SSL enables TLS 1.2+. Setting SSLCAFile or SSLInsecure also enables SSL.
	SSL         bool
	SSLCAFile   string
	SSLInsecure bool
	Username    string
	Password    string
	// ProxyUser sets hive.server2.proxy.user in TOpenSessionReq.Configuration
	// for HiveServer2 doAs impersonation.
	ProxyUser string

	FetchSize int

	ConnectTimeout time.Duration
	SocketTimeout  time.Duration
	QueryTimeout   int // seconds; 0 means the server default

	// Protocol is "auto" (request V10, retry V6 on a protocol error),
	// "v10" or "v6".
	Protocol string

	// SessionConfig is sent with OpenSession and applies to the whole
	// session (for example hive.execution.engine).
	SessionConfig map[string]string

	// ConfOverlay is applied to every ExecuteStatement call. It is useful
	// for session-local settings such as hive.execution.engine.
	ConfOverlay map[string]string

	// Logf, when set, receives verbose diagnostic messages (query ID,
	// operation state and server progress). It must be safe to call from
	// the goroutine executing the statement.
	Logf func(format string, args ...any)

	// OperationLogFunc, when set, receives server-side operation log lines
	// fetched via FetchResults(fetchType=1) while a statement executes.
	OperationLogFunc func(lines []string)

	// ProgressFunc, when set, receives server progress snapshots from
	// GetOperationStatus while a statement executes.
	ProgressFunc func(ProgressUpdate)
}

func (c *Config) normalize() error {
	c.Transport = TransportMode(strings.ToLower(strings.TrimSpace(string(c.Transport))))
	if c.Transport == "" {
		c.Transport = TransportBinary
	}
	switch c.Transport {
	case TransportBinary:
	case TransportHTTP:
		if strings.TrimSpace(c.HTTPPath) == "" {
			c.HTTPPath = "cliservice"
		}
	default:
		return fmt.Errorf("unsupported transport %q (use binary or http)", c.Transport)
	}

	if c.SSLCAFile != "" || c.SSLInsecure {
		c.SSL = true
	}

	if c.Port == 0 {
		if c.Transport == TransportHTTP {
			c.Port = 10001
		} else {
			c.Port = 10000
		}
	}
	if c.Port < 0 || c.Port > 65535 {
		return fmt.Errorf("invalid port %d", c.Port)
	}

	if len(c.Hosts) > 0 {
		eps, err := parseEndpoints(c.Hosts, c.Port)
		if err != nil {
			return err
		}
		if c.Host == "" {
			c.Host = eps[0].host
		}
	} else if c.Host == "" {
		c.Host = "localhost"
	}

	c.Auth = AuthMode(strings.ToLower(string(c.Auth)))
	if c.Auth == "" {
		c.Auth = AuthNone
	}
	switch c.Auth {
	case AuthNone, AuthNosASL, AuthLDAP:
	default:
		return fmt.Errorf("unsupported auth %q (use none, nosasl or ldap)", c.Auth)
	}

	if c.Username == "" {
		c.Username = defaultUsername()
	}
	if c.Password == "" {
		if c.Auth == AuthLDAP {
			return fmt.Errorf("LDAP authentication requires a non-empty password")
		}
		// HiveServer2 with auth=none ignores the password but requires the
		// field to be present and non-empty.
		c.Password = "x"
	}

	if c.FetchSize <= 0 {
		c.FetchSize = 1000
	}
	if c.ConnectTimeout <= 0 {
		c.ConnectTimeout = 10 * time.Second
	}
	if c.SocketTimeout < 0 {
		c.SocketTimeout = 0
	}
	if c.QueryTimeout < 0 {
		c.QueryTimeout = 0
	}

	c.Protocol = strings.ToLower(strings.TrimSpace(c.Protocol))
	if c.Protocol == "" {
		c.Protocol = ProtocolAuto
	}
	switch c.Protocol {
	case ProtocolAuto, ProtocolV10, ProtocolV6:
	default:
		return fmt.Errorf("unsupported protocol %q (use auto, v10 or v6)", c.Protocol)
	}
	return nil
}

func defaultUsername() string {
	if u, err := user.Current(); err == nil && u.Username != "" {
		return u.Username
	}
	if u := os.Getenv("USER"); u != "" {
		return u
	}
	return "hive"
}

type endpoint struct {
	host string
	port int
}

func (c *Config) endpoints() []endpoint {
	if len(c.Hosts) == 0 {
		return []endpoint{{host: c.Host, port: c.Port}}
	}
	eps, err := parseEndpoints(c.Hosts, c.Port)
	if err != nil || len(eps) == 0 {
		return []endpoint{{host: c.Host, port: c.Port}}
	}
	return eps
}

func parseEndpoints(entries []string, defaultPort int) ([]endpoint, error) {
	eps := make([]endpoint, 0, len(entries))
	for _, raw := range entries {
		entry := strings.TrimSpace(raw)
		if entry == "" {
			return nil, fmt.Errorf("empty host entry in Hosts")
		}
		ep, err := parseEndpoint(entry, defaultPort)
		if err != nil {
			return nil, err
		}
		eps = append(eps, ep)
	}
	if len(eps) == 0 {
		return nil, fmt.Errorf("empty host list")
	}
	return eps, nil
}

func parseEndpoint(entry string, defaultPort int) (endpoint, error) {
	if strings.HasPrefix(entry, "[") {
		if host, portStr, err := net.SplitHostPort(entry); err == nil {
			port, err := parsePortNumber(portStr)
			if err != nil {
				return endpoint{}, err
			}
			if host == "" {
				return endpoint{}, fmt.Errorf("empty host in %q", entry)
			}
			return endpoint{host: host, port: port}, nil
		}
		if strings.HasSuffix(entry, "]") {
			host := entry[1 : len(entry)-1]
			if host == "" {
				return endpoint{}, fmt.Errorf("empty host in %q", entry)
			}
			return endpoint{host: host, port: defaultPort}, nil
		}
		return endpoint{}, fmt.Errorf("invalid host %q", entry)
	}

	if strings.Count(entry, ":") == 1 {
		host, portStr, err := net.SplitHostPort(entry)
		if err != nil {
			return endpoint{}, fmt.Errorf("invalid host %q: %w", entry, err)
		}
		if host == "" {
			return endpoint{}, fmt.Errorf("empty host in %q", entry)
		}
		port, err := parsePortNumber(portStr)
		if err != nil {
			return endpoint{}, err
		}
		return endpoint{host: host, port: port}, nil
	}
	if strings.Contains(entry, ":") {
		// Bare IPv6 address without brackets.
		return endpoint{host: entry, port: defaultPort}, nil
	}
	return endpoint{host: entry, port: defaultPort}, nil
}

func parsePortNumber(s string) (int, error) {
	port, err := strconv.Atoi(s)
	if err != nil || port <= 0 || port > 65535 {
		return 0, fmt.Errorf("invalid port %q", s)
	}
	return port, nil
}

// Column describes one column in a result set.
type Column struct {
	Name    string
	Type    string // display type, e.g. INT, DECIMAL(10,2), ARRAY<STRING>
	TypeID  string // primitive TTypeId name, e.g. INT_TYPE; empty for complex types
	Comment string
}

// Kind classifies a Value for output formatting.
type Kind int

const (
	KindString Kind = iota
	KindNumber
	KindBool
	KindBinary
)

// Value is one cell of a result row. Hive returns timestamps, decimals and
// complex values as strings, so Text is the canonical display representation,
// while typed accessors (Bool, Int64, Float64, Bytes, Any) expose the native
// Go values decoded from Thrift without re-parsing.
type Value struct {
	Null bool
	Text string
	Kind Kind
	raw  any
}

// String returns the canonical textual representation of the value.
func (v Value) String() string {
	return v.Text
}

// Any returns the underlying native Go value (bool, int64, float64, []byte,
// or string), or nil when Null is true.
func (v Value) Any() any {
	if v.Null {
		return nil
	}
	if v.raw != nil {
		return v.raw
	}
	return v.Text
}

// Bool returns the boolean value, or an error if the value is null or not a boolean.
func (v Value) Bool() (bool, error) {
	if v.Null {
		return false, fmt.Errorf("hive: value is null")
	}
	if b, ok := v.raw.(bool); ok {
		return b, nil
	}
	return strconv.ParseBool(v.Text)
}

// Int64 returns the integer value, or an error if the value is null or not an integer.
func (v Value) Int64() (int64, error) {
	if v.Null {
		return 0, fmt.Errorf("hive: value is null")
	}
	if n, ok := v.raw.(int64); ok {
		return n, nil
	}
	return strconv.ParseInt(v.Text, 10, 64)
}

// Float64 returns the floating-point value, or an error if the value is null or not numeric.
func (v Value) Float64() (float64, error) {
	if v.Null {
		return 0, fmt.Errorf("hive: value is null")
	}
	switch n := v.raw.(type) {
	case float64:
		return n, nil
	case int64:
		return float64(n), nil
	}
	return strconv.ParseFloat(v.Text, 64)
}

// Bytes returns the raw byte slice for binary or string values, or nil when null.
func (v Value) Bytes() ([]byte, error) {
	if v.Null {
		return nil, nil
	}
	if b, ok := v.raw.([]byte); ok {
		out := make([]byte, len(b))
		copy(out, b)
		return out, nil
	}
	return []byte(v.Text), nil
}

// Row is one result row.
type Row []Value
