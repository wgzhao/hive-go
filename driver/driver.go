// Package driver registers a database/sql driver for Apache HiveServer2.
//
// Import this package for its side effect to register the "hive" driver with
// database/sql, or use NewConnector with sql.OpenDB for programmatic
// configuration.
package driver

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
	"net"
	"reflect"
	"strconv"
	"strings"
	"syscall"
	"time"

	hive "github.com/wgzhao/hive-go"
)

// ErrTxNotSupported is returned when Begin or BeginTx is called on a Hive
// connection, because HiveServer2 sessions do not support standard
// database/sql multi-statement transactions.
var ErrTxNotSupported = errors.New("hive/driver: transactions are not supported")

func init() {
	sql.Register("hive", Driver{})
}

// Driver implements database/sql/driver.Driver and driver.DriverContext for
// Apache HiveServer2.
type Driver struct{}

var (
	_ driver.Driver        = Driver{}
	_ driver.DriverContext = Driver{}
)

// Open parses dsn and opens a new HiveServer2 session.
func (d Driver) Open(dsn string) (driver.Conn, error) {
	c, err := d.OpenConnector(dsn)
	if err != nil {
		return nil, err
	}
	return c.Connect(context.Background())
}

// OpenConnector parses dsn and returns a driver.Connector.
func (d Driver) OpenConnector(dsn string) (driver.Connector, error) {
	cfg, err := hive.ParseDSN(dsn)
	if err != nil {
		return nil, err
	}
	return NewConnector(cfg), nil
}

// Connector implements database/sql/driver.Connector using a hive.Config.
type Connector struct {
	cfg hive.Config
}

var _ driver.Connector = (*Connector)(nil)

// NewConnector creates a driver.Connector for use with sql.OpenDB.
func NewConnector(cfg hive.Config) *Connector {
	return &Connector{cfg: cfg}
}

// Connect opens a new HiveServer2 session using the connector's Config.
func (c *Connector) Connect(ctx context.Context) (driver.Conn, error) {
	client, err := hive.Connect(ctx, c.cfg)
	if err != nil {
		return nil, err
	}
	return &conn{client: client}, nil
}

// Driver returns the underlying Hive Driver.
func (c *Connector) Driver() driver.Driver {
	return Driver{}
}

type conn struct {
	client *hive.Client
	bad    bool
}

var (
	_ driver.Conn               = (*conn)(nil)
	_ driver.ConnPrepareContext = (*conn)(nil)
	_ driver.ConnBeginTx        = (*conn)(nil)
	_ driver.Pinger             = (*conn)(nil)
	_ driver.ExecerContext      = (*conn)(nil)
	_ driver.QueryerContext     = (*conn)(nil)
	_ driver.Validator          = (*conn)(nil)
	_ driver.SessionResetter    = (*conn)(nil)
)

func (c *conn) Prepare(query string) (driver.Stmt, error) {
	return c.PrepareContext(context.Background(), query)
}

func (c *conn) PrepareContext(_ context.Context, query string) (driver.Stmt, error) {
	if c.bad || c.client == nil || c.client.IsClosed() {
		return nil, driver.ErrBadConn
	}
	return &stmt{conn: c, query: query}, nil
}

func (c *conn) Close() error {
	if c.client == nil {
		return nil
	}
	err := c.client.Close()
	c.client = nil
	return err
}

func (c *conn) Begin() (driver.Tx, error) {
	return nil, ErrTxNotSupported
}

func (c *conn) BeginTx(_ context.Context, _ driver.TxOptions) (driver.Tx, error) {
	return nil, ErrTxNotSupported
}

func (c *conn) Ping(ctx context.Context) error {
	if c.bad || c.client == nil || c.client.IsClosed() {
		return driver.ErrBadConn
	}
	if err := c.client.Ping(ctx); err != nil {
		return c.classifyErr(err)
	}
	return nil
}

func (c *conn) IsValid() bool {
	return !c.bad && c.client != nil && !c.client.IsClosed()
}

func (c *conn) ResetSession(_ context.Context) error {
	if !c.IsValid() {
		return driver.ErrBadConn
	}
	return nil
}

