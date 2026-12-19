package cli

import (
	"errors"
	"fmt"
	"io"
	neturl "net/url"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/DXHM/bray/internal/config"
	"github.com/DXHM/bray/internal/engine"
	"github.com/DXHM/bray/internal/link"
	"github.com/DXHM/bray/internal/sysproxy"
)

// ---- 订阅 ----

func (a *App) cmdSub(args []string) error {
	if len(args) == 0 {
		a.ui.Println("  " + a.ui.Bold("订阅管理"))
		a.ui.Printf("    %s  添加订阅（自动导入其中所有节点）\n", a.ui.Cyan("bray sub add <url> [-n 名称]"))
		a.ui.Printf("    %s  更新订阅（默认全部）\n", a.ui.Cyan("bray sub update [名称]"))
		a.ui.Printf("    %s  列出订阅\n", a.ui.Cyan("bray sub ls"))
		a.ui.Printf("    %s  删除订阅及其节点\n", a.ui.Cyan("bray sub rm <名称>"))
		return nil
	}
	switch args[0] {
	case "add":
		return a.subAdd(args[1:])
	case "update", "up":
		return a.subUpdate(args[1:])
	case "ls", "list":
		return a.subList(args[1:])
	case "rm", "remove", "del":
		return a.subRemove(args[1:])
	}
	return usagef("用法：bray sub add|update|ls|rm ...")
}

func (a *App) subAdd(args []string) error {
	var name string
	rest := parseOpts(args, map[string]*string{"-n": &name, "--name": &name})
	if len(rest) == 0 {
		return usagef("用法：bray sub add <订阅URL> [-n 名称]")
	}
	raw := rest[0]
	body, defaultName, err := fetchURL(raw)
	if err != nil {
		return err
	}
	profs, errs := link.ParseList(string(body))
	for _, e := range errs {
		a.ui.Warn("%v", e)
	}
	if len(profs) == 0 {
		return errors.New("订阅里没有可识别的节点")
	}
	if name == "" {
		name = defaultName
	}
	if name == "" {
		name = "订阅"
	}

	added := 0
	for _, p := range profs {
		p.Source = name
		if a.cfg.Add(p) {
			added++
		}
	}
	a.cfg.PutSubscription(config.Subscription{
		Name:    name,
		URL:     raw,
		Count:   len(profs),
		Updated: time.Now(),
	})
	if a.cfg.Current == "" && len(a.cfg.Profiles) > 0 {
		a.cfg.Current = a.cfg.Profiles[0].ID
	}
	if err := a.cfg.Save(a.paths); err != nil {
		return err
	}
	a.ui.Success("订阅「%s」已添加：%d 个节点（新增 %d 个）", name, len(profs), added)
	if a.running() {
		a.reload()
	}
	return nil
}

func (a *App) subUpdate(args []string) error {
	var targets []config.Subscription
	if len(args) == 0 {
		targets = append(targets, a.cfg.Subscriptions...)
	} else {
		for _, name := range args {
			sub, _ := a.cfg.SubscriptionByName(name)
			if sub == nil {
				a.ui.Warn("找不到订阅：%s", name)
				continue
			}
			targets = append(targets, *sub)
		}
	}
	if len(targets) == 0 {
		return errors.New("没有可更新的订阅，先用 bray sub add <url> 添加")
	}

	totalAdded, totalRemoved := 0, 0
	for i := range targets {
		sub := targets[i]
		added, removed, err := a.refreshSubscription(&sub)
		if err != nil {
			a.ui.Error("更新「%s」失败：%v", sub.Name, err)
			continue
		}
		a.cfg.PutSubscription(sub)
		totalAdded += added
		totalRemoved += removed
		a.ui.Success("「%s」已更新：%d 个节点（新增 %d，移除 %d）", sub.Name, sub.Count, added, removed)
	}
	if err := a.cfg.Save(a.paths); err != nil {
		return err
	}
	if a.running() {
		a.reload()
	}
	_ = totalAdded
	_ = totalRemoved
	return nil
}

