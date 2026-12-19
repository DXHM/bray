package engine

import (
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/DXHM/bray/internal/config"
)

// StartOptions 是启动内核所需的参数。
type StartOptions struct {
	Core   string
	Config string
	Dir    string
	Log    string
}

// Start 后台启动内核，返回进程号。
func Start(o StartOptions) (int, error) {
	return startProcess(o)
}

// Stop 停止内核（先 SIGTERM，超时后 SIGKILL）。
func Stop(pid int, timeout time.Duration) error {
	if pid <= 0 {
		return nil
	}
	return terminate(pid, timeout)
}

// Alive 判断进程是否存活。
func Alive(pid int) bool {
	return alive(pid)
}

// RunForeground 前台运行内核（供 systemd / 调试使用）。
func RunForeground(o StartOptions) error {
	return runForeground(o)
}

// WaitReady 等待内核监听端口。
func WaitReady(port int, timeout time.Duration) error {
	addr := net.JoinHostPort("127.0.0.1", strconv.Itoa(port))
	deadline := time.Now().Add(timeout)
	for {
		conn, err := net.DialTimeout("tcp", addr, 300*time.Millisecond)
		if err == nil {
			conn.Close()
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("等待 127.0.0.1:%d 就绪超时（%s）", port, timeout)
		}
		time.Sleep(120 * time.Millisecond)
	}
}

// PortInUse 判断本地端口是否已被占用。
func PortInUse(port int) bool {
	l, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		return true
	}
	l.Close()
	return false
}

// FreePort 申请一个空闲端口。
func FreePort() (int, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port, nil
}

// FindCore 定位 mihomo 可执行文件。
func FindCore(p config.Paths, s config.Settings) (string, error) {
	if v := strings.TrimSpace(os.Getenv("BRAY_CORE")); v != "" {
		if fileExists(v) {
			return v, nil
		}
		return "", fmt.Errorf("BRAY_CORE 指向的文件不存在：%s", v)
	}
	if s.CorePath != "" && fileExists(s.CorePath) {
		return s.CorePath, nil
	}
	if fileExists(p.CoreFile) {
		return p.CoreFile, nil
	}
	if v, err := exec.LookPath("mihomo"); err == nil {
		return v, nil
	}
	return "", errors.New("未找到 mihomo 内核，执行 bray core install 自动下载")
}

// CoreVersion 返回内核版本字符串。
func CoreVersion(core string) string {
	out, err := exec.Command(core, "-v").CombinedOutput()
	if err != nil {
		return ""
	}
	line := strings.TrimSpace(strings.SplitN(string(out), "\n", 2)[0])
	return line
}

// WriteConfig 把配置写入运行时目录。
func WriteConfig(p config.Paths, doc *Doc) error {
	data, err := yaml.Marshal(doc)
	if err != nil {
		return err
	}
	header := "# 本文件由 Bray 自动生成，每次 bray on 都会覆盖；请勿手工修改。\n"
	return p.WriteFile(p.CoreConf, append([]byte(header), data...), 0o600)
}

func fileExists(path string) bool {
	st, err := os.Stat(path)
	return err == nil && !st.IsDir()
}
