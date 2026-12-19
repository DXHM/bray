//go:build !windows

package engine

import (
	"os"
	"os/exec"
	"syscall"
	"time"
)

func startProcess(o StartOptions) (int, error) {
	logf, err := os.OpenFile(o.Log, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return 0, err
	}
	defer logf.Close()

	cmd := exec.Command(o.Core, "-d", o.Dir, "-f", o.Config)
	cmd.Stdout = logf
	cmd.Stderr = logf
	cmd.Stdin = nil
	// 新建会话，让内核脱离当前终端，退出 shell 也不受影响
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Env = append(os.Environ(), "CLASH_HOME_DIR="+o.Dir)
	if err := cmd.Start(); err != nil {
		return 0, err
	}
	pid := cmd.Process.Pid
	if err := cmd.Process.Release(); err != nil {
		return pid, nil
	}
	return pid, nil
}

func alive(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(pid, syscall.Signal(0))
	return err == nil || err == syscall.EPERM
}

func terminate(pid int, timeout time.Duration) error {
	if err := syscall.Kill(pid, syscall.SIGTERM); err != nil {
		if err == syscall.ESRCH {
			return nil
		}
		return err
	}
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if !alive(pid) {
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	_ = syscall.Kill(pid, syscall.SIGKILL)
	time.Sleep(200 * time.Millisecond)
	return nil
}

func runForeground(o StartOptions) error {
	cmd := exec.Command(o.Core, "-d", o.Dir, "-f", o.Config)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Stdin = os.Stdin
	cmd.Env = append(os.Environ(), "CLASH_HOME_DIR="+o.Dir)
	return cmd.Run()
}
