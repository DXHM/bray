//go:build !windows

package cli

import (
	"os"
	"syscall"
)

// runExec 用代理环境变量替换当前进程（Linux 上 exec 语义，
// 信号、退出码与 stdin/stdout 全部原样交给目标程序）。
func runExec(bin string, args []string, extraEnv []string) error {
	env := append(os.Environ(), extraEnv...)
	return syscall.Exec(bin, args, env)
}
