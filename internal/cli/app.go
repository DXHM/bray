package cli

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/DXHM/bray/internal/config"
	"github.com/DXHM/bray/internal/engine"
	"github.com/DXHM/bray/internal/link"
	"github.com/DXHM/bray/internal/sysproxy"
)

func (a *App) bootstrap() error {
	if a.cfg != nil {
		return nil
	}
	p, err := config.Resolve()
	if err != nil {
		return err
	}
	cfg, err := config.Load(p)
	if err != nil {
		return err
	}
	a.paths = p
	a.cfg = cfg
	return nil
}

func (a *App) state() config.State { return config.LoadState(a.paths) }

func (a *App) running() bool {
	st := a.state()
	return st.PID > 0 && engineAlive(st.PID)
}

func (a *App) core() (string, error) {
	return engine.FindCore(a.paths, a.cfg.Settings)
}

func (a *App) api() (*engine.API, config.State, error) {
	st := a.state()
	if st.PID <= 0 || !engineAlive(st.PID) {
		return nil, st, errors.New("代理未运行，先执行 bray on")
	}
	return engine.NewAPI(st.ControllerPort, st.Secret), st, nil
}

// start 启动内核；foreground 为 true 时阻塞运行（systemd / 调试）。
func (a *App) start(mode string, foreground bool) error {
	st := a.state()
	if st.PID > 0 && engineAlive(st.PID) {
		return fmt.Errorf("Bray 已在运行（pid %d），如需重启请执行 bray restart", st.PID)
	}
	if mode == "" {
		mode = a.cfg.Mode
	}
	if mode == "" {
		mode = config.ModeProxy
	}
	mode, ok := normalizeMode(mode)
	if !ok {
		return usagef("未知模式 %q，可选：proxy / system / global", mode)
	}
	if len(a.cfg.Profiles) == 0 {
		return errors.New("还没有任何节点，先执行 bray import <分享链接>")
	}
	if mode == config.ModeGlobal && !config.IsRoot() {
		return errors.New("全局代理（TUN）需要 root 权限，请执行：sudo bray on -m global")
	}
	core, err := a.core()
	if err != nil {
		return err
	}
	if a.cfg.Settings.Port == a.cfg.Settings.ControllerPort {
		return errors.New("代理端口和 API 端口不能相同，执行 bray config set controller-port 9098 调整")
	}
	if engine.PortInUse(a.cfg.Settings.Port) {
		return fmt.Errorf("端口 %d 已被占用，可用 bray config set port 7891 换一个", a.cfg.Settings.Port)
	}

	secret := randomHex(16)
	doc, err := engine.Build(a.cfg, mode, secret)
	if err != nil {
		return err
	}
	if err := a.paths.EnsureDirs(); err != nil {
		return err
	}
	if err := engine.WriteConfig(a.paths, doc); err != nil {
		return fmt.Errorf("写入内核配置失败：%w", err)
	}

	opts := engine.StartOptions{
		Core:   core,
		Config: a.paths.CoreConf,
		Dir:    a.paths.RuntimeDir,
		Log:    a.paths.CoreLog,
	}
	if foreground {
		a.ui.Info("前台运行「%s」，Ctrl+C 结束", modeLabel(mode))
		return engine.RunForeground(opts)
	}

	pid, err := engine.Start(opts)
	if err != nil {
		return fmt.Errorf("启动内核失败：%w", err)
	}
	newState := config.State{
		Mode:           mode,
		PID:            pid,
		Port:           a.cfg.Settings.Port,
		ControllerPort: a.cfg.Settings.ControllerPort,
		Secret:         secret,
		StartedAt:      time.Now(),
		CoreVersion:    engine.CoreVersion(core),
	}
	if p := a.cfg.CurrentProfile(); p != nil {
		newState.CurrentID = p.ID
	}

	if err := engine.WaitReady(newState.ControllerPort, 20*time.Second); err != nil {
		_ = engine.Stop(pid, 2*time.Second)
		msg := fmt.Sprintf("内核启动失败：%v", err)
		if tail := tailFile(a.paths.CoreLog, 10); tail != "" {
			msg += "\n内核日志：\n" + tail
		}
		return errors.New(msg + "\n完整日志：bray log")
	}
	if err := a.paths.SaveState(newState); err != nil {
		a.ui.Warn("写入运行状态失败：%v", err)
	}

	if p := a.cfg.CurrentProfile(); p != nil {
		if api := engine.NewAPI(newState.ControllerPort, secret); api != nil {
			if err := api.Select(engine.GroupName, p.Name); err != nil && a.ui.Verbose {
				a.ui.Warn("切换出口失败：%v", err)
			}
		}
	}

	if mode == config.ModeSystem {
		status, err := sysproxy.Apply(a.paths, newState.Port)
		if err != nil {
			a.ui.Warn("系统代理写入失败：%v", err)
		} else {
			a.ui.Success("系统代理已写入：%s", strings.Join(status.Applied, "、"))
		}
	}

	a.cfg.Mode = mode
	if err := a.cfg.Save(a.paths); err != nil {
		a.ui.Warn("保存配置失败：%v", err)
	}

	a.ui.Success("代理已启用 · %s", modeLabel(mode))
	a.printListen(newState)
	return nil
}

