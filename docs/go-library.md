**English** · [简体中文](go-library.zh-CN.md) · [← Back to README](../README.md)

# Go Library & `database/sql` Driver

`hive-go` can be imported directly as a pure-Go library. The root module depends only on `github.com/apache/thrift` — the CLI lives in an independent `cmd/hive-go` submodule so CLI-only dependencies (`readline`, `getopt`, `runewidth`, `term`) are never pulled into library consumers.

```bash
go get github.com/wgzhao/hive-go
```

Full API documentation is available on [pkg.go.dev](https://pkg.go.dev/github.com/wgzhao/hive-go).

## Standard `database/sql` Driver

Import `github.com/wgzhao/hive-go/driver` to register the `"hive"` driver with Go's standard `database/sql` package. It provides connection pooling, `Scan`, column type metadata, `ErrBadConn` classification, and lexer-aware `?` parameter binding:

```go
package main

import (
	"context"
	"database/sql"
	"fmt"
	"log"

	hivedriver "github.com/wgzhao/hive-go/driver"
)

func main() {
	db, err := sql.Open("hive", "hive2://hive@127.0.0.1:10000/default")
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()

	// Or open with programmatic hive.Config via sql.OpenDB(hivedriver.NewConnector(cfg)).
	_ = hivedriver.NewConnector

	var x int64
	var s string
	if err := db.QueryRowContext(context.Background(), "SELECT ?, ?", 1, "hello").Scan(&x, &s); err != nil {
		log.Fatal(err)
	}
	fmt.Println(x, s)
}
```

## Native Client

Use `github.com/wgzhao/hive-go` directly when you need per-session control over server operation logs (`OperationLogFunc`), live progress callbacks (`ProgressFunc`), or streaming `hive.Value` cells with typed accessors (`Bool`, `Int64`, `Float64`, `Bytes`, `Any`):

```go
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"

	hive "github.com/wgzhao/hive-go"
)

func main() {
	ctx := context.Background()

	cfg, err := hive.ParseDSN("hive2://hive@127.0.0.1:10000/default")
	if err != nil {
		log.Fatal(err)
	}
	client, err := hive.Connect(ctx, cfg)
	if err != nil {
		log.Fatal(err)
	}
	defer client.Close()

	if err := client.Ping(ctx); err != nil {
		log.Fatal(err)
	}

	res, err := client.Execute(ctx, "SELECT 1 AS x, 'hello' AS s")
	if err != nil {
		log.Fatal(err)
	}
	defer res.Close()

	for {
		row, err := res.Next(ctx)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			log.Fatal(err)
		}
		fmt.Println(row[0].Text, row[1].Text)
	}
}
```

### Concurrency & Column Names

- A single `hive.Client` wraps a Thrift transport and is not safe for concurrent use across goroutines. Use `database/sql` for pooled concurrent access, or open one `hive.Client` per goroutine.
- Unlike the CLI (which strips leading `table.` column prefixes by default), `hive.Column.Name` always preserves the raw column names returned by HiveServer2.
