//go:build linux

package sysproxy

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/DXHM/bray/internal/config"
)

type gnomeBackup struct {
	Mode      string `json:"mode"`
	HTTPHost  string `json:"http_host"`
	HTTPPort  string `json:"http_port"`
	HTTPSHost string `json:"https_host"`
	HTTPSPort string `json:"https_port"`
	SOCKSHost string `json:"socks_host"`
	SOCKSPort string `json:"socks_port"`
}

type backup struct {
	Desktop  string       `json:"desktop"`
	GNOME    *gnomeBackup `json:"gnome,omitempty"`
	KDE      bool         `json:"kde"`
	KDEProxy string       `json:"kde_proxy_type,omitempty"`
	KDEHTTP  string       `json:"kde_http,omitempty"`
	KDEHTTPS string       `json:"kde_https,omitempty"`
	KDESOCKS string       `json:"kde_socks,omitempty"`
	EnvFile  bool         `json:"env_file"`
	Port     int          `json:"port"`
	EnvPath  string       `json:"env_path,omitempty"`
}

// Supported 报告当前平台是否支持写入系统代理。
func Supported() bool { return true }

// Detect 返回识别到的桌面环境名称。
func Detect() string {
	d := strings.ToLower(strings.TrimSpace(os.Getenv("XDG_CURRENT_DESKTOP")))
	if d == "" {
		d = strings.ToLower(strings.TrimSpace(os.Getenv("DESKTOP_SESSION")))
	}
	if d == "" {
		return "unknown"
	}
	return d
}

// Apply 把 127.0.0.1:port 写入系统代理设置，返回生效的位置。
func Apply(p config.Paths, port int) (*Status, error) {
	desktop := Detect()
	b := backup{Desktop: desktop, Port: port}
	status := &Status{Desktop: desktop}

	useGNOME := hasCmd("gsettings") && isGNOME(desktop)
	useKDE := (hasCmd("kwriteconfig6") || hasCmd("kwriteconfig5")) && isKDE(desktop)

	if useGNOME {
		b.GNOME = &gnomeBackup{
			Mode:      gsGet("org.gnome.system.proxy", "mode"),
			HTTPHost:  gsGet("org.gnome.system.proxy.http", "host"),
			HTTPPort:  gsGet("org.gnome.system.proxy.http", "port"),
			HTTPSHost: gsGet("org.gnome.system.proxy.https", "host"),
			HTTPSPort: gsGet("org.gnome.system.proxy.https", "port"),
			SOCKSHost: gsGet("org.gnome.system.proxy.socks", "host"),
			SOCKSPort: gsGet("org.gnome.system.proxy.socks", "port"),
		}
	}
	if useKDE {
		b.KDE = true
		b.KDEProxy = kdeGet("ProxyType")
		b.KDEHTTP = kdeGet("httpProxy")
		b.KDEHTTPS = kdeGet("httpsProxy")
		b.KDESOCKS = kdeGet("socksProxy")
	}
	b.EnvFile = true
	b.EnvPath = envPath(p)

	// 先备份，再修改，失败时便于恢复
	if _, err := os.Stat(p.SysProxyFile); os.IsNotExist(err) {
		data, _ := json.MarshalIndent(b, "", "  ")
		if err := p.WriteFile(p.SysProxyFile, data, 0o600); err != nil {
			return nil, fmt.Errorf("无法写入系统代理备份：%w", err)
		}
	}

	if useGNOME {
		if err := applyGNOME(port); err != nil {
			return nil, fmt.Errorf("写入 GNOME 代理设置失败：%w", err)
		}
		status.Applied = append(status.Applied, "GNOME (gsettings)")
	}
	if useKDE {
		if err := applyKDE(port); err != nil {
			return nil, fmt.Errorf("写入 KDE 代理设置失败：%w", err)
		}
		status.Applied = append(status.Applied, "KDE (kioslaverc)")
	}
	if err := writeEnvFile(b.EnvPath, port); err != nil {
		return nil, fmt.Errorf("写入会话环境变量失败：%w", err)
	}
	status.Applied = append(status.Applied, "~/.config/environment.d/95-bray.conf")

	if len(status.Applied) == 0 {
		return nil, errors.New("未检测到受支持的桌面环境（GNOME/KDE），请改用 bray run 或全局模式")
	}
	return status, nil
}

