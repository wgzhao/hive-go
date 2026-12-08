package transport

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"os"
	"strings"

	"github.com/apache/thrift/lib/go/thrift"
)

func buildTLSConfig(cfg Config) (*tls.Config, error) {
	tlsCfg := &tls.Config{
		ServerName:         cfg.Host,
		MinVersion:         tls.VersionTLS12,
		InsecureSkipVerify: cfg.SSLInsecure,
	}
	if cfg.SSLCAFile != "" {
		pemData, err := os.ReadFile(cfg.SSLCAFile)
		if err != nil {
			return nil, fmt.Errorf("transport: read SSL CA file %s: %w", cfg.SSLCAFile, err)
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(pemData) {
			return nil, fmt.Errorf("transport: no valid PEM certificates found in %s", cfg.SSLCAFile)
		}
		tlsCfg.RootCAs = pool
	}
	return tlsCfg, nil
}

// httpTransport implements thrift.TTransport over HTTP/HTTPS for HiveServer2's
// transportMode=http. Using a dedicated transport rather than thrift.THttpClient
// gives each request a fresh header map (avoiding cookie header accumulation
// when http.Client.Jar is enabled) and richer HTTP error reporting.
type httpTransport struct {
	endpoint  string
	client    *http.Client
	transport *http.Transport
	username  string
	password  string
	useAuth   bool

	reqBuf *bytes.Buffer
	resp   *http.Response
	closed bool
}

func dialHTTP(cfg Config) (thrift.TTransport, error) {
	scheme := "http"
	var tlsCfg *tls.Config
	if cfg.SSL {
		scheme = "https"
		var err error
		tlsCfg, err = buildTLSConfig(cfg)
		if err != nil {
			return nil, err
		}
	}

	httpPath := strings.TrimSpace(cfg.HTTPPath)
	if httpPath == "" {
		httpPath = "cliservice"
	}
	if !strings.HasPrefix(httpPath, "/") {
		httpPath = "/" + httpPath
	}

	endpoint := fmt.Sprintf("%s://%s%s", scheme, cfg.Address(), httpPath)

	dialer := &net.Dialer{Timeout: cfg.ConnectTimeout}
	ht := &http.Transport{
		Proxy:           http.ProxyFromEnvironment,
		DialContext:     dialer.DialContext,
		TLSClientConfig: tlsCfg,
	}
	jar, err := cookiejar.New(nil)
	if err != nil {
		return nil, fmt.Errorf("transport: init cookie jar: %w", err)
	}
	client := &http.Client{
		Transport: ht,
		Jar:       jar,
		Timeout:   cfg.SocketTimeout,
	}

	return &httpTransport{
		endpoint:  endpoint,
		client:    client,
		transport: ht,
		username:  cfg.Username,
		password:  cfg.Password,
		useAuth:   cfg.Auth != AuthNosASL && cfg.Username != "",
		reqBuf:    bytes.NewBuffer(make([]byte, 0, 1024)),
	}, nil
}

func (t *httpTransport) Open() error {
	return nil
}

func (t *httpTransport) IsOpen() bool {
	return !t.closed
}

func (t *httpTransport) closeResponse() error {
	if t.resp == nil || t.resp.Body == nil {
		t.resp = nil
		return nil
	}
	_, _ = io.Copy(io.Discard, t.resp.Body)
	err := t.resp.Body.Close()
	t.resp = nil
	return err
}

func (t *httpTransport) Close() error {
	if t.closed {
		return nil
	}
	t.closed = true
	if t.reqBuf != nil {
		t.reqBuf.Reset()
		t.reqBuf = nil
	}
	err := t.closeResponse()
	if t.transport != nil {
		t.transport.CloseIdleConnections()
	}
	return err
}

func (t *httpTransport) Read(buf []byte) (int, error) {
	if t.resp == nil || t.resp.Body == nil {
		return 0, thrift.NewTTransportException(thrift.NOT_OPEN, "HTTP response body is not available")
	}
	n, err := t.resp.Body.Read(buf)
	if n > 0 && (err == nil || errors.Is(err, io.EOF)) {
		return n, nil
	}
	return n, thrift.NewTTransportExceptionFromError(err)
}

func (t *httpTransport) ReadByte() (byte, error) {
	var b [1]byte
	n, err := t.Read(b[:])
	if n == 1 {
		return b[0], nil
	}
	if err == nil {
		return 0, io.EOF
	}
	return 0, err
}

func (t *httpTransport) Write(buf []byte) (int, error) {
	if t.closed || t.reqBuf == nil {
		return 0, thrift.NewTTransportException(thrift.NOT_OPEN, "HTTP transport is closed")
	}
	return t.reqBuf.Write(buf)
}

func (t *httpTransport) WriteByte(c byte) error {
	if t.closed || t.reqBuf == nil {
		return thrift.NewTTransportException(thrift.NOT_OPEN, "HTTP transport is closed")
	}
	return t.reqBuf.WriteByte(c)
}

func (t *httpTransport) WriteString(s string) (int, error) {
	if t.closed || t.reqBuf == nil {
		return 0, thrift.NewTTransportException(thrift.NOT_OPEN, "HTTP transport is closed")
	}
	return t.reqBuf.WriteString(s)
}

func (t *httpTransport) Flush(ctx context.Context) error {
	if t.closed || t.reqBuf == nil {
		return thrift.NewTTransportException(thrift.NOT_OPEN, "HTTP transport is closed")
	}
	_ = t.closeResponse()

	payload := t.reqBuf.Bytes()
	t.reqBuf = new(bytes.Buffer)

	if ctx == nil {
		ctx = context.Background()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, t.endpoint, bytes.NewReader(payload))
	if err != nil {
		return thrift.NewTTransportExceptionFromError(err)
	}
	req.Header.Set("Content-Type", "application/x-thrift")
	req.Header.Set("Accept", "application/x-thrift")
	if t.useAuth {
		req.SetBasicAuth(t.username, t.password)
	}

	resp, err := t.client.Do(req)
	if err != nil {
		return thrift.NewTTransportExceptionFromError(err)
	}
	if resp.StatusCode != http.StatusOK {
		snippet, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		_ = resp.Body.Close()
		msg := fmt.Sprintf("HTTP %s", resp.Status)
		if detail := strings.TrimSpace(string(snippet)); detail != "" {
			msg += ": " + detail
		}
		return thrift.NewTTransportException(thrift.UNKNOWN_TRANSPORT_EXCEPTION, msg)
	}
	t.resp = resp
	return nil
}

func (t *httpTransport) RemainingBytes() uint64 {
	if t.resp != nil && t.resp.ContentLength >= 0 {
		return uint64(t.resp.ContentLength)
	}
	return ^uint64(0)
}