// refreshSubscription 拉取订阅并同步节点。
func (a *App) refreshSubscription(sub *config.Subscription) (added, removed int, err error) {
	body, _, err := fetchURL(sub.URL)
	if err != nil {
		return 0, 0, err
	}
	profs, errs := link.ParseList(string(body))
	for _, e := range errs {
		a.ui.Warn("%v", e)
	}
	if len(profs) == 0 {
		return 0, 0, errors.New("订阅内容为空或格式不支持")
	}
	newIDs := make(map[string]bool, len(profs))
	for _, p := range profs {
		p.Source = sub.Name
		if a.cfg.Add(p) {
			added++
		}
		newIDs[p.ID] = true
	}

	kept := a.cfg.Profiles[:0]
	for _, p := range a.cfg.Profiles {
		if strings.EqualFold(p.Source, sub.Name) && !newIDs[p.ID] {
			removed++
			continue
		}
		kept = append(kept, p)
	}
	a.cfg.Profiles = kept

	sub.Count = len(profs)
	sub.Updated = time.Now()

	if a.cfg.CurrentProfile() == nil {
		a.cfg.Current = ""
		if len(a.cfg.Profiles) > 0 {
			a.cfg.Current = a.cfg.Profiles[0].ID
		}
	}
	return added, removed, nil
}

func (a *App) subList([]string) error {
	if len(a.cfg.Subscriptions) == 0 {
		a.ui.Info("还没有订阅，执行 bray sub add <url> 添加")
		return nil
	}
	var rows [][]string
	for _, s := range a.cfg.Subscriptions {
		rows = append(rows, []string{
			truncateWidth(s.Name, 20),
			strconv.Itoa(s.Count),
			s.Updated.Format("2006-01-02 15:04"),
			truncateWidth(s.URL, 60),
		})
	}
	a.ui.Table([]string{"名称", "节点数", "更新时间", "URL"}, rows)
	return nil
}

func (a *App) subRemove(args []string) error {
	if len(args) == 0 {
		return usagef("用法：bray sub rm <名称>")
	}
	for _, name := range args {
		removed, ok := a.cfg.RemoveSubscription(name)
		if !ok {
			a.ui.Warn("找不到订阅：%s", name)
			continue
		}
		a.ui.Success("已删除订阅「%s」，同时移除 %d 个节点", name, removed)
	}
	if err := a.cfg.Save(a.paths); err != nil {
		return err
	}
	if a.running() {
		if len(a.cfg.Profiles) == 0 {
			return a.stop()
		}
		a.reload()
	}
	return nil
}

// ---- 设置 ----

