package hive

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"

	"github.com/apache/thrift/lib/go/thrift"
	"github.com/wgzhao/hive-go/internal/tcliservice"
	"github.com/wgzhao/hive-go/internal/transport"
)

// Client is a single HiveServer2 session. It is not safe for concurrent use:
// serialize Execute/Result.Next calls on one goroutine. Cancellation is done
// through the context passed to Execute.
type Client struct {
	cfg     Config
	tr      thrift.TTransport
	tc      *tcliservice.TCLIServiceClient
	session *tcliservice.TSessionHandle
	proto   tcliservice.TProtocolVersion

	closeOnce sync.Once
	closeErr  error
}

// Connect opens a transport connection and a HiveServer2 session. When
// Config.Hosts lists multiple endpoints, they are tried in order until one
// succeeds.
func Connect(ctx context.Context, cfg Config) (*Client, error) {
	if err := cfg.normalize(); err != nil {
		return nil, err
	}
	endpoints := cfg.endpoints()
	c := &Client{cfg: cfg}

	var lastErr error
	var lastEP endpoint
	connected := false
	for i, ep := range endpoints {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		c.cfg.Host = ep.host
		c.cfg.Port = ep.port
		if err := c.connectAndOpenSession(ctx); err != nil {
			lastErr = err
			lastEP = ep
			if i+1 < len(endpoints) {
				c.logf("failed to connect to %s:%d (%v); trying next host", ep.host, ep.port, err)
			}
			continue
		}
		connected = true
		break
	}
	if !connected {
		if len(endpoints) == 1 {
			return nil, lastErr
		}
		return nil, fmt.Errorf("all %d hosts failed (last %s:%d): %w", len(endpoints), lastEP.host, lastEP.port, lastErr)
	}

	if cfg.Database != "" && !strings.EqualFold(cfg.Database, "default") {
		res, err := c.Execute(ctx, "USE "+quoteIdent(cfg.Database))
		if err != nil {
			_ = c.Close()
			return nil, fmt.Errorf("use database %q: %w", cfg.Database, err)
		}
		if err := res.Close(); err != nil {
			_ = c.Close()
			return nil, fmt.Errorf("use database %q: %w", cfg.Database, err)
		}
	}
	return c, nil
}

func (c *Client) connectAndOpenSession(ctx context.Context) error {
	if err := c.connect(ctx); err != nil {
		return err
	}

	proto, fallback := requestedProtocol(c.cfg.Protocol)
	if err := c.openSession(ctx, proto); err != nil {
		if c.cfg.Transport == TransportBinary && c.cfg.Auth == AuthNosASL && errors.Is(err, io.EOF) {
			err = fmt.Errorf("%w (the server may require SASL; try --auth none)", err)
		}
		if !fallback || !isProtocolError(err) {
			_ = c.disconnect()
			return err
		}
		// Reconnect so the V6 handshake starts from a clean stream.
		_ = c.disconnect()
		if err := c.connect(ctx); err != nil {
			return err
		}
		if err := c.openSession(ctx, tcliservice.TProtocolVersion_HIVE_CLI_SERVICE_PROTOCOL_V6); err != nil {
			_ = c.disconnect()
			return err
		}
	}
	return nil
}

func (c *Client) connect(ctx context.Context) error {
	tr, err := transport.Dial(ctx, transport.Config{
		Host:           c.cfg.Host,
		Port:           c.cfg.Port,
		Auth:           transport.AuthMode(c.cfg.Auth),
		Transport:      transport.TransportMode(c.cfg.Transport),
		HTTPPath:       c.cfg.HTTPPath,
		SSL:            c.cfg.SSL,
		SSLCAFile:      c.cfg.SSLCAFile,
		SSLInsecure:    c.cfg.SSLInsecure,
		Username:       c.cfg.Username,
		Password:       c.cfg.Password,
		ConnectTimeout: c.cfg.ConnectTimeout,
		SocketTimeout:  c.cfg.SocketTimeout,
	})
	if err != nil {
		return err
	}
	c.tr = tr
	c.tc = tcliservice.NewTCLIServiceClientFactory(
		tr,
		thrift.NewTBinaryProtocolFactoryConf(&thrift.TConfiguration{}),
	)
	return nil
}

