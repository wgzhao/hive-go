//go:build e2e

package driver

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	hive "github.com/wgzhao/hive-go"
)

func requireE2EDSN(t *testing.T) (string, hive.Config) {
	t.Helper()
	if os.Getenv("HIVE_ALLOW_DDL") != "1" {
		t.Skip("set HIVE_ALLOW_DDL=1 to run real-server E2E tests")
	}

	host := envOr("HIVE_HOST", "127.0.0.1")
	port := envOr("HIVE_PORT", "10000")
	user := envOr("HIVE_USER", "hive")
	pass := os.Getenv("HIVE_PASSWORD")
	auth := envOr("HIVE_AUTH", "none")
	transport := envOr("HIVE_TRANSPORT", "binary")
	httpPath := os.Getenv("HIVE_HTTP_PATH")
	ssl := os.Getenv("HIVE_SSL")

	var dsn strings.Builder
	dsn.WriteString("hive2://")
	if user != "" {
		dsn.WriteString(user)
		if pass != "" {
			dsn.WriteByte(':')
			dsn.WriteString(pass)
		}
		dsn.WriteByte('@')
	}
	fmt.Fprintf(&dsn, "%s:%s/default;auth=%s;transportMode=%s", host, port, auth, transport)
	if httpPath != "" {
		fmt.Fprintf(&dsn, ";httpPath=%s", httpPath)
	}
	if ssl != "" {
		fmt.Fprintf(&dsn, ";ssl=%s", ssl)
	}

	cfg, err := hive.ParseDSN(dsn.String())
	if err != nil {
		t.Fatalf("ParseDSN: %v", err)
	}
	return dsn.String(), cfg
}

