package cli

import (
	"errors"
	"fmt"
	"runtime"
	"strings"

	"github.com/DXHM/bray/internal/config"
)

// 构建信息，由 -ldflags 注入。
var (
	Version   = "0.1.1"
	Commit    = "none"
	BuildDate = "unknown"
)

// App 是命令行的上下文。
type App struct {
	paths config.Paths
	cfg   *config.Config
	ui    *UI
}

type command struct {
	name    string
	aliases []string
	summary string
	usage   string
	run     func(*App, []string) error
}

// usageError 表示用法错误（退出码 2）。
type usageError struct{ msg string }

func (e usageError) Error() string { return e.msg }

func usagef(format string, args ...any) error {
	return usageError{msg: fmt.Sprintf(format, args...)}
}

func allCommands() []command {
	return []command{
		{name: "import", aliases: []string{"i", "add"}, summary: "导入节点 / 订阅链接", usage: "bray import <链接|文件|订阅URL> [--name 名称] [--source 来源]", run: (*App).cmdImport},
		{name: "ls", aliases: []string{"list"}, summary: "列出所有节点", usage: "bray ls [--json]", run: (*App).cmdList},
		{name: "use", aliases: []string{"switch", "select"}, summary: "切换当前节点", usage: "bray use <序号|名称|ID>", run: (*App).cmdUse},
		{name: "show", aliases: []string{"info"}, summary: "查看节点详情", usage: "bray show <序号|名称|ID>", run: (*App).cmdShow},
		{name: "export", aliases: []string{"link"}, summary: "导出分享链接", usage: "bray export <序号|名称|ID>", run: (*App).cmdExport},
		{name: "rename", aliases: []string{"mv"}, summary: "重命名节点", usage: "bray rename <序号|名称|ID> <新名称>", run: (*App).cmdRename},
		{name: "rm", aliases: []string{"remove", "del", "delete"}, summary: "删除节点", usage: "bray rm <序号|名称|ID>... | bray rm --all", run: (*App).cmdRemove},
		{name: "ping", aliases: []string{"test"}, summary: "测速", usage: "bray ping [-a] [序号|名称...] [-t 5000]", run: (*App).cmdPing},

		{name: "mode", aliases: []string{"m"}, summary: "查看/设置代理模式", usage: "bray mode [proxy|system|global]", run: (*App).cmdMode},
		{name: "on", aliases: []string{"up", "start", "enable"}, summary: "启用代理", usage: "bray on [-m proxy|system|global] [-f]", run: (*App).cmdOn},
		{name: "off", aliases: []string{"down", "stop", "disable"}, summary: "关闭代理", usage: "bray off", run: (*App).cmdOff},
		{name: "restart", aliases: []string{"reload"}, summary: "重启代理", usage: "bray restart", run: (*App).cmdRestart},
		{name: "status", aliases: []string{"st"}, summary: "查看运行状态", usage: "bray status [--json]", run: (*App).cmdStatus},

		{name: "run", aliases: []string{"exec"}, summary: "通过代理运行命令", usage: "bray run <命令> [参数...]", run: (*App).cmdRun},
		{name: "env", aliases: []string{}, summary: "输出代理环境变量", usage: "bray env [--shell bash|zsh|fish|powershell]", run: (*App).cmdEnv},

		{name: "sub", aliases: []string{"subscription"}, summary: "订阅管理", usage: "bray sub add|update|ls|rm ...", run: (*App).cmdSub},

		{name: "config", aliases: []string{"cfg"}, summary: "查看/修改设置", usage: "bray config [get|set] [键] [值]", run: (*App).cmdConfig},
		{name: "core", aliases: []string{}, summary: "管理 mihomo 内核", usage: "bray core install|update|path|version", run: (*App).cmdCore},
		{name: "log", aliases: []string{"logs"}, summary: "查看内核日志", usage: "bray log [-f] [-n 100]", run: (*App).cmdLog},
		{name: "doctor", aliases: []string{"check"}, summary: "环境自检", usage: "bray doctor", run: (*App).cmdDoctor},
		{name: "service", aliases: []string{}, summary: "systemd 开机自启（全局模式）", usage: "bray service install|remove|status", run: (*App).cmdService},
		{name: "completions", aliases: []string{}, summary: "生成 shell 补全脚本", usage: "bray completions bash|zsh|fish", run: (*App).cmdCompletions},
		{name: "version", aliases: []string{}, summary: "版本信息", usage: "bray version", run: (*App).cmdVersion},
	}
}

