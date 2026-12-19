package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/DXHM/bray/internal/config"
	"github.com/DXHM/bray/internal/engine"
	"github.com/DXHM/bray/internal/model"
	"github.com/DXHM/bray/internal/sysproxy"
)

func (a *App) cmdMode(args []string) error {
	if len(args) == 0 {
		mode := a.cfg.Mode
		if st := a.state(); st.PID > 0 && engineAlive(st.PID) {
			mode = st.Mode
		}
		a.ui.Printf("  当前模式：%s %s\n", a.ui.Bold(modeLabel(mode)), a.ui.Dim("("+mode+")"))
		a.ui.Blank()
		a.ui.Println("  " + a.ui.Bold("三种模式"))
		a.ui.Printf("    %s  %s\n", a.ui.Cyan("proxy "), "只在本机开 127.0.0.1:PORT（HTTP+SOCKS5），用 bray run / eval $(bray env) 按需代理")
		a.ui.Printf("    %s  %s\n", a.ui.Cyan("system"), "在 proxy 基础上写入 GNOME/KDE 与会话环境变量（新终端生效）")
		a.ui.Printf("    %s  %s\n", a.ui.Cyan("global"), "TUN 接管整机流量，任何程序无需设置（需要 root）")
		a.ui.Blank()
		a.ui.Printf("  切换：%s / %s / %s\n",
			a.ui.Cyan("bray mode proxy"), a.ui.Cyan("bray mode system"), a.ui.Cyan("bray mode global"))
		return nil
	}
	m, ok := normalizeMode(args[0])
	if !ok {
		return usagef("未知模式 %q，可选：proxy / system / global", args[0])
	}
	a.cfg.Mode = m
	if err := a.cfg.Save(a.paths); err != nil {
		return err
	}
	a.ui.Success("默认模式已设为：%s（%s）", modeLabel(m), m)
	if m == config.ModeSystem && !sysproxy.Supported() {
		a.ui.Warn("当前平台不支持写入系统代理，system 模式会退化为 proxy 模式（仅开本地端口）")
	}
	if a.running() {
		if m == config.ModeGlobal && !config.IsRoot() {
			return errors.New("全局模式需要 root，请执行：sudo bray on -m global")
		}
		a.ui.Info("正在按新模式重启内核…")
		if err := a.stop(); err != nil {
			return err
		}
		return a.start(m, false)
	}
	return nil
}

func (a *App) cmdOn(args []string) error {
	fs := newFlagSet("on")
	mode := fs.String("mode", "", "代理模式：proxy / system / global")
	fs.StringVar(mode, "m", "", "代理模式：proxy / system / global")
	fg := fs.Bool("foreground", false, "前台运行（systemd 使用）")
	fs.BoolVar(fg, "f", false, "前台运行（systemd 使用）")
	if err := fs.Parse(args); err != nil {
		return usagef("%v", err)
	}
	return a.start(*mode, *fg)
}

func (a *App) cmdOff([]string) error { return a.stop() }

func (a *App) cmdRestart([]string) error {
	mode := a.cfg.Mode
	if st := a.state(); st.PID > 0 && engineAlive(st.PID) {
		mode = st.Mode
	}
	if err := a.stop(); err != nil {
		return err
	}
	return a.start(mode, false)
}

func (a *App) cmdStatus(args []string) error {
	fs := newFlagSet("status")
	asJSON := fs.Bool("json", false, "以 JSON 输出")
	fs.BoolVar(asJSON, "j", false, "以 JSON 输出")
	if err := fs.Parse(args); err != nil {
		return usagef("%v", err)
	}

	st := a.state()
	running := st.PID > 0 && engineAlive(st.PID)
	now := ""
	coreVersion := st.CoreVersion
	if running {
		api := engine.NewAPI(st.ControllerPort, st.Secret)
		if sel, err := api.Now(engine.GroupName); err == nil {
			now = sel
		}
		if v, err := api.Version(); err == nil && v != "" {
			coreVersion = v
		}
	}

	if *asJSON || a.ui.JSON {
		out := map[string]any{
			"version":         Version,
			"running":         running,
			"mode":            st.Mode,
			"pid":             st.PID,
			"port":            st.Port,
			"controller_port": st.ControllerPort,
			"current":         now,
			"node":            a.currentName(),
			"uptime_seconds":  int(st.Uptime().Seconds()),
			"core_version":    coreVersion,
		}
		data, _ := json.MarshalIndent(out, "", "  ")
		a.ui.Println(string(data))
		return nil
	}

	a.ui.Printf("  %s %s\n", a.ui.Bold("Bray"), a.ui.Dim("v"+Version))
	a.ui.Blank()

	if !running {
		a.ui.KeyValue("状态", a.ui.Red("未运行"))
		a.ui.KeyValue("默认模式", fmt.Sprintf("%s（%s）", modeLabel(a.cfg.Mode), a.cfg.Mode))
		a.ui.KeyValue("当前节点", a.currentName())
		a.ui.Blank()
		a.ui.Printf("  执行 %s 启用代理\n", a.ui.Cyan("bray on"))
		return nil
	}

	a.ui.KeyValue("状态", a.ui.Green("运行中")+a.ui.Dim(fmt.Sprintf("  pid %d · 已运行 %s", st.PID, humanDuration(st.Uptime()))))
	a.ui.KeyValue("模式", fmt.Sprintf("%s（%s）", modeLabel(st.Mode), st.Mode))
	node := a.currentName()
	if now != "" && now != node {
		node += a.ui.Dim("  → " + now)
	}
	a.ui.KeyValue("节点", node)
	a.ui.KeyValue("监听", fmt.Sprintf("%s  %s", a.ui.Cyan(fmt.Sprintf("127.0.0.1:%d", st.Port)), a.ui.Dim("HTTP + SOCKS5")))
	a.ui.KeyValue("控制台", fmt.Sprintf("127.0.0.1:%d", st.ControllerPort))
	if coreVersion != "" {
		a.ui.KeyValue("内核", coreVersion)
	}
	a.ui.KeyValue("日志", a.paths.CoreLog)
	return nil
}