func (c *conn) ExecContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	if !c.IsValid() {
		return nil, driver.ErrBadConn
	}
	interpolated, err := interpolateParams(query, args)
	if err != nil {
		return nil, err
	}
	res, err := c.client.Execute(ctx, interpolated)
	if err != nil {
		return nil, c.classifyErr(err)
	}
	affected, hasAffected := res.RowsAffected()
	if closeErr := res.Close(); closeErr != nil {
		return nil, c.classifyErr(closeErr)
	}
	return execResult{rowsAffected: affected, hasRowsAffected: hasAffected}, nil
}

func (c *conn) QueryContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	if !c.IsValid() {
		return nil, driver.ErrBadConn
	}
	interpolated, err := interpolateParams(query, args)
	if err != nil {
		return nil, err
	}
	res, err := c.client.Execute(ctx, interpolated)
	if err != nil {
		return nil, c.classifyErr(err)
	}
	return &rows{
		conn: c,
		res:  res,
		cols: res.Columns(),
	}, nil
}

func (c *conn) classifyErr(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) || errors.Is(err, hive.ErrCanceled) {
		return err
	}
	var serverErr *hive.ServerError
	if errors.As(err, &serverErr) {
		return err
	}
	if isTransportError(err) {
		c.bad = true
		return driver.ErrBadConn
	}
	return err
}

func isTransportError(err error) bool {
	if errors.Is(err, hive.ErrClosed) || errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return true
	}
	if errors.Is(err, syscall.EPIPE) || errors.Is(err, syscall.ECONNRESET) || errors.Is(err, syscall.ECONNABORTED) {
		return true
	}
	var netErr net.Error
	if errors.As(err, &netErr) {
		return true
	}
	return false
}

type execResult struct {
	rowsAffected    int64
	hasRowsAffected bool
}

func (r execResult) LastInsertId() (int64, error) {
	return 0, errors.New("hive/driver: LastInsertId is not supported")
}

func (r execResult) RowsAffected() (int64, error) {
	if !r.hasRowsAffected {
		return 0, nil
	}
	return r.rowsAffected, nil
}

type stmt struct {
	conn   *conn
	query  string
	closed bool
}

var (
	_ driver.Stmt             = (*stmt)(nil)
	_ driver.StmtExecContext  = (*stmt)(nil)
	_ driver.StmtQueryContext = (*stmt)(nil)
)

func (s *stmt) Close() error {
	s.closed = true
	return nil
}

func (s *stmt) NumInput() int {
	return -1
}

func (s *stmt) Exec(args []driver.Value) (driver.Result, error) {
	return s.ExecContext(context.Background(), valuesToNamed(args))
}

func (s *stmt) Query(args []driver.Value) (driver.Rows, error) {
	return s.QueryContext(context.Background(), valuesToNamed(args))
}

func (s *stmt) ExecContext(ctx context.Context, args []driver.NamedValue) (driver.Result, error) {
	if s.closed {
		return nil, errors.New("hive/driver: statement is closed")
	}
	return s.conn.ExecContext(ctx, s.query, args)
}

func (s *stmt) QueryContext(ctx context.Context, args []driver.NamedValue) (driver.Rows, error) {
	if s.closed {
		return nil, errors.New("hive/driver: statement is closed")
	}
	return s.conn.QueryContext(ctx, s.query, args)
}

func valuesToNamed(args []driver.Value) []driver.NamedValue {
	named := make([]driver.NamedValue, len(args))
	for i, v := range args {
		named[i] = driver.NamedValue{Ordinal: i + 1, Value: v}
	}
	return named
}

type rows struct {
	conn *conn
	res  *hive.Result
	cols []hive.Column
}

var (
	_ driver.Rows                           = (*rows)(nil)
	_ driver.RowsColumnTypeDatabaseTypeName = (*rows)(nil)
	_ driver.RowsColumnTypeScanType         = (*rows)(nil)
	_ driver.RowsColumnTypeNullable         = (*rows)(nil)
	_ driver.RowsColumnTypePrecisionScale   = (*rows)(nil)
)

func (r *rows) Columns() []string {
	names := make([]string, len(r.cols))
	for i, c := range r.cols {
		names[i] = c.Name
	}
	return names
}

