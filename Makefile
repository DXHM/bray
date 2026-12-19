BINARY  := bray
PKG     := github.com/DXHM/bray
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
COMMIT  ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo none)
DATE    ?= $(shell date -u +%Y-%m-%dT%H:%M:%SZ)
PREFIX  ?= /usr/local/bin

LDFLAGS := -s -w \
	-X $(PKG)/internal/cli.Version=$(VERSION) \
	-X $(PKG)/internal/cli.Commit=$(COMMIT) \
	-X $(PKG)/internal/cli.BuildDate=$(DATE)

GOFLAGS := -trimpath
export CGO_ENABLED=0

.PHONY: all build test vet fmt tidy clean install cross snapshot help

all: build

## build: 编译当前平台的可执行文件到 bin/bray
build:
	go build $(GOFLAGS) -ldflags "$(LDFLAGS)" -o bin/$(BINARY) ./cmd/bray

## test: 运行全部单元测试
test:
	go test ./...

## vet: 静态检查
vet:
	go vet ./...

## fmt: 格式化代码
fmt:
	gofmt -w .

## tidy: 整理依赖
tidy:
	go mod tidy

## install: 安装到 $(PREFIX)（默认 /usr/local/bin）
install: build
	install -d $(PREFIX)
	install -m755 bin/$(BINARY) $(PREFIX)/$(BINARY)

## cross: 交叉编译常用的 Linux 架构
cross:
	GOOS=linux GOARCH=amd64 go build $(GOFLAGS) -ldflags "$(LDFLAGS)" -o dist/$(BINARY)_linux_amd64 ./cmd/bray
	GOOS=linux GOARCH=arm64 go build $(GOFLAGS) -ldflags "$(LDFLAGS)" -o dist/$(BINARY)_linux_arm64 ./cmd/bray
	GOOS=linux GOARCH=386   go build $(GOFLAGS) -ldflags "$(LDFLAGS)" -o dist/$(BINARY)_linux_386 ./cmd/bray
	GOOS=linux GOARCH=arm GOARM=7 go build $(GOFLAGS) -ldflags "$(LDFLAGS)" -o dist/$(BINARY)_linux_armv7 ./cmd/bray

## snapshot: 本地打一个不发布的 release 包
snapshot:
	goreleaser release --snapshot --clean

## clean: 清理构建产物
clean:
	rm -rf bin dist

## help: 显示帮助
help:
	@sed -n 's/^## //p' $(MAKEFILE_LIST) | awk 'BEGIN{FS=": "};{printf "  \033[36m%-10s\033[0m %s\n", $$1, $$2}'