func (a *App) printListen(st config.State) {
	name := "未选择节点"
	if p := a.cfg.CurrentProfile(); p != nil {
		name = fmt.Sprintf("%s（%s）", p.Name, p.Detail())
	}
	a.ui.KeyValue("节点", name)
	a.ui.KeyValue("本地代理", fmt.Sprintf("%s  %s", a.ui.Cyan(fmt.Sprintf("127.0.0.1:%d", st.Port)), a.ui.Dim("HTTP + SOCKS5")))
	if st.Mode == config.ModeProxy {
		a.ui.KeyValue("用法", a.ui.Dim("bray curl https://…   或   eval \"$(bray env)\""))
	}
}

func (a *App) stop() error {
	st := a.state()
	stopped := false
	if st.PID > 0 && engineAlive(st.PID) {
		if err := engine.Stop(st.PID, 5*time.Second); err != nil {
			return fmt.Errorf("停止内核失败：%v（若是全局模式请用 sudo bray off）", err)
		}
		stopped = true
	}
	if done, err := sysproxy.Restore(a.paths); err != nil {
		a.ui.Warn("还原系统代理失败：%v", err)
	} else if len(done) > 0 {
		a.ui.Info("已还原系统代理：%s", strings.Join(done, "、"))
	}
	if err := a.paths.ClearState(); err != nil {
		a.ui.Warn("清理运行状态失败：%v", err)
	}
	if stopped {
		a.ui.Success("代理已关闭")
	} else {
		a.ui.Info("代理本来就没有运行")
	}
	return nil
}

// reload 在节点列表变化后重启内核（沿用当前模式）。
func (a *App) reload() {
	st := a.state()
	if st.PID <= 0 || !engineAlive(st.PID) {
		return
	}
	mode := st.Mode
	a.ui.Info("节点已变化，正在重启内核…")
	if err := engine.Stop(st.PID, 5*time.Second); err != nil {
		a.ui.Warn("停止旧内核失败：%v", err)
	}
	_ = a.paths.ClearState()
	if err := a.start(mode, false); err != nil {
		a.ui.Warn("重启失败：%v", err)
	}
}

// ensureRunning 确保代理在运行，未运行时自动以当前模式启动。
func (a *App) ensureRunning() (config.State, error) {
	if st := a.state(); st.PID > 0 && engineAlive(st.PID) {
		return st, nil
	}
	if err := a.start("", false); err != nil {
		return config.State{}, err
	}
	return a.state(), nil
}

// readInput 读取导入源：分享链接 / 文件 / 订阅 URL / 标准输入。
func readInput(arg string) (text string, source string, err error) {
	if arg == "-" {
		data, err := io.ReadAll(os.Stdin)
		return string(data), "标准输入", err
	}
	if st, statErr := os.Stat(arg); statErr == nil && !st.IsDir() {
		data, err := os.ReadFile(arg)
		return string(data), filepath.Base(arg), err
	}
	if link.LooksLikeLink(arg) {
		return arg, "命令行", nil
	}
	if strings.HasPrefix(arg, "http://") || strings.HasPrefix(arg, "https://") || strings.HasPrefix(arg, "file://") {
		data, name, err := fetchURL(arg)
		return string(data), name, err
	}
	return arg, "命令行", nil
}

// fetchURL 下载订阅内容。
func fetchURL(raw string) ([]byte, string, error) {
	raw = strings.TrimSpace(raw)
	if strings.HasPrefix(raw, "file://") {
		p := strings.TrimPrefix(raw, "file://")
		data, err := os.ReadFile(p)
		return data, filepath.Base(p), err
	}
	if !strings.Contains(raw, "://") {
		if st, err := os.Stat(raw); err == nil && !st.IsDir() {
			data, err := os.ReadFile(raw)
			return data, filepath.Base(raw), err
		}
		return nil, "", fmt.Errorf("无法识别的地址：%s", raw)
	}
	req, err := http.NewRequest("GET", raw, nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("User-Agent", "bray/"+Version)
	req.Header.Set("Accept", "*/*")
	client := &http.Client{Timeout: 60 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, "", fmt.Errorf("下载订阅失败：%w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, "", fmt.Errorf("下载订阅失败：HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return nil, "", err
	}
	name := resp.Request.URL.Hostname()
	return data, name, nil
}

func randomHex(n int) string {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(buf)
}

func engineAlive(pid int) bool { return engine.Alive(pid) }

func normalizeMode(m string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(m)) {
	case "proxy", "normal", "p", "普通", "普通代理", "0":
		return config.ModeProxy, true
	case "system", "sys", "s", "系统", "系统代理", "1":
		return config.ModeSystem, true
	case "global", "tun", "g", "全局", "全局代理", "2":
		return config.ModeGlobal, true
	}
	return m, false
}

func humanDuration(d time.Duration) string {
	if d < time.Minute {
		return fmt.Sprintf("%d 秒", int(d.Seconds()))
	}
	if d < time.Hour {
		return fmt.Sprintf("%d 分 %d 秒", int(d.Minutes()), int(d.Seconds())%60)
	}
	return fmt.Sprintf("%d 时 %d 分", int(d.Hours()), int(d.Minutes())%60)
}

func tailFile(path string, n int) string {
	data, err := os.ReadFile(path)
	if err != nil || len(data) == 0 {
		return ""
	}
	lines := strings.Split(strings.TrimRight(string(data), "\n"), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}