func (a *App) cmdConfig(args []string) error {
	if len(args) == 0 {
		corePath := a.cfg.Settings.CorePath
		if corePath == "" {
			if v, err := a.core(); err == nil {
				corePath = v
			} else {
				corePath = "未安装（bray core install）"
			}
		}
		a.ui.Println("  " + a.ui.Bold("当前设置"))
		a.ui.KeyValue("port", strconv.Itoa(a.cfg.Settings.Port))
		a.ui.KeyValue("controller-port", strconv.Itoa(a.cfg.Settings.ControllerPort))
		a.ui.KeyValue("log-level", a.cfg.Settings.LogLevel)
		a.ui.KeyValue("core-path", corePath)
		a.ui.KeyValue("github-mirror", firstNonEmpty(a.cfg.Settings.GitHubMirror, "未设置"))
		a.ui.KeyValue("test-url", a.cfg.Settings.TestURL)
		a.ui.KeyValue("mode", a.cfg.Mode)
		a.ui.Blank()
		a.ui.Println(a.ui.Dim("  修改：bray config set port 7891"))
		a.ui.Println(a.ui.Dim("  文件：" + a.paths.ConfigFile))
		return nil
	}

	op := strings.ToLower(args[0])
	if op == "get" {
		if len(args) < 2 {
			return usagef("用法：bray config get <键>")
		}
		v, err := a.configValue(args[1])
		if err != nil {
			return err
		}
		a.ui.Println(v)
		return nil
	}
	if op == "set" {
		if len(args) < 3 {
			return usagef("用法：bray config set <键> <值>")
		}
		if err := a.setConfig(args[1], strings.Join(args[2:], " ")); err != nil {
			return err
		}
		if err := a.cfg.Save(a.paths); err != nil {
			return err
		}
		a.ui.Success("已设置 %s = %s", args[1], strings.Join(args[2:], " "))
		if a.running() {
			a.ui.Info("当前代理仍在用旧设置运行，执行 bray restart 使其生效")
		}
		return nil
	}
	// 兼容 bray config port 7891
	if len(args) >= 2 {
		if err := a.setConfig(args[0], strings.Join(args[1:], " ")); err != nil {
			return err
		}
		if err := a.cfg.Save(a.paths); err != nil {
			return err
		}
		a.ui.Success("已设置 %s = %s", args[0], strings.Join(args[1:], " "))
		return nil
	}
	v, err := a.configValue(args[0])
	if err != nil {
		return err
	}
	a.ui.Println(v)
	return nil
}

func (a *App) configValue(key string) (string, error) {
	switch strings.ToLower(key) {
	case "port", "mixed-port":
		return strconv.Itoa(a.cfg.Settings.Port), nil
	case "controller-port", "api-port":
		return strconv.Itoa(a.cfg.Settings.ControllerPort), nil
	case "log-level":
		return a.cfg.Settings.LogLevel, nil
	case "core-path":
		return firstNonEmpty(a.cfg.Settings.CorePath, "未设置"), nil
	case "github-mirror":
		return firstNonEmpty(a.cfg.Settings.GitHubMirror, "未设置"), nil
	case "test-url":
		return a.cfg.Settings.TestURL, nil
	case "mode":
		return a.cfg.Mode, nil
	}
	return "", usagef("未知设置项：%s（port / controller-port / log-level / core-path / github-mirror / test-url）", key)
}

func (a *App) setConfig(key, value string) error {
	switch strings.ToLower(key) {
	case "port", "mixed-port":
		n, err := strconv.Atoi(value)
		if err != nil || n < 1 || n > 65535 {
			return usagef("端口必须是 1-65535 的数字")
		}
		a.cfg.Settings.Port = n
	case "controller-port", "api-port":
		n, err := strconv.Atoi(value)
		if err != nil || n < 1 || n > 65535 {
			return usagef("端口必须是 1-65535 的数字")
		}
		a.cfg.Settings.ControllerPort = n
	case "log-level":
		v := strings.ToLower(value)
		switch v {
		case "silent", "error", "warning", "info", "debug":
			a.cfg.Settings.LogLevel = v
		default:
			return usagef("日志级别只能是 silent / error / warning / info / debug")
		}
	case "core-path":
		a.cfg.Settings.CorePath = value
	case "github-mirror":
		a.cfg.Settings.GitHubMirror = strings.TrimRight(value, "/")
	case "test-url":
		if !strings.HasPrefix(value, "http") {
			return usagef("测速地址必须是 http(s) URL")
		}
		a.cfg.Settings.TestURL = value
	case "mode":
		m, ok := normalizeMode(value)
		if !ok {
			return usagef("模式只能是 proxy / system / global")
		}
		a.cfg.Mode = m
	default:
		return usagef("未知设置项：%s", key)
	}
	return nil
}

// ---- 内核 ----