func (c *Client) disconnect() error {
	if c.tr == nil {
		return nil
	}
	err := c.tr.Close()
	c.tr = nil
	c.tc = nil
	return err
}

func (c *Client) openSession(ctx context.Context, proto tcliservice.TProtocolVersion) error {
	req := tcliservice.NewTOpenSessionReq()
	req.ClientProtocol = proto
	username := c.cfg.Username
	password := c.cfg.Password
	req.Username = &username
	req.Password = &password
	if len(c.cfg.SessionConfig) > 0 || c.cfg.ProxyUser != "" {
		conf := make(map[string]string, len(c.cfg.SessionConfig)+1)
		for k, v := range c.cfg.SessionConfig {
			conf[k] = v
		}
		if c.cfg.ProxyUser != "" {
			conf["hive.server2.proxy.user"] = c.cfg.ProxyUser
		}
		req.Configuration = conf
	}

	resp, err := c.tc.OpenSession(ctx, req)
	if err != nil {
		return fmt.Errorf("OpenSession: %w", err)
	}
	if err := statusError("OpenSession", resp.Status); err != nil {
		return err
	}
	if resp.SessionHandle == nil {
		return fmt.Errorf("OpenSession: server returned no session handle")
	}
	c.session = resp.SessionHandle
	c.proto = resp.GetServerProtocolVersion()
	return nil
}

// Close closes the HiveServer2 session and the TCP connection.
func (c *Client) Close() error {
	c.closeOnce.Do(func() {
		var errs []string
		if c.session != nil && c.tc != nil {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			req := tcliservice.NewTCloseSessionReq()
			req.SessionHandle = c.session
			if _, err := c.tc.CloseSession(ctx, req); err != nil {
				errs = append(errs, "CloseSession: "+err.Error())
			}
			cancel()
			c.session = nil
		}
		if err := c.disconnect(); err != nil {
			errs = append(errs, "close connection: "+err.Error())
		}
		if len(errs) > 0 {
			c.closeErr = fmt.Errorf("%s", strings.Join(errs, "; "))
		}
	})
	return c.closeErr
}

// Protocol returns the protocol version the server selected, e.g. V10.
func (c *Client) Protocol() string {
	name := c.proto.String()
	return strings.TrimPrefix(name, "HIVE_CLI_SERVICE_PROTOCOL_")
}

// IsClosed reports whether the client session has been closed.
func (c *Client) IsClosed() bool {
	return c.session == nil || c.tc == nil
}

// Ping verifies that the HiveServer2 session is alive using a lightweight
// GetInfo RPC that does not invoke a query execution engine.
func (c *Client) Ping(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if c.session == nil || c.tc == nil {
		return ErrClosed
	}
	_, err := c.getInfo(ctx, tcliservice.TGetInfoType_CLI_DBMS_NAME)
	return err
}

// Exec executes a statement that does not return rows (such as DDL or DML),
// closes the server operation handle automatically, and returns the number of
// modified rows when reported by the server (or 0 if unknown).
func (c *Client) Exec(ctx context.Context, sql string) (int64, error) {
	res, err := c.Execute(ctx, sql)
	if err != nil {
		return 0, err
	}
	rows, _ := res.RowsAffected()
	if closeErr := res.Close(); closeErr != nil {
		return rows, closeErr
	}
	return rows, nil
}