func lookup(name string) *command {
	cmds := allCommands()
	for i := range cmds {
		if cmds[i].name == name {
			return &cmds[i]
		}
		for _, a := range cmds[i].aliases {
			if a == name {
				return &cmds[i]
			}
		}
	}
	return nil
}

// Run 是 CLI 入口，返回进程退出码。
func Run(args []string) int {
	ui := NewUI()
	a := &App{ui: ui}

	i := 0
loop:
	for i < len(args) {
		switch args[i] {
		case "-h", "--help":
			printHelp(ui, "")
			return 0
		case "-j", "--json":
			ui.JSON = true
		case "-q", "--quiet":
			ui.Quiet = true
		case "-v", "--verbose":
			ui.Verbose = true
		default:
			break loop
		}
		i++
	}
	args = args[i:]

	if len(args) == 0 {
		if err := a.bootstrap(); err != nil {
			ui.Error("%v", err)
			return 1
		}
		return report(a, a.cmdOverview(nil))
	}

	switch args[0] {
	case "help", "--help", "-h":
		printHelp(ui, strings.Join(args[1:], " "))
		return 0
	case "version", "--version", "-V":
		a.printVersion()
		return 0
	}

	cmd := lookup(args[0])
	if cmd == nil {
		if strings.HasPrefix(args[0], "-") {
			ui.Error("未知参数：%s（用 bray help 查看用法）", args[0])
			return 2
		}
		// bray <命令> 直接透传，等价于 bray run <命令>
		if err := a.bootstrap(); err != nil {
			ui.Error("%v", err)
			return 1
		}
		return report(a, a.cmdRun(args))
	}

	if err := a.bootstrap(); err != nil {
		ui.Error("%v", err)
		return 1
	}
	return report(a, cmd.run(a, args[1:]))
}

func report(a *App, err error) int {
	if err == nil {
		return 0
	}
	var ue usageError
	if errors.As(err, &ue) {
		a.ui.Error("%s", ue.msg)
		return 2
	}
	a.ui.Error("%v", err)
	return 1
}

func (a *App) printVersion() {
	a.ui.Printf("%s %s\n", a.ui.Bold("bray"), Version)
	a.ui.KeyValue("commit", Commit)
	a.ui.KeyValue("built", BuildDate)
	a.ui.KeyValue("go", runtime.Version())
	a.ui.KeyValue("platform", runtime.GOOS+"/"+runtime.GOARCH)
}

const logo = `  ██████╗ ██████╗  █████╗ ██╗   ██╗
  ██╔══██╗██╔══██╗██╔══██╗╚██╗ ██╔╝
  ██████╔╝██████╔╝███████║ ╚████╔╝
  ██╔══██╗██╔══██╗██╔══██║  ╚██╔╝
  ██████╔╝██║  ██║██║  ██║   ██║
  ╚═════╝ ╚═╝  ╚═╝╚═╝  ╚═╝   ╚═╝`

func (a *App) cmdOverview([]string) error {
	u := a.ui
	u.Println(u.Cyan(logo))
	u.Printf("  %s %s\n", u.Bold("Bray"), u.Dim("v"+Version+" · Linux 下的轻量代理命令行管理器"))
	u.Blank()

	st := a.state()
	running := st.PID > 0 && engineAlive(st.PID)

	mode := a.cfg.Mode
	if mode == "" {
		mode = config.ModeProxy
	}
	current := "未选择"
	if p := a.cfg.CurrentProfile(); p != nil {
		current = fmt.Sprintf("%s（%s）", p.Name, p.Detail())
	}
	stateText := u.Red("未运行")
	if running {
		stateText = u.Green("运行中") + u.Dim(fmt.Sprintf("  pid %d · %s", st.PID, humanDuration(st.Uptime())))
	}
	u.KeyValue("模式", modeLabel(mode)+u.Dim("  "+modeHint(mode)))
	u.KeyValue("状态", stateText)
	u.KeyValue("节点", fmt.Sprintf("%s  %s", current, u.Dim(fmt.Sprintf("共 %d 个", len(a.cfg.Profiles)))))
	if running {
		u.KeyValue("监听", fmt.Sprintf("%s  %s", u.Cyan(fmt.Sprintf("127.0.0.1:%d", st.Port)), u.Dim("HTTP + SOCKS5")))
	}
	u.Blank()

	if len(a.cfg.Profiles) == 0 {
		u.Println("  " + u.Bold("开始使用"))
		u.Printf("    %s  导入一条分享链接\n", u.Cyan(`bray import "vless://..."`))
		u.Printf("    %s  启用代理并测试\n", u.Cyan("bray on && bray ping"))
		u.Printf("    %s  通过代理运行任意命令\n", u.Cyan("bray curl -I https://www.google.com"))
		return nil
	}
	if !running {
		u.Printf("  执行 %s 启用代理，或 %s 查看帮助\n", u.Cyan("bray on"), u.Cyan("bray help"))
	} else {
		u.Printf("  执行 %s 列出节点，%s 切换，%s 关闭\n", u.Cyan("bray ls"), u.Cyan("bray use <序号>"), u.Cyan("bray off"))
	}
	return nil
}