func (a *App) cmdCore(args []string) error {
	sub := "status"
	if len(args) > 0 {
		sub = args[0]
	}
	switch sub {
	case "install", "update", "upgrade":
		var version string
		rest := parseOpts(args[1:], map[string]*string{"-v": &version, "--version": &version})
		_ = rest
		if _, err := engine.InstallCore(a.paths, a.cfg.Settings, version, os.Stdout); err != nil {
			return err
		}
		a.ui.Success("内核已安装：%s", a.paths.CoreFile)
		if a.running() {
			a.ui.Info("执行 bray restart 让新内核生效")
		}
		return nil
	case "path":
		core, err := a.core()
		if err != nil {
			return err
		}
		a.ui.Println(core)
		return nil
	case "version":
		core, err := a.core()
		if err != nil {
			return err
		}
		a.ui.Println(engine.CoreVersion(core))
		return nil
	case "status":
		core, err := a.core()
		if err != nil {
			a.ui.Warn("%v", err)
			a.ui.Println("  执行 " + a.ui.Cyan("bray core install") + " 自动下载 mihomo 内核")
			return nil
		}
		a.ui.KeyValue("路径", core)
		a.ui.KeyValue("版本", engine.CoreVersion(core))
		return nil
	}
	return usagef("用法：bray core install|update|path|version")
}

// ---- 日志 ----

func (a *App) cmdLog(args []string) error {
	fs := newFlagSet("log")
	follow := fs.Bool("f", false, "持续输出")
	fs.BoolVar(follow, "follow", false, "持续输出")
	lines := fs.Int("n", 50, "显示最后 N 行")
	if err := fs.Parse(args); err != nil {
		return usagef("%v", err)
	}
	path := a.paths.CoreLog
	if _, err := os.Stat(path); err != nil {
		a.ui.Info("还没有内核日志（%s）", path)
		return nil
	}
	if !*follow {
		tail := tailFile(path, *lines)
		if tail == "" {
			a.ui.Info("日志为空")
			return nil
		}
		a.ui.Println(tail)
		return nil
	}
	a.ui.Println(tailFile(path, *lines))
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	if _, err := f.Seek(0, io.SeekEnd); err != nil {
		return err
	}
	buf := make([]byte, 8192)
	for {
		n, err := f.Read(buf)
		if n > 0 {
			os.Stdout.Write(buf[:n])
		}
		if err != nil {
			time.Sleep(300 * time.Millisecond)
		}
	}
}

// ---- 自检 ----

type doctorCheck struct {
	name   string
	level  int // 0 正常，1 警告，2 失败
	detail string
}

