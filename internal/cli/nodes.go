package cli

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/DXHM/bray/internal/engine"
	"github.com/DXHM/bray/internal/link"
	"github.com/DXHM/bray/internal/model"
)

func newFlagSet(name string) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	return fs
}

func (a *App) cmdImport(args []string) error {
	var name, source string
	rest := parseOpts(args, map[string]*string{
		"-n": &name, "--name": &name,
		"-s": &source, "--source": &source,
	})
	if len(rest) == 0 {
		return usagef("用法：bray import <分享链接|文件|订阅URL> [--name 名称]")
	}

	text, src, err := readInput(rest[0])
	if err != nil {
		return err
	}
	profs, errs := link.ParseList(text)
	for _, e := range errs {
		a.ui.Warn("%v", e)
	}
	if len(profs) == 0 {
		return errors.New("没有解析出任何节点，请检查链接是否完整")
	}
	if source != "" {
		src = source
	}
	if strings.TrimSpace(src) == "" {
		src = "手动"
	}

	added, updated := 0, 0
	for _, p := range profs {
		if name != "" && len(profs) == 1 {
			p.Name = name
		}
		p.Source = src
		if a.cfg.Add(p) {
			added++
		} else {
			updated++
		}
	}
	if a.cfg.Current == "" && len(a.cfg.Profiles) > 0 {
		a.cfg.Current = a.cfg.Profiles[0].ID
	}
	if err := a.cfg.Save(a.paths); err != nil {
		return err
	}

	var rows [][]string
	for i, p := range profs {
		rows = append(rows, []string{
			strconv.Itoa(i + 1),
			truncateWidth(p.Name, 30),
			p.Detail(),
			p.Endpoint(),
		})
	}
	a.ui.Table([]string{"#", "名称", "协议", "地址"}, rows)
	a.ui.Success("导入完成：新增 %d 个，更新 %d 个，当前共 %d 个节点", added, updated, len(a.cfg.Profiles))

	if a.running() {
		a.reload()
	}
	return nil
}

func (a *App) cmdList(args []string) error {
	fs := newFlagSet("ls")
	asJSON := fs.Bool("json", false, "以 JSON 输出")
	fs.BoolVar(asJSON, "j", false, "以 JSON 输出")
	if err := fs.Parse(args); err != nil {
		return usagef("%v", err)
	}

	if len(a.cfg.Profiles) == 0 {
		a.ui.Info("还没有节点，执行 bray import <分享链接> 导入")
		return nil
	}

	if *asJSON || a.ui.JSON {
		type item struct {
			Index   int           `json:"index"`
			Current bool          `json:"current"`
			Profile model.Profile `json:"profile"`
		}
		out := struct {
			Mode     string `json:"mode"`
			Current  string `json:"current"`
			Profiles []item `json:"profiles"`
		}{Mode: a.cfg.Mode, Current: a.cfg.Current}
		for i := range a.cfg.Profiles {
			p := a.cfg.Profiles[i]
			out.Profiles = append(out.Profiles, item{Index: i + 1, Current: p.ID == a.cfg.Current, Profile: p})
		}
		data, err := json.MarshalIndent(out, "", "  ")
		if err != nil {
			return err
		}
		a.ui.Println(string(data))
		return nil
	}

	var rows [][]string
	for i := range a.cfg.Profiles {
		p := &a.cfg.Profiles[i]
		marker := " "
		if p.ID == a.cfg.Current {
			marker = a.ui.Green("*")
		}
		rows = append(rows, []string{
			marker,
			strconv.Itoa(i + 1),
			truncateWidth(p.Name, 30),
			p.Detail(),
			p.TransportLabel(),
			p.Endpoint(),
			p.Latency(),
			truncateWidth(firstNonEmpty(p.Source, "手动"), 14),
		})
	}
	a.ui.Table([]string{"", "#", "名称", "协议", "传输", "地址", "延迟", "来源"}, rows)
	a.ui.Println(a.ui.Dim(fmt.Sprintf("  共 %d 个节点 · 当前：%s", len(a.cfg.Profiles), a.currentName())))
	return nil
}

func (a *App) currentName() string {
	if p := a.cfg.CurrentProfile(); p != nil {
		return p.Name
	}
	return "未选择"
}

func (a *App) cmdUse(args []string) error {
	if len(args) != 1 {
		return usagef("用法：bray use <序号|名称|ID>")
	}
	p, err := a.cfg.Find(args[0])
	if err != nil {
		return err
	}
	a.cfg.Current = p.ID
	if err := a.cfg.Save(a.paths); err != nil {
		return err
	}
	if st := a.state(); st.PID > 0 && engineAlive(st.PID) {
		api := engine.NewAPI(st.ControllerPort, st.Secret)
		if err := api.Select(engine.GroupName, p.Name); err != nil {
			a.ui.Warn("内核切换失败：%v（执行 bray restart 可强制生效）", err)
		}
		st.CurrentID = p.ID
		_ = a.paths.SaveState(st)
	}
	a.ui.Success("已切换当前节点：%s（%s · %s）", p.Name, p.Detail(), p.Endpoint())
	return nil
}

