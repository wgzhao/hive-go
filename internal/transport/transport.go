// Package transport establishes the binary or HTTP Thrift transport used by
// HiveServer2. It implements the SASL PLAIN handshake for NONE/LDAP, plain
// (NOSASL) mode, TLS over TCP, and HTTP/HTTPS transport.
package transport

import (
	"context"
	"crypto/tls"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/apache/thrift/lib/go/thrift"
)

// AuthMode selects how the client authenticates to HiveServer2.
type AuthMode string

const (
	// AuthNone performs the SASL PLAIN handshake without a server-side
	// password check. Hive still requires a non-empty password field.
	AuthNone AuthMode = "none"
	// AuthNosASL skips SASL entirely.
	AuthNosASL AuthMode = "nosasl"
	// AuthLDAP performs the SASL PLAIN handshake against an LDAP-backed
	// HiveServer2.
	AuthLDAP AuthMode = "ldap"
)

// TransportMode selects how Thrift messages are carried to HiveServer2.
type TransportMode string

const (
	// TransportBinary uses Thrift over TCP (with SASL framing or NOSASL).
	TransportBinary TransportMode = "binary"
	// TransportHTTP uses Thrift over HTTP/HTTPS POST requests.
	TransportHTTP TransportMode = "http"
)

const (
	defaultHandshakeTimeout = 15 * time.Second
	defaultMaxFrameSize     = 64 * 1024 * 1024
)

// Config describes a HiveServer2 connection.
type Config struct {
	Host           string
	Port           int
	Auth           AuthMode
	Transport      TransportMode
	HTTPPath       string
	SSL            bool
	SSLCAFile      string
	SSLInsecure    bool
	Username       string
	Password       string
	ConnectTimeout time.Duration
	SocketTimeout  time.Duration
	MaxFrameSize   int32
}

// Address returns the host:port dial address.
func (c Config) Address() string {
	return net.JoinHostPort(c.Host, strconv.Itoa(c.Port))
}

// Dial connects to HiveServer2 and returns a Thrift transport ready for the
// TCLIService protocol. The caller owns the returned transport and must close
// it.
func Dial(ctx context.Context, cfg Config) (thrift.TTransport, error) {
	if cfg.Host == "" {
		return nil, fmt.Errorf("transport: empty host")
	}
	if cfg.Port <= 0 || cfg.Port > 65535 {
		return nil, fmt.Errorf("transport: invalid port %d", cfg.Port)
	}
	switch cfg.Auth {
	case AuthNone, AuthLDAP, AuthNosASL:
	default:
		return nil, fmt.Errorf("transport: unsupported auth mode %q (supported: none, nosasl, ldap)", cfg.Auth)
	}

	mode := TransportMode(strings.ToLower(strings.TrimSpace(string(cfg.Transport))))
	if mode == "" {
		mode = TransportBinary
	}
	switch mode {
	case TransportBinary:
	case TransportHTTP:
		return dialHTTP(cfg)
	default:
		return nil, fmt.Errorf("transport: unsupported transport mode %q (supported: binary, http)", cfg.Transport)
	}

	dialer := &net.Dialer{Timeout: cfg.ConnectTimeout}
	var (
		conn net.Conn
		err  error
	)
	if cfg.SSL {
		tlsCfg, tlsErr := buildTLSConfig(cfg)
		if tlsErr != nil {
			return nil, tlsErr
		}
		tlsDialer := &tls.Dialer{NetDialer: dialer, Config: tlsCfg}
		conn, err = tlsDialer.DialContext(ctx, "tcp", cfg.Address())
	} else {
		conn, err = dialer.DialContext(ctx, "tcp", cfg.Address())
	}
	if err != nil {
		return nil, fmt.Errorf("connect to %s: %w", cfg.Address(), err)
	}

	maxFrame := cfg.MaxFrameSize
	if maxFrame <= 0 {
		maxFrame = defaultMaxFrameSize
	}
	conf := &thrift.TConfiguration{
		ConnectTimeout: cfg.ConnectTimeout,
		SocketTimeout:  cfg.SocketTimeout,
		MaxFrameSize:   maxFrame,
		MaxMessageSize: maxFrame,
	}
	base := thrift.NewTSocketFromConnConf(conn, conf)

	if cfg.Auth == AuthNosASL {
		return thrift.NewTBufferedTransport(base, 8192), nil
	}

	handshakeTimeout := cfg.ConnectTimeout
	if handshakeTimeout <= 0 {
		handshakeTimeout = defaultHandshakeTimeout
	}
	_ = conn.SetDeadline(time.Now().Add(handshakeTimeout))
	if err := saslPlainHandshake(conn, cfg.Username, cfg.Password); err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("%w (if the server is configured for NOSASL, use --auth nosasl)", err)
	}
	_ = conn.SetDeadline(time.Time{})

	// After a PLAIN handshake there is no SASL security layer: Thrift
	// messages are standard framed messages.
	return thrift.NewTFramedTransportConf(base, conf), nil
}