func (a *App) cmdDoctor([]string) error {
	var checks []doctorCheck
	add := func(name string, level int, detail string) {
		checks = append(checks, doctorCheck{name: name, level: level, detail: detail})
	}

	// 配置目录
	if err := a.paths.EnsureDirs(); err != nil {
		add("配置目录", 2, err.Error())
	} else {
		probe := a.paths.StateDir + "/.probe"
		if err := os.WriteFile(probe, []byte("ok"), 0o600); err != nil {
			add("配置目录", 2, "不可写："+a.paths.StateDir)
		} else {
			os.Remove(probe)
			add("配置目录", 0, a.paths.ConfigDir)
		}
	}

	// 节点
	if len(a.cfg.Profiles) == 0 {
		add("节点", 1, "还没有节点，bray import <链接>")
	} else {
		add("节点", 0, fmt.Sprintf("%d 个，当前 %s", len(a.cfg.Profiles), a.currentName()))
	}

	// 内核
	core, err := a.core()
	if err != nil {
		add("mihomo 内核", 2, err.Error())
	} else if v := engine.CoreVersion(core); v == "" {
		add("mihomo 内核", 2, core+" 无法执行（架构不匹配？）")
	} else {
		add("mihomo 内核", 0, v)
	}

	// 运行状态
	st := a.state()
	running := st.PID > 0 && engineAlive(st.PID)
	if running {
		api := engine.NewAPI(st.ControllerPort, st.Secret)
		if v, err := api.Version(); err == nil {
			add("运行状态", 0, fmt.Sprintf("运行中，pid %d，API 正常（%s）", st.PID, v))
		} else {
			add("运行状态", 1, fmt.Sprintf("进程在（pid %d），但 API 无响应", st.PID))
		}
	} else {
		add("运行状态", 1, "未运行，bray on 启用")
	}

	// 端口
	if engine.PortInUse(a.cfg.Settings.Port) {
		if running && st.Port == a.cfg.Settings.Port {
			add("代理端口", 0, fmt.Sprintf("%d 正在被 Bray 使用", a.cfg.Settings.Port))
		} else {
			add("代理端口", 2, fmt.Sprintf("%d 已被其他进程占用，bray config set port 7891", a.cfg.Settings.Port))
		}
	} else {
		add("代理端口", 0, fmt.Sprintf("%d 空闲", a.cfg.Settings.Port))
	}

	// 桌面环境
	desktop := sysproxy.Detect()
	if desktop == "unknown" || desktop == "unsupported" {
		add("桌面环境", 1, "未识别，系统代理模式可能不可用（proxy/global 不受影响）")
	} else {
		add("桌面环境", 0, desktop)
	}

	// TUN
	if st, err := os.Stat("/dev/net/tun"); err == nil && !st.IsDir() {
		add("TUN 设备", 0, "/dev/net/tun 可用")
	} else {
		add("TUN 设备", 1, "未找到 /dev/net/tun，全局模式不可用（容器需 --device /dev/net/tun）")
	}

	// 权限
	if config.IsRoot() {
		add("权限", 0, "root（可启动全局模式）")
	} else {
		add("权限", 0, "普通用户（全局模式需 sudo）")
	}

	// systemd
	if st, err := os.Stat("/run/systemd/system"); err == nil && st.IsDir() {
		add("systemd", 0, "可用（bray service install）")
	} else {
		add("systemd", 1, "未检测到 systemd，无法配置开机自启")
	}

	a.ui.Println("  " + a.ui.Bold("环境自检"))
	a.ui.Blank()
	problems := 0
	for _, c := range checks {
		mark := a.ui.Green("✓")
		if c.level == 1 {
			mark = a.ui.Yellow("!")
			problems++
		} else if c.level == 2 {
			mark = a.ui.Red("✗")
			problems++
		}
		a.ui.Printf("  %s %s %s\n", mark, padRight(c.name, 14), a.ui.Dim(c.detail))
	}
	a.ui.Blank()
	if problems == 0 {
		a.ui.Success("一切正常")
	} else {
		a.ui.Warn("发现 %d 个待处理项", problems)
	}
	return nil
}

// ---- systemd ----

const serviceTemplate = `[Unit]
Description=Bray 全局代理 (mihomo TUN)
Documentation=https://github.com/DXHM/bray
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
Environment=BRAY_HOME=%s
ExecStart=%s on -f -m global
ExecStop=%s off
Restart=on-failure
RestartSec=3
LimitNOFILE=1048576

[Install]
WantedBy=multi-user.target
`

const servicePath = "/etc/systemd/system/bray.service"

