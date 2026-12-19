// Command bray 是 Linux 下轻量级的代理命令行管理器。
//
// 版本信息由构建时通过 ldflags 注入 internal/cli 的 Version / Commit / BuildDate，
// 这里不再重复定义，否则会覆盖注入值。
package main

import (
	"os"

	"github.com/DXHM/bray/internal/cli"
)

func main() {
	os.Exit(cli.Run(os.Args[1:]))
}