// Restore 还原系统代理设置。
func Restore(p config.Paths) ([]string, error) {
	data, err := os.ReadFile(p.SysProxyFile)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var b backup
	if err := json.Unmarshal(data, &b); err != nil {
		return nil, err
	}
	var done []string

	if b.GNOME != nil {
		if b.GNOME.Mode != "" {
			_ = gsSet("org.gnome.system.proxy", "mode", b.GNOME.Mode)
		}
		_ = gsSet("org.gnome.system.proxy.http", "host", b.GNOME.HTTPHost)
		_ = gsSet("org.gnome.system.proxy.http", "port", b.GNOME.HTTPPort)
		_ = gsSet("org.gnome.system.proxy.https", "host", b.GNOME.HTTPSHost)
		_ = gsSet("org.gnome.system.proxy.https", "port", b.GNOME.HTTPSPort)
		_ = gsSet("org.gnome.system.proxy.socks", "host", b.GNOME.SOCKSHost)
		_ = gsSet("org.gnome.system.proxy.socks", "port", b.GNOME.SOCKSPort)
		// 常见的"从未设置过"状态
		if b.GNOME.Mode == "" || b.GNOME.Mode == "'none'" {
			_ = gsSet("org.gnome.system.proxy", "mode", "'none'")
		}
		done = append(done, "GNOME")
	}
	if b.KDE {
		_ = kdeSet("ProxyType", firstNonEmpty(b.KDEProxy, "0"))
		_ = kdeSet("httpProxy", b.KDEHTTP)
		_ = kdeSet("httpsProxy", b.KDEHTTPS)
		_ = kdeSet("socksProxy", b.KDESOCKS)
		done = append(done, "KDE")
	}
	envFile := b.EnvPath
	if envFile == "" {
		envFile = envPath(p)
	}
	if err := os.Remove(envFile); err == nil {
		done = append(done, "环境变量文件")
	}
	_ = os.Remove(p.SysProxyFile)
	return done, nil
}

func envPath(p config.Paths) string {
	return filepath.Join(filepath.Dir(p.ConfigDir), "environment.d", "95-bray.conf")
}

func writeEnvFile(path string, port int) error {
	var sb strings.Builder
	sb.WriteString("# 由 bray 生成，bray off 时自动删除\n")
	sb.WriteString("http_proxy=http://127.0.0.1:" + itoa(port) + "\n")
	sb.WriteString("https_proxy=http://127.0.0.1:" + itoa(port) + "\n")
	sb.WriteString("all_proxy=socks5h://127.0.0.1:" + itoa(port) + "\n")
	sb.WriteString("HTTP_PROXY=http://127.0.0.1:" + itoa(port) + "\n")
	sb.WriteString("HTTPS_PROXY=http://127.0.0.1:" + itoa(port) + "\n")
	sb.WriteString("ALL_PROXY=socks5h://127.0.0.1:" + itoa(port) + "\n")
	sb.WriteString("no_proxy=localhost,127.0.0.1,::1,10.0.0.0/8,172.16.0.0/12,192.168.0.0/16\n")
	sb.WriteString("NO_PROXY=localhost,127.0.0.1,::1,10.0.0.0/8,172.16.0.0/12,192.168.0.0/16\n")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(sb.String()), 0o600)
}

func applyGNOME(port int) error {
	steps := [][3]string{
		{"org.gnome.system.proxy", "mode", "'manual'"},
		{"org.gnome.system.proxy", "use-same-proxy", "true"},
		{"org.gnome.system.proxy.http", "host", "'127.0.0.1'"},
		{"org.gnome.system.proxy.http", "port", itoa(port)},
		{"org.gnome.system.proxy.https", "host", "'127.0.0.1'"},
		{"org.gnome.system.proxy.https", "port", itoa(port)},
		{"org.gnome.system.proxy.socks", "host", "'127.0.0.1'"},
		{"org.gnome.system.proxy.socks", "port", itoa(port)},
	}
	for _, s := range steps {
		if err := gsSet(s[0], s[1], s[2]); err != nil {
			return err
		}
	}
	return nil
}

func applyKDE(port int) error {
	addr := "127.0.0.1:" + itoa(port)
	kv := [][2]string{
		{"ProxyType", "1"},
		{"httpProxy", "http://" + addr},
		{"httpsProxy", "http://" + addr},
		{"socksProxy", "socks://" + addr},
		{"NoProxyFor", "localhost,127.0.0.1,::1"},
	}
	for _, pair := range kv {
		if err := kdeSet(pair[0], pair[1]); err != nil {
			return err
		}
	}
	return nil
}

func gsGet(schema, key string) string {
	out, err := exec.Command("gsettings", "get", schema, key).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func gsSet(schema, key, value string) error {
	if value == "" {
		return nil
	}
	return exec.Command("gsettings", "set", schema, key, value).Run()
}

func kdeTool() string {
	if hasCmd("kwriteconfig6") {
		return "kwriteconfig6"
	}
	return "kwriteconfig5"
}

func kdeSet(key, value string) error {
	if value == "" {
		return nil
	}
	return exec.Command(kdeTool(), "--file", "kioslaverc", "--group", "Proxy Settings", "--key", key, value).Run()
}

func kdeGet(key string) string {
	tool := "kreadconfig5"
	if hasCmd("kreadconfig6") {
		tool = "kreadconfig6"
	}
	if !hasCmd(tool) {
		return ""
	}
	out, err := exec.Command(tool, "--file", "kioslaverc", "--group", "Proxy Settings", "--key", key).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func hasCmd(name string) bool {
	_, err := exec.LookPath(name)
	return err == nil
}

func isGNOME(desktop string) bool {
	for _, k := range []string{"gnome", "unity", "cinnamon", "budgie", "pop", "pantheon"} {
		if strings.Contains(desktop, k) {
			return true
		}
	}
	return false
}

func isKDE(desktop string) bool {
	return strings.Contains(desktop, "kde") || strings.Contains(desktop, "plasma")
}

func itoa(n int) string {
	return fmt.Sprintf("%d", n)
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}