func (a *App) cmdService(args []string) error {
	sub := "status"
	if len(args) > 0 {
		sub = args[0]
	}
	switch sub {
	case "install":
		if !config.IsRoot() {
			return errors.New("请用 sudo 执行：sudo bray service install")
		}
		exe, err := os.Executable()
		if err != nil {
			return err
		}
		unit := fmt.Sprintf(serviceTemplate, a.paths.Home, exe, exe)
		if err := os.WriteFile(servicePath, []byte(unit), 0o644); err != nil {
			return err
		}
		_ = exec.Command("systemctl", "daemon-reload").Run()
		a.ui.Success("已写入 %s", servicePath)
		a.ui.Println("  启用并开机自启：")
		a.ui.Println("    " + a.ui.Cyan("sudo systemctl enable --now bray"))
		a.ui.Println("  查看状态：")
		a.ui.Println("    " + a.ui.Cyan("systemctl status bray"))
		return nil
	case "remove", "uninstall":
		if !config.IsRoot() {
			return errors.New("请用 sudo 执行：sudo bray service remove")
		}
		_ = exec.Command("systemctl", "disable", "--now", "bray").Run()
		if err := os.Remove(servicePath); err != nil && !os.IsNotExist(err) {
			return err
		}
		_ = exec.Command("systemctl", "daemon-reload").Run()
		a.ui.Success("已移除 systemd 服务")
		return nil
	case "status":
		if _, err := os.Stat(servicePath); err != nil {
			a.ui.Info("尚未安装 systemd 服务，执行 sudo bray service install")
			return nil
		}
		a.ui.KeyValue("单元文件", servicePath)
		for _, cmd := range [][]string{
			{"is-enabled", "bray"},
			{"is-active", "bray"},
		} {
			out, err := exec.Command("systemctl", cmd...).Output()
			value := strings.TrimSpace(string(out))
			if err != nil && value == "" {
				value = "unknown"
			}
			a.ui.KeyValue(cmd[0], value)
		}
		return nil
	}
	return usagef("用法：bray service install|remove|status")
}

// ---- 补全 ----

const bashCompletion = `# bash: eval "$(bray completions bash)" 或放入 /etc/bash_completion.d/bray
_bray_completions() {
  local cur="${COMP_WORDS[COMP_CWORD]}"
  local cmds="import ls use show export rename rm ping mode on off restart status run env sub config core log doctor service completions version help"
  if [ "$COMP_CWORD" -eq 1 ]; then
    COMPREPLY=( $(compgen -W "$cmds" -- "$cur") )
    return
  fi
  case "${COMP_WORDS[1]}" in
    sub) COMPREPLY=( $(compgen -W "add update ls rm" -- "$cur") ) ;;
    core) COMPREPLY=( $(compgen -W "install update path version status" -- "$cur") ) ;;
    service) COMPREPLY=( $(compgen -W "install remove status" -- "$cur") ) ;;
    config) COMPREPLY=( $(compgen -W "get set port controller-port log-level core-path github-mirror test-url" -- "$cur") ) ;;
  esac
}
complete -F _bray_completions bray
`

const zshCompletion = `#compdef bray
# zsh: 放入 $fpath 目录，文件名 _bray
_bray() {
  local -a cmds
  cmds=(import ls use show export rename rm ping mode on off restart status run env sub config core log doctor service completions version help)
  if (( CURRENT == 2 )); then
    compadd -a cmds
    return
  fi
  case $words[2] in
    sub) compadd add update ls rm ;;
    core) compadd install update path version status ;;
    service) compadd install remove status ;;
    config) compadd get set port controller-port log-level core-path github-mirror test-url ;;
  esac
}
_bray "$@"
`

const fishCompletion = `# fish: bray completions fish | source
complete -c bray -f -n '__fish_use_subcommand' -a 'import ls use show export rename rm ping mode on off restart status run env sub config core log doctor service completions version help'
complete -c bray -f -n '__fish_seen_subcommand_from sub' -a 'add update ls rm'
complete -c bray -f -n '__fish_seen_subcommand_from core' -a 'install update path version status'
complete -c bray -f -n '__fish_seen_subcommand_from service' -a 'install remove status'
`

func (a *App) cmdCompletions(args []string) error {
	if len(args) == 0 {
		return usagef("用法：bray completions bash|zsh|fish")
	}
	switch args[0] {
	case "bash":
		fmt.Print(bashCompletion)
	case "zsh":
		fmt.Print(zshCompletion)
	case "fish":
		fmt.Print(fishCompletion)
	default:
		return usagef("不支持的 shell：%s", args[0])
	}
	return nil
}

func (a *App) cmdVersion([]string) error {
	a.printVersion()
	return nil
}

// hostOf 提取 URL 主机名，用于订阅默认命名。
func hostOf(raw string) string {
	if u, err := neturl.Parse(raw); err == nil && u.Hostname() != "" {
		return u.Hostname()
	}
	return ""
}
