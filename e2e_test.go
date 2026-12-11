//go:build e2e

package hive_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	hive "github.com/wgzhao/hive-go"
)

func requireE2EConfig(t *testing.T) (hive.Config, string) {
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
		t.Fatalf("ParseDSN(%q): %v", dsn.String(), err)
	}
	return cfg, dsn.String()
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

func TestNativeClientE2E(t *testing.T) {
	cfg, _ := requireE2EConfig(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()

	var logLines atomic.Int64
	cfg.OperationLogFunc = func(lines []string) {
		logLines.Add(int64(len(lines)))
	}

	client, err := hive.Connect(ctx, cfg)
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	defer func() {
		if err := client.Close(); err != nil {
			t.Errorf("Close: %v", err)
		}
	}()

	if err := client.Ping(ctx); err != nil {
		t.Fatalf("Ping: %v", err)
	}

	name, ver, err := client.ServerInfo(ctx)
	if err != nil {
		t.Fatalf("ServerInfo: %v", err)
	}
	if name == "" {
		t.Errorf("ServerInfo returned empty DBMS name")
	}
	t.Logf("Connected to %s %s (protocol %s)", name, ver, client.Protocol())

	dbName := uniqueDBName("hive_go_lib_e2e")
	t.Cleanup(func() {
		cleanCtx, cleanCancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cleanCancel()
		_, _ = client.Exec(cleanCtx, "USE default")
		_, _ = client.Exec(cleanCtx, fmt.Sprintf("DROP DATABASE IF EXISTS `%s` CASCADE", dbName))
	})

	if _, err := client.Exec(ctx, fmt.Sprintf("CREATE DATABASE `%s` LOCATION '/tmp/%s'", dbName, dbName)); err != nil {
		t.Fatalf("CREATE DATABASE: %v", err)
	}
	if _, err := client.Exec(ctx, fmt.Sprintf("USE `%s`", dbName)); err != nil {
		t.Fatalf("USE: %v", err)
	}
	if _, err := client.Exec(ctx, `
		CREATE TABLE types_demo (
			b BOOLEAN,
			i BIGINT,
			d DOUBLE,
			s STRING,
			bin BINARY,
			n INT
		)
	`); err != nil {
		t.Fatalf("CREATE TABLE: %v", err)
	}
	if _, err := client.Exec(ctx, `
		INSERT INTO types_demo SELECT true, 42, 3.5, 'hello-世界', unhex('deadbeef'), CAST(NULL AS INT)
	`); err != nil {
		t.Fatalf("INSERT: %v", err)
	}

	res, err := client.Execute(ctx, "SELECT b, i, d, s, bin, n FROM types_demo")
	if err != nil {
		t.Fatalf("Execute SELECT: %v", err)
	}
	defer res.Close()

	cols := res.Columns()
	if len(cols) != 6 {
		t.Fatalf("expected 6 columns, got %d", len(cols))
	}

	row, err := res.Next(ctx)
	if err != nil {
		t.Fatalf("Next row 0: %v", err)
	}

	bVal, err := row[0].Bool()
	if err != nil || !bVal {
		t.Errorf("col 0 Bool() = (%v, %v), want (true, nil)", bVal, err)
	}
	iVal, err := row[1].Int64()
	if err != nil || iVal != 42 {
		t.Errorf("col 1 Int64() = (%v, %v), want (42, nil)", iVal, err)
	}
	dVal, err := row[2].Float64()
	if err != nil || dVal != 3.5 {
		t.Errorf("col 2 Float64() = (%v, %v), want (3.5, nil)", dVal, err)
	}
	if row[3].String() != "hello-世界" {
		t.Errorf("col 3 String() = %q, want %q", row[3].String(), "hello-世界")
	}
	binVal, err := row[4].Bytes()
	if err != nil || !bytes.Equal(binVal, []byte{0xde, 0xad, 0xbe, 0xef}) {
		t.Errorf("col 4 Bytes() = (%x, %v), want (deadbeef, nil)", binVal, err)
	}
	if !row[5].Null || row[5].Any() != nil {
		t.Errorf("col 5 expected NULL, got Null=%v Any=%v", row[5].Null, row[5].Any())
	}

	if _, err := res.Next(ctx); !errors.Is(err, io.EOF) {
		t.Errorf("expected io.EOF after single row, got %v", err)
	}

	// Verify ServerError typing on invalid SQL.
	if _, err := client.Exec(ctx, "SELECT * FROM non_existent_table_xyz_999"); err == nil {
		t.Errorf("expected error for invalid table, got nil")
	} else {
		var srvErr *hive.ServerError
		if !errors.As(err, &srvErr) {
			t.Errorf("expected *hive.ServerError, got %T: %v", err, err)
		}
	}

	// Session must remain usable after an error.
	if err := client.Ping(ctx); err != nil {
		t.Errorf("Ping after error: %v", err)
	}
}
