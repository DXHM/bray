// Command bray 是 Linux 下轻量级的代理命令行管理器。
package main

import (
	"os"

	"github.com/DXHM/bray/internal/cli"
)

var (
	version   = "0.1.0"
	commit    = "none"
	buildDate = "unknown"
)

func main() {
	cli.Version = version
	cli.Commit = commit
	cli.BuildDate = buildDate
	os.Exit(cli.Run(os.Args[1:]))
}