func (a *App) cmdShow(args []string) error {
	if len(args) != 1 {
		return usagef("用法：bray show <序号|名称|ID>")
	}
	p, err := a.cfg.Find(args[0])
	if err != nil {
		return err
	}
	idx := a.cfg.IndexOf(p.ID)
	title := fmt.Sprintf("#%d  %s", idx, p.Name)
	if p.ID == a.cfg.Current {
		title += a.ui.Green("  ← 当前")
	}
	a.ui.Println("  " + a.ui.Bold(title))
	a.ui.KeyValue("协议", p.Detail())
	a.ui.KeyValue("地址", p.Endpoint())
	a.ui.KeyValue("传输", p.TransportLabel())
	if p.TLS.Enabled {
		a.ui.KeyValue("安全", p.SecurityLabel())
	}
	if p.UUID != "" {
		a.ui.KeyValue("UUID", p.UUID)
	}
	if p.Password != "" {
		a.ui.KeyValue("密码", p.Password)
	}
	if p.Username != "" {
		a.ui.KeyValue("账号", p.Username)
	}
	if p.Cipher != "" {
		a.ui.KeyValue("加密", p.Cipher)
	}
	if p.Flow != "" {
		a.ui.KeyValue("流控", p.Flow)
	}
	if p.AlterID > 0 {
		a.ui.KeyValue("alterId", strconv.Itoa(p.AlterID))
	}
	if p.TLS.ServerName != "" {
		a.ui.KeyValue("SNI", p.TLS.ServerName)
	}
	if p.TLS.Reality != nil {
		a.ui.KeyValue("公钥", p.TLS.Reality.PublicKey)
		a.ui.KeyValue("shortId", p.TLS.Reality.ShortID)
	}
	if p.TLS.Fingerprint != "" {
		a.ui.KeyValue("指纹", p.TLS.Fingerprint)
	}
	if len(p.TLS.ALPN) > 0 {
		a.ui.KeyValue("ALPN", strings.Join(p.TLS.ALPN, ","))
	}
	if p.Transport.Path != "" {
		a.ui.KeyValue("路径", p.Transport.Path)
	}
	if p.Transport.Host != "" {
		a.ui.KeyValue("Host", p.Transport.Host)
	}
	if p.Transport.ServiceName != "" {
		a.ui.KeyValue("serviceName", p.Transport.ServiceName)
	}
	if p.Plugin != nil {
		a.ui.KeyValue("插件", p.Plugin.Name)
	}
	if p.Type == model.ProtoSSR {
		a.ui.KeyValue("protocol", p.SSRProtocol)
		a.ui.KeyValue("obfs", p.SSRObfs)
	}
	a.ui.KeyValue("来源", firstNonEmpty(p.Source, "手动"))
	a.ui.KeyValue("添加", p.AddedAt.Format("2006-01-02 15:04:05"))
	if p.Delay > 0 {
		a.ui.KeyValue("延迟", fmt.Sprintf("%s（%s）", p.Latency(), p.DelayAt.Format("15:04:05")))
	}
	a.ui.Blank()
	a.ui.Println("  " + a.ui.Dim("分享链接"))
	a.ui.Println("  " + link.Encode(p))
	return nil
}

func (a *App) cmdExport(args []string) error {
	if len(args) != 1 {
		return usagef("用法：bray export <序号|名称|ID>")
	}
	p, err := a.cfg.Find(args[0])
	if err != nil {
		return err
	}
	l := link.Encode(p)
	if l == "" {
		return fmt.Errorf("协议 %s 不支持导出链接", p.Type)
	}
	a.ui.Println(l)
	return nil
}

func (a *App) cmdRename(args []string) error {
	if len(args) != 2 {
		return usagef("用法：bray rename <序号|名称|ID> <新名称>")
	}
	p, err := a.cfg.Rename(args[0], args[1])
	if err != nil {
		return err
	}
	if err := a.cfg.Save(a.paths); err != nil {
		return err
	}
	if a.running() {
		if api, st, err := a.api(); err == nil {
			_ = api.Select(engine.GroupName, p.Name)
			_ = st
		}
		a.reload()
	}
	a.ui.Success("已重命名为：%s", p.Name)
	return nil
}

func (a *App) cmdRemove(args []string) error {
	fs := newFlagSet("rm")
	all := fs.Bool("all", false, "删除全部节点")
	fs.BoolVar(all, "a", false, "删除全部节点")
	if err := fs.Parse(args); err != nil {
		return usagef("%v", err)
	}
	refs := fs.Args()

	if *all {
		n := a.cfg.RemoveAll()
		if err := a.cfg.Save(a.paths); err != nil {
			return err
		}
		a.ui.Success("已删除全部 %d 个节点", n)
		if a.running() {
			a.ui.Warn("没有可用节点，代理已停止")
			return a.stop()
		}
		return nil
	}
	if len(refs) == 0 {
		return usagef("用法：bray rm <序号|名称|ID>... 或 bray rm --all")
	}
	var names []string
	for _, ref := range refs {
		p, err := a.cfg.Remove(ref)
		if err != nil {
			a.ui.Warn("%v", err)
			continue
		}
		names = append(names, p.Name)
	}
	if len(names) == 0 {
		return errors.New("没有删除任何节点")
	}
	if err := a.cfg.Save(a.paths); err != nil {
		return err
	}
	a.ui.Success("已删除：%s", strings.Join(names, "、"))
	if a.running() {
		if len(a.cfg.Profiles) == 0 {
			a.ui.Warn("没有可用节点，代理已停止")
			return a.stop()
		}
		a.reload()
	}
	return nil
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

// parseOpts 解析 "-n 名称" / "--name=名称" 形式的可选参数，返回其余位置参数。
// 与 flag 包不同，它允许选项出现在位置参数之后。
func parseOpts(args []string, opts map[string]*string) []string {
	var rest []string
	for i := 0; i < len(args); i++ {
		arg := args[i]
		matched := false
		for key, target := range opts {
			if arg == key {
				if i+1 < len(args) {
					*target = args[i+1]
					i++
				}
				matched = true
				break
			}
			if strings.HasPrefix(arg, key+"=") {
				*target = strings.TrimPrefix(arg, key+"=")
				matched = true
				break
			}
		}
		if !matched {
			rest = append(rest, arg)
		}
	}
	return rest
}
