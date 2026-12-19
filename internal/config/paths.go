// Package config 负责 Bray 的配置目录、节点库与运行时状态的持久化。
package config

import (
	"errors"
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

// 代理模式。
const (
	ModeProxy  = "proxy"  // 普通代理：只在本机开一个 http/socks5 端口，按需通过 bray run 使用
	ModeSystem = "system" // 系统代理：在普通代理基础上，写入桌面环境 / 会话级的代理设置
	ModeGlobal = "global" // 全局代理：TUN 接管全部流量（需要 root）
)

// ValidMode 判断模式是否合法。
func ValidMode(m string) bool {
	switch m {
	case ModeProxy, ModeSystem, ModeGlobal:
		return true
	}
	return false
}

// IsRoot 判断当前进程是否以 root / 管理员身份运行。
func IsRoot() bool { return isRoot() }

// Paths 汇总 Bray 在磁盘上的所有路径。
type Paths struct {
	Home string

	ConfigDir string
	StateDir  string
	CacheDir  string
	BinDir    string

	ConfigFile   string // profiles.yaml：节点、订阅、设置
	StateFile    string // state.json：运行状态（进程号、端口、密钥）
	SysProxyFile string // sysproxy.json：系统代理备份

	RuntimeDir string // mihomo 工作目录
	CoreConf   string // mihomo config.yaml
	CoreLog    string // mihomo 运行日志
	LogFile    string // bray 自身日志
	CoreFile   string // mihomo 可执行文件

	// OwnerUID / OwnerGID 用于 sudo 场景：root 写文件后归还给原用户。
	OwnerUID int
	OwnerGID int
}

// Resolve 计算所有路径。
//
// 通过 sudo 运行时（特别是全局/TUN 模式），会自动使用原用户的家目录，
// 保证 `sudo bray on -m global` 与普通用户下的 `bray ls` 看到同一份配置。
// 也可以用 BRAY_HOME 显式指定。
func Resolve() (Paths, error) {
	home, uid, gid := resolveIdentity()
	if home == "" {
		return Paths{}, errors.New("无法确定用户主目录，请设置环境变量 BRAY_HOME")
	}
	cfgHome := envOr("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	stateHome := envOr("XDG_STATE_HOME", filepath.Join(home, ".local", "state"))
	cacheHome := envOr("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	dataHome := envOr("XDG_DATA_HOME", filepath.Join(home, ".local", "share"))

	configDir := filepath.Join(cfgHome, "bray")
	stateDir := filepath.Join(stateHome, "bray")
	runtimeDir := filepath.Join(stateDir, "mihomo")

	p := Paths{
		Home:         home,
		ConfigDir:    configDir,
		StateDir:     stateDir,
		CacheDir:     filepath.Join(cacheHome, "bray"),
		BinDir:       filepath.Join(dataHome, "bray", "bin"),
		ConfigFile:   filepath.Join(configDir, "profiles.yaml"),
		StateFile:    filepath.Join(stateDir, "state.json"),
		SysProxyFile: filepath.Join(stateDir, "sysproxy.json"),
		RuntimeDir:   runtimeDir,
		CoreConf:     filepath.Join(runtimeDir, "config.yaml"),
		CoreLog:      filepath.Join(runtimeDir, "mihomo.log"),
		LogFile:      filepath.Join(stateDir, "bray.log"),
		OwnerUID:     uid,
		OwnerGID:     gid,
	}
	p.CoreFile = filepath.Join(p.BinDir, "mihomo")
	if runtime.GOOS == "windows" {
		p.CoreFile += ".exe"
	}
	return p, nil
}

// EnsureDirs 创建所有需要的目录（权限 0700）。
func (p Paths) EnsureDirs() error {
	for _, dir := range []string{p.ConfigDir, p.StateDir, p.CacheDir, p.BinDir, p.RuntimeDir} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return fmt.Errorf("创建目录 %s 失败: %w", dir, err)
		}
		if p.OwnerUID > 0 && isRoot() {
			_ = os.Chown(dir, p.OwnerUID, p.OwnerGID)
		}
	}
	return nil
}

// Chown 在 root 下把文件归还给原用户，避免 sudo 之后普通用户无法读写。
func (p Paths) Chown(path string) {
	if p.OwnerUID > 0 && isRoot() {
		_ = os.Chown(path, p.OwnerUID, p.OwnerGID)
	}
}

// WriteFile 以原子方式写入文件，并修正属主。
func (p Paths) WriteFile(path string, data []byte, perm os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".bray-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmpName, perm); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	p.Chown(path)
	return nil
}

func resolveIdentity() (home string, uid, gid int) {
	uid, gid = currentIDs()
	if h := strings.TrimSpace(os.Getenv("BRAY_HOME")); h != "" {
		return h, uid, gid
	}
	if uid == 0 {
		if su := strings.TrimSpace(os.Getenv("SUDO_USER")); su != "" && su != "root" {
			if u, err := user.Lookup(su); err == nil {
				u2, _ := strconv.Atoi(u.Uid)
				g2, _ := strconv.Atoi(u.Gid)
				return u.HomeDir, u2, g2
			}
		}
	}
	h, err := os.UserHomeDir()
	if err != nil {
		return "", uid, gid
	}
	return h, uid, gid
}

func envOr(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}