func printHelp(u *UI, topic string) {
	if topic != "" {
		if cmd := lookup(topic); cmd != nil {
			u.Printf("%s  —  %s\n\n", u.Bold("bray "+cmd.name), cmd.summary)
			u.Printf("用法：%s\n", cmd.usage)
			return
		}
	}
	b := u.Bold
	c := u.Cyan
	line := func(cmd, desc string) {
		u.Printf("  %s %s\n", padRight(c(cmd), 30), desc)
	}

	u.Printf("%s — Linux 下的轻量代理命令行管理器\n\n", b("Bray"))
	u.Println(b("用法"))
	u.Println("  bray <命令> [参数...]")
	u.Println("  bray <程序> [参数...]       省略 run，自动通过代理执行")
	u.Blank()

	u.Println(b("节点管理"))
	line("import <链接|文件|URL>", "导入 vless/vmess/ss/ssr/trojan/socks 链接")
	line("ls", "列出全部节点（* 表示当前节点）")
	line("use <序号|名称>", "切换当前节点（运行中也即时生效）")
	line("show <序号|名称>", "查看节点完整参数")
	line("export <序号|名称>", "导出为分享链接")
	line("rename <序号> <新名称>", "重命名节点")
	line("rm <序号...>", "删除节点，--all 清空")
	line("ping [-a]", "通过内核测速并记录延迟")
	u.Blank()

	u.Println(b("代理控制"))
	line("mode [proxy|system|global]", "查看或切换代理模式")
	line("on [-m 模式]", "启动内核并启用代理")
	line("off", "关闭代理并还原系统设置")
	line("restart", "重启内核")
	line("status", "查看模式、进程、端口、节点")
	u.Blank()

	u.Println(b("订阅"))
	line("sub add <url> [-n 名称]", "添加订阅")
	line("sub update [名称]", "更新订阅节点（默认全部）")
	line("sub ls", "列出订阅")
	line("sub rm <名称>", "删除订阅及其节点")
	u.Blank()

	u.Println(b("使用代理"))
	line("run <命令> [参数...]", "通过代理运行其他程序")
	line("bray <命令> [参数...]", "同上（省略 run）")
	line("env [--shell sh|fish]", "输出可直接 eval 的环境变量")
	u.Blank()

	u.Println(b("其他"))
	line("config [set 键 值]", "端口、日志级别、内核路径、GitHub 加速")
	line("core [install|update]", "下载 / 更新 mihomo 内核")
	line("log [-f]", "查看内核日志")
	line("doctor", "环境自检")
	line("service install", "配置 systemd 开机自启（全局模式）")
	line("version", "版本信息")
	u.Blank()

	u.Println(b("示例"))
	u.Printf("  %s\n", c(`bray import "vless://uuid@hk.example.com:443?security=reality&pbk=...#HK-01"`))
	u.Printf("  %s\n", c(`bray import ./nodes.txt && bray use 1 && bray on`))
	u.Printf("  %s\n", c(`sudo bray on -m global          # 全局 TUN 模式`))
	u.Printf("  %s\n", c(`bray curl -I https://www.google.com`))
	u.Printf("  %s\n", c(`eval "$(bray env)"              # 当前 shell 长期生效`))
	u.Blank()
	u.Printf("  三种模式：%s  本地代理，按需 bray run / eval env；%s 额外写入系统代理；%s TUN 接管全部流量（root）。\n",
		c("proxy"), c("system"), c("global"))
}

func modeLabel(mode string) string {
	switch mode {
	case config.ModeProxy:
		return "普通代理"
	case config.ModeSystem:
		return "系统代理"
	case config.ModeGlobal:
		return "全局代理"
	}
	return mode
}

func modeHint(mode string) string {
	switch mode {
	case config.ModeProxy:
		return "bray run / bray env"
	case config.ModeSystem:
		return "桌面环境 + 会话环境变量"
	case config.ModeGlobal:
		return "TUN 接管全部流量，需要 root"
	}
	return ""
}