func envOr(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func uniqueDBName(prefix string) string {
	return fmt.Sprintf("%s_%d_%d", prefix, time.Now().UTC().UnixNano(), os.Getpid())
}

func TestDatabaseSQLDriverE2E(t *testing.T) {
	dsn, cfg := requireE2EDSN(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()

	// 1. Open via sql.Open("hive", dsn).
	db, err := sql.Open("hive", dsn)
	if err != nil {
		t.Fatalf("sql.Open: %v", err)
	}
	defer db.Close()
	db.SetMaxOpenConns(4)
	db.SetMaxIdleConns(2)

	if err := db.PingContext(ctx); err != nil {
		t.Fatalf("PingContext: %v", err)
	}

	// 2. Verify sql.OpenDB(NewConnector(cfg)) also works.
	connectorDB := sql.OpenDB(NewConnector(cfg))
	defer connectorDB.Close()
	if err := connectorDB.PingContext(ctx); err != nil {
		t.Fatalf("OpenDB PingContext: %v", err)
	}

	// 3. Verify transactions return ErrTxNotSupported.
	if _, err := db.BeginTx(ctx, nil); !errors.Is(err, ErrTxNotSupported) {
		t.Errorf("BeginTx error = %v, want ErrTxNotSupported", err)
	}

	// 4. Create isolated temporary database & table.
	dbName := uniqueDBName("hive_go_sql_e2e")
	t.Cleanup(func() {
		cleanCtx, cleanCancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cleanCancel()
		_, _ = db.ExecContext(cleanCtx, fmt.Sprintf("DROP DATABASE IF EXISTS `%s` CASCADE", dbName))
	})

	if _, err := db.ExecContext(ctx, fmt.Sprintf("CREATE DATABASE `%s` LOCATION '/tmp/%s'", dbName, dbName)); err != nil {
		t.Fatalf("CREATE DATABASE: %v", err)
	}

	table := fmt.Sprintf("`%s`.items", dbName)
	if _, err := db.ExecContext(ctx, fmt.Sprintf(`
		CREATE TABLE %s (
			id BIGINT,
			flag BOOLEAN,
			score DOUBLE,
			amount DECIMAL(10,2),
			label STRING,
			payload BINARY,
			dt DATE,
			ts TIMESTAMP,
			opt STRING
		)
	`, table)); err != nil {
		t.Fatalf("CREATE TABLE: %v", err)
	}

	// 5. Parameterized INSERT (including quotes, backslashes, unicode, binary, NULL).
	insertSQL := fmt.Sprintf(
		"INSERT INTO %s SELECT ?, ?, ?, CAST(? AS DECIMAL(10,2)), ?, ?, CAST(? AS DATE), ?, CAST(? AS STRING)",
		table,
	)
	tsVal := time.Date(2026, 12, 11, 8, 30, 45, 0, time.UTC)
	if _, err := db.ExecContext(
		ctx,
		insertSQL,
		int64(1),
		true,
		98.5,
		"123.45",
		"O'Brien \\ 测试",
		[]byte{0xca, 0xfe, 0xba, 0xbe},
		"2026-12-11",
		tsVal,
		nil,
	); err != nil {
		t.Fatalf("parameterized INSERT: %v", err)
	}

	// 6. Query with parameter, verify Scan + ColumnTypes.
	querySQL := fmt.Sprintf(
		"SELECT id, flag, score, amount, label, payload, dt, ts, opt FROM %s WHERE id = ? AND label = ?",
		table,
	)
	rows, err := db.QueryContext(ctx, querySQL, int64(1), "O'Brien \\ 测试")
	if err != nil {
		t.Fatalf("QueryContext: %v", err)
	}
	defer rows.Close()

	colTypes, err := rows.ColumnTypes()
	if err != nil {
		t.Fatalf("ColumnTypes: %v", err)
	}
	if len(colTypes) != 9 {
		t.Fatalf("expected 9 column types, got %d", len(colTypes))
	}
	if p, s, ok := colTypes[3].DecimalSize(); !ok || p != 10 || s != 2 {
		t.Errorf("DecimalSize() = (%d, %d, %v), want (10, 2, true)", p, s, ok)
	}

	if !rows.Next() {
		t.Fatalf("expected 1 row, got 0 (err=%v)", rows.Err())
	}
	var (
		id      int64
		flag    bool
		score   float64
		amount  string
		label   string
		payload []byte
		dt      time.Time
		ts      time.Time
		opt     sql.NullString
	)
	if err := rows.Scan(&id, &flag, &score, &amount, &label, &payload, &dt, &ts, &opt); err != nil {
		t.Fatalf("Scan: %v", err)
	}
	if id != 1 || !flag || score != 98.5 || amount != "123.45" || label != "O'Brien \\ 测试" {
		t.Errorf("unexpected row values: id=%d flag=%v score=%v amount=%q label=%q", id, flag, score, amount, label)
	}
	if !bytes.Equal(payload, []byte{0xca, 0xfe, 0xba, 0xbe}) {
		t.Errorf("payload = %x, want cafebabe", payload)
	}
	if dt.Format("2006-01-02") != "2026-12-11" {
		t.Errorf("dt = %v, want 2026-12-11", dt)
	}
	if ts.Format("2006-01-02 15:04:05") != "2026-12-11 08:30:45" {
		t.Errorf("ts = %v, want 2026-12-11 08:30:45", ts)
	}
	if opt.Valid {
		t.Errorf("opt expected NULL, got %q", opt.String)
	}
	if err := rows.Close(); err != nil {
		t.Fatalf("rows.Close: %v", err)
	}

	// 7. Concurrent pool queries (exercised under -race).
	var wg sync.WaitGroup
	errCh := make(chan error, 4)
	for i := 0; i < 4; i++ {
		wg.Add(1)
		n := int64(i + 10)
		go func() {
			defer wg.Done()
			var got int64
			if err := db.QueryRowContext(ctx, "SELECT ?", n).Scan(&got); err != nil {
				errCh <- fmt.Errorf("goroutine %d: %w", n, err)
				return
			}
			if got != n {
				errCh <- fmt.Errorf("goroutine %d: got %d, want %d", n, got, n)
			}
		}()
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Error(err)
	}

	// 8. Early rows.Close() must leave the pooled connection reusable.
	earlyRows, err := db.QueryContext(ctx, "SELECT 1 UNION ALL SELECT 2 UNION ALL SELECT 3")
	if err != nil {
		t.Fatalf("QueryContext early close: %v", err)
	}
	if !earlyRows.Next() {
		t.Fatalf("expected at least 1 row")
	}
	if err := earlyRows.Close(); err != nil {
		t.Fatalf("earlyRows.Close: %v", err)
	}
	var after int64
	if err := db.QueryRowContext(ctx, "SELECT 77").Scan(&after); err != nil || after != 77 {
		t.Errorf("query after early close = (%d, %v), want (77, nil)", after, err)
	}

	// 9. SQL error surfaces as *hive.ServerError.
	if _, err := db.ExecContext(ctx, "SELECT * FROM no_such_table_driver_e2e_999"); err == nil {
		t.Errorf("expected error for missing table")
	} else {
		var srvErr *hive.ServerError
		if !errors.As(err, &srvErr) {
			t.Errorf("expected *hive.ServerError, got %T: %v", err, err)
		}
	}
}
