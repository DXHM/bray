package config

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/DXHM/bray/internal/model"
)

// CurrentVersion 是配置文件格式版本。
const CurrentVersion = 1

// Settings 是全局设置。
type Settings struct {
	Port           int    `yaml:"port"`                    // 本地混合代理端口（HTTP + SOCKS5）
	ControllerPort int    `yaml:"controller_port"`         // mihomo RESTful API 端口
	LogLevel       string `yaml:"log_level"`               // silent / error / warning / info / debug
	CorePath       string `yaml:"core_path,omitempty"`     // 自定义 mihomo 内核路径
	GitHubMirror   string `yaml:"github_mirror,omitempty"` // 内核下载加速前缀，例如 https://ghfast.top/
	TestURL        string `yaml:"test_url,omitempty"`      // 测速目标
}

// DefaultSettings 返回默认设置。
func DefaultSettings() Settings {
	return Settings{
		Port:           7890,
		ControllerPort: 9097,
		LogLevel:       "warning",
		TestURL:        "http://www.gstatic.com/generate_204",
	}
}

// Subscription 是一条订阅。
type Subscription struct {
	Name    string    `yaml:"name"`
	URL     string    `yaml:"url"`
	Count   int       `yaml:"count"`
	Updated time.Time `yaml:"updated"`
}

// Config 是节点库的完整内容。
type Config struct {
	Version       int             `yaml:"version"`
	Current       string          `yaml:"current,omitempty"` // 当前节点的 ID
	Mode          string          `yaml:"mode,omitempty"`    // 上次使用的模式
	Profiles      []model.Profile `yaml:"profiles"`
	Subscriptions []Subscription  `yaml:"subscriptions,omitempty"`
	Settings      Settings        `yaml:"settings"`
}

// Load 读取配置；文件不存在时返回带默认值的空配置。
func Load(p Paths) (*Config, error) {
	if err := p.EnsureDirs(); err != nil {
		return nil, err
	}
	cfg := &Config{Version: CurrentVersion, Mode: ModeProxy, Settings: DefaultSettings()}
	data, err := os.ReadFile(p.ConfigFile)
	if err != nil {
		if os.IsNotExist(err) {
			return cfg, nil
		}
		return nil, fmt.Errorf("读取 %s 失败: %w", p.ConfigFile, err)
	}
	if err := yaml.Unmarshal(data, cfg); err != nil {
		return nil, fmt.Errorf("配置文件 %s 解析失败: %w", p.ConfigFile, err)
	}
	cfg.fillDefaults()
	return cfg, nil
}

func (c *Config) fillDefaults() {
	if c.Version == 0 {
		c.Version = CurrentVersion
	}
	def := DefaultSettings()
	if c.Settings.Port <= 0 || c.Settings.Port > 65535 {
		c.Settings.Port = def.Port
	}
	if c.Settings.ControllerPort <= 0 || c.Settings.ControllerPort > 65535 {
		c.Settings.ControllerPort = def.ControllerPort
	}
	if c.Settings.LogLevel == "" {
		c.Settings.LogLevel = def.LogLevel
	}
	if c.Settings.TestURL == "" {
		c.Settings.TestURL = def.TestURL
	}
	if !ValidMode(c.Mode) {
		c.Mode = ModeProxy
	}
}

// Save 写回配置文件。
func (c *Config) Save(p Paths) error {
	c.Version = CurrentVersion
	data, err := yaml.Marshal(c)
	if err != nil {
		return err
	}
	return p.WriteFile(p.ConfigFile, data, 0o600)
}

// Len 返回节点数量。
func (c *Config) Len() int { return len(c.Profiles) }

// CurrentProfile 返回当前节点，没有则返回 nil。
func (c *Config) CurrentProfile() *model.Profile {
	if c.Current == "" {
		return nil
	}
	for i := range c.Profiles {
		if c.Profiles[i].ID == c.Current {
			return &c.Profiles[i]
		}
	}
	return nil
}

// IndexOf 返回节点序号（从 1 开始），找不到返回 0。
func (c *Config) IndexOf(id string) int {
	for i := range c.Profiles {
		if c.Profiles[i].ID == id {
			return i + 1
		}
	}
	return 0
}

// Find 按 序号 / ID / ID 前缀 / 名称 查找节点。
func (c *Config) Find(ref string) (*model.Profile, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return nil, errors.New("请指定节点：序号（bray ls 中的 #）、ID 或名称")
	}
	if n, err := strconv.Atoi(ref); err == nil {
		if n < 1 || n > len(c.Profiles) {
			return nil, fmt.Errorf("序号 %d 超出范围（当前共 %d 个节点）", n, len(c.Profiles))
		}
		return &c.Profiles[n-1], nil
	}
	for i := range c.Profiles {
		if c.Profiles[i].ID == ref || strings.EqualFold(c.Profiles[i].Name, ref) {
			return &c.Profiles[i], nil
		}
	}
	lower := strings.ToLower(ref)
	var matches []*model.Profile
	for i := range c.Profiles {
		if strings.HasPrefix(c.Profiles[i].ID, ref) || strings.Contains(strings.ToLower(c.Profiles[i].Name), lower) {
			matches = append(matches, &c.Profiles[i])
		}
	}
	switch len(matches) {
	case 0:
		return nil, fmt.Errorf("找不到节点 %q，用 bray ls 查看已有节点", ref)
	case 1:
		return matches[0], nil
	}
	var names []string
	for _, m := range matches {
		names = append(names, fmt.Sprintf("%s(%d)", m.Name, c.IndexOf(m.ID)))
	}
	return nil, fmt.Errorf("“%s” 匹配到多个节点：%s，请使用序号或更精确的名称", ref, strings.Join(names, "、"))
}

