[English](go-library.md) · **简体中文** · [← 返回 README](../README.zh-CN.md)

# Go 库与 `database/sql` 驱动

`hive-go` 可以直接作为纯 Go 库引入项目。根模块仅依赖 `github.com/apache/thrift` —— CLI 工具位于独立的 `cmd/hive-go` 子模块中，因此引入库时不会拉取 CLI 专属依赖（`readline`、`getopt`、`runewidth`、`term`）。

```bash
go get github.com/wgzhao/hive-go
```

完整 API 文档请参阅 [pkg.go.dev](https://pkg.go.dev/github.com/wgzhao/hive-go)。

## 标准 `database/sql` 驱动

导入 `github.com/wgzhao/hive-go/driver` 即可向 Go 标准库 `database/sql` 注册 `"hive"` 驱动，支持标准连接池、`Scan`、列类型元数据、`ErrBadConn` 识别以及基于词法分析的 `?` 参数绑定：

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

	// 也可以通过 hive.Config 以编程方式打开：sql.OpenDB(hivedriver.NewConnector(cfg))
	_ = hivedriver.NewConnector

	var x int64
	var s string
	if err := db.QueryRowContext(context.Background(), "SELECT ?, ?", 1, "hello").Scan(&x, &s); err != nil {
		log.Fatal(err)
	}
	fmt.Println(x, s)
}
```

## 原生客户端

如果你需要针对每次查询精细控制服务端操作日志（`OperationLogFunc`）、实时进度回调（`ProgressFunc`），或直接流式读取带类型访问器（`Bool`、`Int64`、`Float64`、`Bytes`、`Any`）的 `hive.Value` 单元格，可以直接使用 `github.com/wgzhao/hive-go`：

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

### 并发与列名说明

- 单个 `hive.Client` 封装了底层 Thrift 连接，不支持多 goroutine 并发调用。并发场景请使用 `database/sql` 连接池，或为每个 goroutine 独立创建 `hive.Client`。
- 与 CLI 默认去除前导 `table.` 列名前缀不同，`hive.Column.Name` 始终保留 HiveServer2 返回的原始列名。
