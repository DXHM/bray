//go:build windows

package cli

import (
	"os"
	"os/exec"
)

// runExec 在非 Windows 以外的平台上改用子进程方式，便于开发调试。
func runExec(bin string, args []string, extraEnv []string) error {
	cmd := exec.Command(bin, args[1:]...)
	cmd.Env = append(os.Environ(), extraEnv...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			os.Exit(ee.ExitCode())
		}
		return err
	}
	return nil
}