type pingResult struct {
	profile *model.Profile
	delay   int
	err     error
}

func (a *App) cmdPing(args []string) error {
	fs := newFlagSet("ping")
	all := fs.Bool("all", false, "测试全部节点")
	fs.BoolVar(all, "a", false, "测试全部节点")
	timeoutMs := fs.Int("timeout", 5000, "单节点超时（毫秒）")
	fs.IntVar(timeoutMs, "t", 5000, "单节点超时（毫秒）")
	testURL := fs.String("url", "", "测速地址")
	if err := fs.Parse(args); err != nil {
		return usagef("%v", err)
	}

	api, _, err := a.api()
	if err != nil {
		return errors.New("测速需要内核在运行：" + err.Error())
	}

	var targets []*model.Profile
	refs := fs.Args()
	switch {
	case *all || len(refs) == 0:
		for i := range a.cfg.Profiles {
			targets = append(targets, &a.cfg.Profiles[i])
		}
	default:
		for _, ref := range refs {
			p, err := a.cfg.Find(ref)
			if err != nil {
				a.ui.Warn("%v", err)
				continue
			}
			targets = append(targets, p)
		}
	}
	if len(targets) == 0 {
		return errors.New("没有可测速的节点")
	}
	if *timeoutMs <= 0 {
		*timeoutMs = 5000
	}
	url := *testURL
	if url == "" {
		url = a.cfg.Settings.TestURL
	}

	results := make([]pingResult, len(targets))
	a.ui.Println("  " + a.ui.Dim("测速中… 目标 "+url))
	sem := make(chan struct{}, 6)
	var wg sync.WaitGroup
	for i, p := range targets {
		wg.Add(1)
		go func(i int, p *model.Profile) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			d, err := api.Delay(p.Name, url, time.Duration(*timeoutMs)*time.Millisecond)
			results[i] = pingResult{profile: p, delay: d, err: err}
		}(i, p)
	}
	wg.Wait()

	fastest := 0
	var rows [][]string
	for i, r := range results {
		delayText := "-"
		status := a.ui.Green("可用")
		if r.err != nil || r.delay <= 0 {
			delayText = "-"
			status = a.ui.Red("超时")
		} else {
			delayText = fmt.Sprintf("%dms", r.delay)
			if fastest == 0 || r.delay < fastest {
				fastest = r.delay
			}
			r.profile.Delay = r.delay
			r.profile.DelayAt = time.Now()
		}
		rows = append(rows, []string{
			strconv.Itoa(i + 1),
			truncateWidth(r.profile.Name, 28),
			r.profile.Detail(),
			r.profile.Endpoint(),
			delayText,
			status,
		})
	}
	a.ui.Table([]string{"#", "名称", "协议", "地址", "延迟", "状态"}, rows)
	if err := a.cfg.Save(a.paths); err != nil {
		a.ui.Warn("保存测速结果失败：%v", err)
	}
	if fastest > 0 {
		a.ui.Success("最快节点 %dms，可用 %d/%d", fastest, countOK(results), len(results))
	} else {
		a.ui.Warn("全部节点不可用，检查订阅是否过期或网络是否可达")
	}
	return nil
}

func countOK(results []pingResult) int {
	n := 0
	for _, r := range results {
		if r.err == nil && r.delay > 0 {
			n++
		}
	}
	return n
}

func (a *App) cmdRun(args []string) error {
	for len(args) > 0 && args[0] == "--" {
		args = args[1:]
	}
	if len(args) == 0 {
		return usagef("用法：bray run <命令> [参数...]，或直接 bray <命令>")
	}
	st, err := a.ensureRunning()
	if err != nil {
		return err
	}
	bin, err := exec.LookPath(args[0])
	if err != nil {
		return fmt.Errorf("找不到命令：%s", args[0])
	}
	env := append(sysproxy.EnvPairs(st.Port),
		"BRAY=1",
		"BRAY_PROXY=http://127.0.0.1:"+strconv.Itoa(st.Port),
	)
	return runExec(bin, args, env)
}

func (a *App) cmdEnv(args []string) error {
	fs := newFlagSet("env")
	shell := fs.String("shell", "", "bash / zsh / fish / powershell")
	fs.StringVar(shell, "s", "", "bash / zsh / fish / powershell")
	if err := fs.Parse(args); err != nil {
		return usagef("%v", err)
	}
	sh := strings.ToLower(*shell)
	if sh == "" {
		sh = strings.ToLower(filepathBase(os.Getenv("SHELL")))
	}
	if sh == "" {
		sh = "bash"
	}

	port := a.cfg.Settings.Port
	if st := a.state(); st.PID > 0 && engineAlive(st.PID) {
		port = st.Port
	}

	for _, kv := range sysproxy.EnvPairs(port) {
		k, v, _ := strings.Cut(kv, "=")
		switch sh {
		case "fish":
			fmt.Printf("set -gx %s %s;\n", k, v)
		case "powershell", "pwsh":
			fmt.Printf("$env:%s = \"%s\"\n", k, v)
		default:
			fmt.Printf("export %s=%s\n", k, v)
		}
	}
	return nil
}

func filepathBase(p string) string {
	if p == "" {
		return ""
	}
	parts := strings.Split(strings.TrimRight(p, "/"), "/")
	return parts[len(parts)-1]
}
