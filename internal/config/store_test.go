package config_test

import (
	"path/filepath"
	"testing"

	"github.com/DXHM/bray/internal/config"
	"github.com/DXHM/bray/internal/link"
)

func testPaths(t *testing.T) config.Paths {
	t.Helper()
	dir := t.TempDir()
	p := config.Paths{
		Home:      dir,
		ConfigDir: filepath.Join(dir, "config"),
		StateDir:  filepath.Join(dir, "state"),
		CacheDir:  filepath.Join(dir, "cache"),
		BinDir:    filepath.Join(dir, "bin"),
	}
	p.ConfigFile = filepath.Join(p.ConfigDir, "profiles.yaml")
	p.StateFile = filepath.Join(p.StateDir, "state.json")
	p.SysProxyFile = filepath.Join(p.StateDir, "sysproxy.json")
	p.RuntimeDir = filepath.Join(p.StateDir, "mihomo")
	p.CoreConf = filepath.Join(p.RuntimeDir, "config.yaml")
	p.CoreLog = filepath.Join(p.RuntimeDir, "mihomo.log")
	p.LogFile = filepath.Join(p.StateDir, "bray.log")
	p.CoreFile = filepath.Join(p.BinDir, "mihomo")
	return p
}

func addNode(t *testing.T, cfg *config.Config, raw string) string {
	t.Helper()
	p, err := link.Parse(raw)
	if err != nil {
		t.Fatalf("解析失败: %v", err)
	}
	cfg.Add(p)
	return p.ID
}

func TestStoreRoundTrip(t *testing.T) {
	paths := testPaths(t)
	cfg, err := config.Load(paths)
	if err != nil {
		t.Fatalf("加载失败: %v", err)
	}
	if cfg.Settings.Port != 7890 {
		t.Fatalf("默认端口错误: %d", cfg.Settings.Port)
	}

	id1 := addNode(t, cfg, "vless://uuid1@a.example.com:443?security=tls&type=tcp#A")
	id2 := addNode(t, cfg, "trojan://pass@b.example.com:443#B")
	cfg.Current = id1
	if err := cfg.Save(paths); err != nil {
		t.Fatalf("保存失败: %v", err)
	}

	cfg2, err := config.Load(paths)
	if err != nil {
		t.Fatalf("重新加载失败: %v", err)
	}
	if len(cfg2.Profiles) != 2 {
		t.Fatalf("节点数量错误: %d", len(cfg2.Profiles))
	}
	if cfg2.Current != id1 {
		t.Fatalf("当前节点错误: %s", cfg2.Current)
	}

	// 按序号、名称、ID 前缀查找
	for _, ref := range []string{"1", "A", id1, id1[:4]} {
		p, err := cfg2.Find(ref)
		if err != nil {
			t.Fatalf("查找 %q 失败: %v", ref, err)
		}
		if p.ID != id1 {
			t.Fatalf("查找 %q 得到错误节点: %s", ref, p.Name)
		}
	}
	if _, err := cfg2.Find("9"); err == nil {
		t.Fatal("越界序号应该报错")
	}
	if _, err := cfg2.Find("不存在"); err == nil {
		t.Fatal("不存在的名称应该报错")
	}

	// 重名自动去重
	addNode(t, cfg2, "vless://uuid3@c.example.com:443?security=tls&type=tcp#A")
	if cfg2.Profiles[2].Name != "A #2" {
		t.Fatalf("重名节点应自动改名，实际 %q", cfg2.Profiles[2].Name)
	}

	// 删除当前节点后自动切换
	removed, err := cfg2.Remove(id1)
	if err != nil {
		t.Fatalf("删除失败: %v", err)
	}
	if removed.ID != id1 {
		t.Fatal("删除的节点不对")
	}
	if cfg2.Current != id2 {
		t.Fatalf("删除当前节点后应切换到剩余节点，实际 %q", cfg2.Current)
	}
	if cfg2.RemoveAll() != 2 {
		t.Fatal("RemoveAll 数量错误")
	}
}

func TestDuplicateImportUpdates(t *testing.T) {
	paths := testPaths(t)
	cfg, _ := config.Load(paths)
	raw := "vless://same@x.example.com:443?security=tls&type=tcp#X"
	addNode(t, cfg, raw)
	first := cfg.Profiles[0].Name

	p, _ := link.Parse(raw)
	if cfg.Add(p) {
		t.Fatal("重复导入不应新增节点")
	}
	if len(cfg.Profiles) != 1 {
		t.Fatalf("节点数量应保持 1，实际 %d", len(cfg.Profiles))
	}
	if cfg.Profiles[0].Name != first {
		t.Fatal("重复导入不应改动已有名称")
	}
}

func TestSubscriptionRemove(t *testing.T) {
	paths := testPaths(t)
	cfg, _ := config.Load(paths)
	p, _ := link.Parse("vless://u@sub.example.com:443?security=tls&type=tcp#S1")
	p.Source = "机场A"
	cfg.Add(p)
	cfg.PutSubscription(config.Subscription{Name: "机场A", URL: "https://example.com/sub"})

	removed, ok := cfg.RemoveSubscription("机场A")
	if !ok || removed != 1 {
		t.Fatalf("删除订阅失败: ok=%v removed=%d", ok, removed)
	}
	if len(cfg.Profiles) != 0 {
		t.Fatal("订阅节点应被一起清理")
	}
	if len(cfg.Subscriptions) != 0 {
		t.Fatal("订阅定义应被删除")
	}
}
