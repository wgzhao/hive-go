SHELL := /bin/bash
export GOTOOLCHAIN := local

VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
BIN := hive-go
LDFLAGS := -s -w -X main.version=$(VERSION)
GO ?= go

.PHONY: all build install vet e2e e2e-cli e2e-lib test generate assets clean release cross help

all: build

build:
	CGO_ENABLED=0 $(GO) build -trimpath -ldflags "$(LDFLAGS)" -o $(BIN) ./cmd/hive-go

install:
	CGO_ENABLED=0 $(GO) install -trimpath -ldflags "$(LDFLAGS)" ./cmd/hive-go

vet:
	$(GO) vet ./... ./cmd/hive-go/...

e2e-cli: build
	bash cmd/hive-go/e2e/run.sh

e2e-lib:
	$(GO) test -v -race -tags=e2e ./...

e2e: e2e-cli e2e-lib

# There are deliberately no unit tests; E2E is the verification mechanism.
test: vet

generate:
	@thrift --version | grep -q '0.19.0' || { echo "thrift 0.19.0 is required (found: $$(thrift --version 2>&1))" >&2; exit 1; }
	rm -f internal/tcliservice/TCLIService.go internal/tcliservice/TCLIService-consts.go internal/tcliservice/GoUnusedProtection__.go
	thrift --gen go -out internal/tcliservice internal/tcliservice/TCLIService.thrift
	mv internal/tcliservice/tcliservice/*.go internal/tcliservice/
	rm -rf internal/tcliservice/tcliservice
	gofmt -w internal/tcliservice/*.go

# Requires Pillow and the Noto fonts; see docs/README.md.
assets:
	python3 docs/generate-assets.py

clean:
	rm -f $(BIN) hive
	rm -rf dist

release: cross
	@echo "release binaries are under dist/"

cross:
	mkdir -p dist
	@set -e; for os in linux darwin windows; do \
		for arch in amd64 arm64; do \
			ext=""; [ "$$os" = "windows" ] && ext=".exe"; \
			out="dist/$(BIN)-$(VERSION)-$$os-$$arch$$ext"; \
			echo "building $$out"; \
			CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch $(GO) build -trimpath -ldflags "$(LDFLAGS)" -o "$$out" ./cmd/hive-go; \
		done; \
	done

help:
	@echo "Targets:"
	@echo "  build      build ./$(BIN) (the installed command is 'hive-go')"
	@echo "  install    go install the CLI as 'hive-go'"
	@echo "  vet        go vet across root library and cmd/hive-go submodule"
	@echo "  e2e        run both CLI and library E2E suites (requires HIVE_ALLOW_DDL=1)"
	@echo "  e2e-cli    run the CLI E2E suite (requires HIVE_ALLOW_DDL=1)"
	@echo "  e2e-lib    run the Go library & database/sql driver E2E suite (requires HIVE_ALLOW_DDL=1)"
	@echo "  test       alias for vet (no unit tests)"
	@echo "  generate   regenerate internal/tcliservice (thrift 0.19.0)"
	@echo "  assets     regenerate docs images (requires Pillow)"
	@echo "  cross      cross-compile linux/darwin/windows amd64+arm64"
	@echo "  release    same as cross, binaries in dist/"
	@echo "  clean      remove the binary and dist/"