// ServerInfo returns the DBMS name and version reported by the server.
func (c *Client) ServerInfo(ctx context.Context) (name, version string, err error) {
	if c.session == nil || c.tc == nil {
		return "", "", ErrClosed
	}
	name, err = c.getInfo(ctx, tcliservice.TGetInfoType_CLI_DBMS_NAME)
	if err != nil {
		return "", "", err
	}
	version, err = c.getInfo(ctx, tcliservice.TGetInfoType_CLI_DBMS_VER)
	if err != nil {
		return "", "", err
	}
	return name, version, nil
}

func (c *Client) getInfo(ctx context.Context, infoType tcliservice.TGetInfoType) (string, error) {
	req := tcliservice.NewTGetInfoReq()
	req.SessionHandle = c.session
	req.InfoType = infoType
	resp, err := c.tc.GetInfo(ctx, req)
	if err != nil {
		return "", fmt.Errorf("GetInfo: %w", err)
	}
	if err := statusError("GetInfo", resp.Status); err != nil {
		return "", err
	}
	if resp.InfoValue == nil {
		return "", nil
	}
	return resp.InfoValue.GetStringValue(), nil
}

// Config returns a copy of the normalized client configuration.
func (c *Client) Config() Config {
	return c.cfg
}

// SetFetchSize changes the number of rows requested per FetchResults call for
// subsequent statements.
func (c *Client) SetFetchSize(n int) {
	if n > 0 {
		c.cfg.FetchSize = n
	}
}

// SetLogf enables or disables verbose diagnostic messages. Passing nil
// disables them.
func (c *Client) SetLogf(fn func(format string, args ...any)) {
	c.cfg.Logf = fn
}

// SetOperationLogFunc enables or disables server operation log callbacks.
// Passing nil disables operation log fetching.
func (c *Client) SetOperationLogFunc(fn func(lines []string)) {
	c.cfg.OperationLogFunc = fn
}

// SetProgressFunc enables or disables server progress callbacks.
// Passing nil disables progress callbacks.
func (c *Client) SetProgressFunc(fn func(ProgressUpdate)) {
	c.cfg.ProgressFunc = fn
}

func (c *Client) logf(format string, args ...any) {
	if c.cfg.Logf != nil {
		c.cfg.Logf(format, args...)
	}
}

func (c *Client) logQueryID(ctx context.Context, op *tcliservice.TOperationHandle) {
	if c.cfg.Logf == nil {
		return
	}
	req := tcliservice.NewTGetQueryIdReq()
	req.OperationHandle = op
	resp, err := c.tc.GetQueryId(ctx, req)
	if err != nil {
		return
	}
	if resp.GetQueryId() != "" {
		c.logf("Query ID: %s", resp.GetQueryId())
	}
}

func requestedProtocol(protocol string) (tcliservice.TProtocolVersion, bool) {
	switch protocol {
	case ProtocolV6:
		return tcliservice.TProtocolVersion_HIVE_CLI_SERVICE_PROTOCOL_V6, false
	case ProtocolV10:
		return tcliservice.TProtocolVersion_HIVE_CLI_SERVICE_PROTOCOL_V10, false
	default:
		return tcliservice.TProtocolVersion_HIVE_CLI_SERVICE_PROTOCOL_V10, true
	}
}

func isProtocolError(err error) bool {
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "protocol") || strings.Contains(msg, "version")
}

func quoteIdent(name string) string {
	return "`" + strings.ReplaceAll(name, "`", "``") + "`"
}

func statusError(stage string, status *tcliservice.TStatus) error {
	if status == nil {
		return fmt.Errorf("%s: server returned no status", stage)
	}
	switch status.GetStatusCode() {
	case tcliservice.TStatusCode_SUCCESS_STATUS, tcliservice.TStatusCode_SUCCESS_WITH_INFO_STATUS:
		return nil
	default:
		return &ServerError{
			Stage:    stage,
			SQLState: status.GetSqlState(),
			Code:     status.GetErrorCode(),
			Message:  status.GetErrorMessage(),
		}
	}
}

func statusInfo(status *tcliservice.TStatus) []string {
	if status == nil {
		return nil
	}
	return status.GetInfoMessages()
}