func (r *rows) Close() error {
	if r.res == nil {
		return nil
	}
	err := r.res.Close()
	r.res = nil
	if err != nil {
		return r.conn.classifyErr(err)
	}
	return nil
}

func (r *rows) Next(dest []driver.Value) error {
	if r.res == nil {
		return io.EOF
	}
	row, err := r.res.Next(context.Background())
	if err != nil {
		if errors.Is(err, io.EOF) {
			return io.EOF
		}
		return r.conn.classifyErr(err)
	}
	for i := range dest {
		if i >= len(row) {
			dest[i] = nil
			continue
		}
		var col hive.Column
		if i < len(r.cols) {
			col = r.cols[i]
		}
		dest[i] = toDriverValue(row[i], col)
	}
	return nil
}

func (r *rows) ColumnTypeDatabaseTypeName(index int) string {
	if index < 0 || index >= len(r.cols) {
		return ""
	}
	return r.cols[index].Type
}

func (r *rows) ColumnTypeScanType(index int) reflect.Type {
	if index < 0 || index >= len(r.cols) {
		return reflect.TypeOf((*any)(nil)).Elem()
	}
	switch r.cols[index].TypeID {
	case "BOOLEAN_TYPE":
		return reflect.TypeOf(false)
	case "TINYINT_TYPE", "SMALLINT_TYPE", "INT_TYPE", "BIGINT_TYPE":
		return reflect.TypeOf(int64(0))
	case "FLOAT_TYPE", "DOUBLE_TYPE":
		return reflect.TypeOf(float64(0))
	case "BINARY_TYPE":
		return reflect.TypeOf([]byte(nil))
	case "DATE_TYPE", "TIMESTAMP_TYPE", "TIMESTAMPLOCALTZ_TYPE":
		return reflect.TypeOf(time.Time{})
	default:
		return reflect.TypeOf("")
	}
}

func (r *rows) ColumnTypeNullable(_ int) (nullable, ok bool) {
	return true, true
}

func (r *rows) ColumnTypePrecisionScale(index int) (precision, scale int64, ok bool) {
	if index < 0 || index >= len(r.cols) {
		return 0, 0, false
	}
	t := r.cols[index].Type
	if !strings.HasPrefix(t, "DECIMAL(") || !strings.HasSuffix(t, ")") {
		return 0, 0, false
	}
	inner := t[len("DECIMAL(") : len(t)-1]
	pStr, sStr, found := strings.Cut(inner, ",")
	if !found {
		return 0, 0, false
	}
	p, err1 := strconv.ParseInt(strings.TrimSpace(pStr), 10, 64)
	s, err2 := strconv.ParseInt(strings.TrimSpace(sStr), 10, 64)
	if err1 != nil || err2 != nil {
		return 0, 0, false
	}
	return p, s, true
}

func toDriverValue(v hive.Value, col hive.Column) driver.Value {
	if v.Null {
		return nil
	}
	switch col.TypeID {
	case "DATE_TYPE":
		if t, ok := parseHiveDate(v.Text); ok {
			return t
		}
		return v.Text
	case "TIMESTAMP_TYPE", "TIMESTAMPLOCALTZ_TYPE":
		if t, ok := parseHiveTimestamp(v.Text); ok {
			return t
		}
		return v.Text
	}
	switch raw := v.Any().(type) {
	case bool, int64, float64, []byte, string, time.Time:
		return raw
	default:
		return v.Text
	}
}

func parseHiveDate(s string) (time.Time, bool) {
	t, err := time.Parse("2006-01-02", strings.TrimSpace(s))
	if err != nil {
		return time.Time{}, false
	}
	return t, true
}

var hiveTimestampLayouts = []string{
	"2006-01-02 15:04:05.999999999",
	"2006-01-02 15:04:05",
	"2006-01-02T15:04:05.999999999Z07:00",
	"2006-01-02 15:04:05.999999999 -07:00",
	"2006-01-02 15:04:05.999999999 MST",
	time.RFC3339Nano,
}

func parseHiveTimestamp(s string) (time.Time, bool) {
	s = strings.TrimSpace(s)
	for _, layout := range hiveTimestampLayouts {
		if t, err := time.Parse(layout, s); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

// FormatDSNHint is a compile-time sanity check that hive.ServerError is exported.
var _ error = (*hive.ServerError)(nil)