// Add 添加节点；若同一节点已存在则更新（保留名称与来源），created 表示是否新增。
func (c *Config) Add(p *model.Profile) (created bool) {
	if p.AddedAt.IsZero() {
		p.AddedAt = time.Now()
	}
	if existing := c.byID(p.ID); existing != nil {
		keep := *existing
		next := *p
		if strings.TrimSpace(next.Name) == "" {
			next.Name = keep.Name
		}
		if next.Source == "" {
			next.Source = keep.Source
		}
		next.Name = c.uniqueName(next.Name, next.ID)
		next.AddedAt = keep.AddedAt
		next.Delay = keep.Delay
		next.DelayAt = keep.DelayAt
		*existing = next
		return false
	}
	if strings.TrimSpace(p.Name) == "" {
		p.Name = fmt.Sprintf("%s-%s", p.Type, p.Server)
	}
	p.Name = model.SanitizeName(p.Name)
	p.Name = c.uniqueName(p.Name, p.ID)
	c.Profiles = append(c.Profiles, *p)
	return true
}

func (c *Config) byID(id string) *model.Profile {
	for i := range c.Profiles {
		if c.Profiles[i].ID == id {
			return &c.Profiles[i]
		}
	}
	return nil
}

// uniqueName 保证节点名称唯一，重名时追加 " #2"。
func (c *Config) uniqueName(name, selfID string) string {
	if strings.TrimSpace(name) == "" {
		name = "未命名节点"
	}
	taken := func(candidate string) bool {
		for i := range c.Profiles {
			if c.Profiles[i].ID == selfID {
				continue
			}
			if strings.EqualFold(c.Profiles[i].Name, candidate) {
				return true
			}
		}
		return false
	}
	if !taken(name) {
		return name
	}
	for i := 2; i < 1000; i++ {
		candidate := fmt.Sprintf("%s #%d", name, i)
		if !taken(candidate) {
			return candidate
		}
	}
	return fmt.Sprintf("%s #%d", name, time.Now().UnixNano()%1000)
}

// Remove 删除节点，返回被删除的节点。
func (c *Config) Remove(ref string) (*model.Profile, error) {
	p, err := c.Find(ref)
	if err != nil {
		return nil, err
	}
	removed := *p
	idx := c.IndexOf(removed.ID)
	c.Profiles = append(c.Profiles[:idx-1], c.Profiles[idx:]...)
	if c.Current == removed.ID {
		c.Current = ""
		if len(c.Profiles) > 0 {
			c.Current = c.Profiles[0].ID
		}
	}
	return &removed, nil
}

// RemoveAll 清空所有节点（保留订阅定义）。
func (c *Config) RemoveAll() int {
	n := len(c.Profiles)
	c.Profiles = nil
	c.Current = ""
	return n
}

// Rename 修改节点名称。
func (c *Config) Rename(ref, name string) (*model.Profile, error) {
	p, err := c.Find(ref)
	if err != nil {
		return nil, err
	}
	name = model.SanitizeName(name)
	if name == "" {
		return nil, errors.New("新名称不能为空")
	}
	p.Name = c.uniqueName(name, p.ID)
	return p, nil
}

// SubscriptionByName 查找订阅。
func (c *Config) SubscriptionByName(name string) (*Subscription, int) {
	for i := range c.Subscriptions {
		if strings.EqualFold(c.Subscriptions[i].Name, name) {
			return &c.Subscriptions[i], i
		}
	}
	return nil, -1
}

// PutSubscription 新增或更新订阅。
func (c *Config) PutSubscription(sub Subscription) {
	if existing, idx := c.SubscriptionByName(sub.Name); existing != nil {
		c.Subscriptions[idx] = sub
		return
	}
	c.Subscriptions = append(c.Subscriptions, sub)
}

// RemoveSubscription 删除订阅定义，并清理其关联节点。
func (c *Config) RemoveSubscription(name string) (int, bool) {
	_, idx := c.SubscriptionByName(name)
	if idx < 0 {
		return 0, false
	}
	c.Subscriptions = append(c.Subscriptions[:idx], c.Subscriptions[idx+1:]...)
	removed := 0
	kept := c.Profiles[:0]
	for _, p := range c.Profiles {
		if strings.EqualFold(p.Source, name) {
			removed++
			continue
		}
		kept = append(kept, p)
	}
	c.Profiles = kept
	if c.CurrentProfile() == nil {
		c.Current = ""
		if len(c.Profiles) > 0 {
			c.Current = c.Profiles[0].ID
		}
	}
	return removed, true
}
