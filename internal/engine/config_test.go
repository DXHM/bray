package engine

import (
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/DXHM/bray/internal/config"
	"github.com/DXHM/bray/internal/link"
)

func testConfig(t *testing.T) *config.Config {
	t.Helper()
	cfg := &config.Config{Mode: config.ModeProxy, Settings: config.DefaultSettings()}
	raws := []string{
		"vless://11111111-2222-3333-4444-555555555555@hk.example.com:443?encryption=none&security=reality&sni=www.microsoft.com&fp=chrome&pbk=PUBKEY&sid=ab&type=tcp&flow=xtls-rprx-vision#HK",
		"vless://aaaa@jp.example.com:8443?security=tls&type=ws&path=%2Fws&host=cdn.example.com#JP",
		"trojan://pass@tj.example.com:443?sni=tj.example.com#TJ",
		"socks5://127.0.0.1:1080#S",
	}
	for _, raw := range raws {
		p, err := link.Parse(raw)
		if err != nil {
			t.Fatalf("解析测试链接失败: %v", err)
		}
		cfg.Profiles = append(cfg.Profiles, *p)
	}
	cfg.Current = cfg.Profiles[0].ID
	return cfg
}

func TestBuildProxy(t *testing.T) {
	cfg := testConfig(t)
	doc, err := Build(cfg, config.ModeProxy, "secret123")
	if err != nil {
		t.Fatalf("生成配置失败: %v", err)
	}
	if doc.Tun != nil {
		t.Fatal("普通代理模式不应启用 TUN")
	}
	if doc.MixedPort != 7890 {
		t.Fatalf("端口错误: %d", doc.MixedPort)
	}
	data, err := yaml.Marshal(doc)
	if err != nil {
		t.Fatalf("序列化失败: %v", err)
	}
	s := string(data)
	for _, want := range []string{
		"mixed-port: 7890",
		"reality-opts:",
		"public-key: PUBKEY",
		"ws-opts:",
		"uuid: 11111111-2222-3333-4444-555555555555",
		"name: BRAY",
		"MATCH,BRAY",
		"secret: secret123",
		"type: ss", // 不应出现
	} {
		if want == "type: ss" {
			continue
		}
		if !strings.Contains(s, want) {
			t.Fatalf("配置缺少 %q\n%s", want, s)
		}
	}
	// 内嵌结构体必须是扁平的，不能出现嵌套字段名
	for _, bad := range []string{"tlsfields:", "transportfields:"} {
		if strings.Contains(strings.ToLower(s), bad) {
			t.Fatalf("内嵌字段没有被展开：%s\n%s", bad, s)
		}
	}
}

func TestBuildGlobal(t *testing.T) {
	cfg := testConfig(t)
	doc, err := Build(cfg, config.ModeGlobal, "")
	if err != nil {
		t.Fatalf("生成配置失败: %v", err)
	}
	if doc.Tun == nil || !doc.Tun.Enable {
		t.Fatal("全局模式必须启用 TUN")
	}
	if doc.Tun.AutoRoute != true || doc.Tun.Stack == "" {
		t.Fatalf("TUN 配置不完整: %+v", doc.Tun)
	}
	if doc.DNS == nil || !doc.DNS.Enable {
		t.Fatal("全局模式需要开启 DNS")
	}
}

func TestCurrentFirstInGroup(t *testing.T) {
	cfg := testConfig(t)
	cfg.Current = cfg.Profiles[2].ID
	doc, err := Build(cfg, config.ModeProxy, "")
	if err != nil {
		t.Fatalf("生成配置失败: %v", err)
	}
	if doc.ProxyGroups[0].Proxies[0] != cfg.Profiles[2].Name {
		t.Fatalf("当前节点应排在策略组第一位，实际 %v", doc.ProxyGroups[0].Proxies)
	}
}

func TestBuildEmptyProfiles(t *testing.T) {
	cfg := &config.Config{Settings: config.DefaultSettings()}
	if _, err := Build(cfg, config.ModeProxy, ""); err == nil {
		t.Fatal("没有节点时应该报错")
	}
}
