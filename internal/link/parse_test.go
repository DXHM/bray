package link

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"testing"
)

func b64(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }

func TestParseVLESSReality(t *testing.T) {
	raw := "vless://11111111-2222-3333-4444-555555555555@hk.example.com:443" +
		"?encryption=none&security=reality&sni=www.microsoft.com&fp=chrome" +
		"&pbk=UqLZq4m1n7pXvJ0c8sT2wY6bR5aD3fG9hK1lM2nO3pQ&sid=1a2b" +
		"&type=tcp&flow=xtls-rprx-vision#HK-Reality"

	p, err := Parse(raw)
	if err != nil {
		t.Fatalf("解析失败: %v", err)
	}
	if p.Type != "vless" || p.Server != "hk.example.com" || p.Port != 443 {
		t.Fatalf("基础字段错误: %+v", p)
	}
	if p.UUID != "11111111-2222-3333-4444-555555555555" {
		t.Fatalf("UUID 错误: %s", p.UUID)
	}
	if p.Name != "HK-Reality" {
		t.Fatalf("名称错误: %s", p.Name)
	}
	if p.TLS.Reality == nil || p.TLS.Reality.PublicKey == "" || p.TLS.Reality.ShortID != "1a2b" {
		t.Fatalf("reality 参数错误: %+v", p.TLS)
	}
	if p.TLS.ServerName != "www.microsoft.com" || p.TLS.Fingerprint != "chrome" {
		t.Fatalf("tls 参数错误: %+v", p.TLS)
	}
	if p.Flow != "xtls-rprx-vision" {
		t.Fatalf("flow 错误: %s", p.Flow)
	}
	if p.ID == "" || len(p.ID) != 8 {
		t.Fatalf("ID 生成错误: %q", p.ID)
	}
}

func TestParseVLESSWebSocket(t *testing.T) {
	raw := "vless://aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee@jp.example.com:8443" +
		"?encryption=none&security=tls&sni=jp.example.com&type=ws" +
		"&path=%2Fws%3Fed%3D2048&host=cdn.example.com&alpn=h2,http/1.1#JP-WS"

	p, err := Parse(raw)
	if err != nil {
		t.Fatalf("解析失败: %v", err)
	}
	if p.Transport.Network != "ws" {
		t.Fatalf("network 错误: %s", p.Transport.Network)
	}
	if p.Transport.Path != "/ws?ed=2048" {
		t.Fatalf("path 错误: %s", p.Transport.Path)
	}
	if p.Transport.Host != "cdn.example.com" {
		t.Fatalf("host 错误: %s", p.Transport.Host)
	}
	if len(p.TLS.ALPN) != 2 {
		t.Fatalf("alpn 错误: %v", p.TLS.ALPN)
	}
}

func TestParseVMess(t *testing.T) {
	payload := map[string]string{
		"v": "2", "ps": "SG-VMess", "add": "sg.example.com", "port": "443",
		"id": "8f7e6d5c-4b3a-2918-0706-050403020100", "aid": "0", "scy": "auto",
		"net": "ws", "type": "none", "host": "sg.example.com", "path": "/ray",
		"tls": "tls", "sni": "sg.example.com",
	}
	data, _ := json.Marshal(payload)
	raw := "vmess://" + b64(string(data))

	p, err := Parse(raw)
	if err != nil {
		t.Fatalf("解析失败: %v", err)
	}
	if p.Type != "vmess" || p.Server != "sg.example.com" || p.Port != 443 {
		t.Fatalf("基础字段错误: %+v", p)
	}
	if p.Name != "SG-VMess" || p.Cipher != "auto" {
		t.Fatalf("名称/加密错误: %s %s", p.Name, p.Cipher)
	}
	if p.Transport.Network != "ws" || p.Transport.Path != "/ray" {
		t.Fatalf("传输错误: %+v", p.Transport)
	}
	if !p.TLS.Enabled || p.TLS.ServerName != "sg.example.com" {
		t.Fatalf("tls 错误: %+v", p.TLS)
	}
}

func TestParseSS(t *testing.T) {
	userinfo := b64("aes-256-gcm:pa:ss")
	raw := "ss://" + userinfo + "@us.example.com:8388#US-SS"

	p, err := Parse(raw)
	if err != nil {
		t.Fatalf("解析失败: %v", err)
	}
	if p.Type != "ss" || p.Cipher != "aes-256-gcm" || p.Password != "pa:ss" {
		t.Fatalf("字段错误: %+v", p)
	}
	if p.Port != 8388 || p.Name != "US-SS" {
		t.Fatalf("端口/名称错误: %+v", p)
	}
}

func TestParseSSLegacy(t *testing.T) {
	raw := "ss://" + b64("aes-256-cfb:passw0rd@old.example.com:1234") + "#Old-SS"
	p, err := Parse(raw)
	if err != nil {
		t.Fatalf("解析失败: %v", err)
	}
	if p.Server != "old.example.com" || p.Port != 1234 || p.Password != "passw0rd" {
		t.Fatalf("字段错误: %+v", p)
	}
}

func TestParseSSR(t *testing.T) {
	pass := base64.RawURLEncoding.EncodeToString([]byte("ssr-pass"))
	remark := base64.RawURLEncoding.EncodeToString([]byte("US-SSR"))
	body := fmt.Sprintf("us.example.com:443:auth_aes128_md5:aes-256-cfb:tls1.2_ticket_auth:%s/?obfsparam=%s&protoparam=&remarks=%s",
		pass,
		base64.RawURLEncoding.EncodeToString([]byte("cloud.example.com")),
		remark)
	raw := "ssr://" + base64.RawURLEncoding.EncodeToString([]byte(body))

	p, err := Parse(raw)
	if err != nil {
		t.Fatalf("解析失败: %v", err)
	}
	if p.Type != "ssr" || p.Server != "us.example.com" || p.Port != 443 {
		t.Fatalf("基础字段错误: %+v", p)
	}
	if p.Password != "ssr-pass" || p.Cipher != "aes-256-cfb" {
		t.Fatalf("密码/加密错误: %+v", p)
	}
	if p.SSRObfs != "tls1.2_ticket_auth" || p.SSRProtocol != "auth_aes128_md5" {
		t.Fatalf("协议/混淆错误: %+v", p)
	}
	if p.SSRObfsParam != "cloud.example.com" {
		t.Fatalf("obfsparam 错误: %s", p.SSRObfsParam)
	}
	if p.Name != "US-SSR" {
		t.Fatalf("名称错误: %s", p.Name)
	}
}

func TestParseTrojan(t *testing.T) {
	raw := "trojan://my-pass@tj.example.com:443?sni=tj.example.com&type=ws&path=%2Ftj&host=tj.example.com#TJ-01"
	p, err := Parse(raw)
	if err != nil {
		t.Fatalf("解析失败: %v", err)
	}
	if p.Type != "trojan" || p.Password != "my-pass" {
		t.Fatalf("字段错误: %+v", p)
	}
	if !p.TLS.Enabled || p.TLS.ServerName != "tj.example.com" {
		t.Fatalf("tls 错误: %+v", p.TLS)
	}
	if p.Transport.Network != "ws" || p.Transport.Path != "/tj" {
		t.Fatalf("传输错误: %+v", p.Transport)
	}
}

func TestParseSocks(t *testing.T) {
	raw := "socks5://alice:secret@127.0.0.1:1080#Local-SOCKS"
	p, err := Parse(raw)
	if err != nil {
		t.Fatalf("解析失败: %v", err)
	}
	if p.Type != "socks" || p.Username != "alice" || p.Password != "secret" || p.Port != 1080 {
		t.Fatalf("字段错误: %+v", p)
	}
	if !p.UDP {
		t.Fatalf("socks 应默认开启 UDP")
	}
}

func TestParseListSubscription(t *testing.T) {
	vmess, _ := json.Marshal(map[string]string{
		"v": "2", "ps": "A", "add": "a.example.com", "port": "443",
		"id": "1111", "aid": "0", "net": "tcp",
	})
	text := "vless://1111@b.example.com:443?security=tls&type=tcp#B\n" +
		"vmess://" + b64(string(vmess)) + "\n" +
		"# 这是一行注释\n"

	profs, errs := ParseList(text)
	if len(errs) != 0 {
		t.Fatalf("不应有错误: %v", errs)
	}
	if len(profs) != 2 {
		t.Fatalf("应有 2 个节点，实际 %d", len(profs))
	}

	// 整体 base64 的订阅
	wrapped := b64(text)
	profs2, _ := ParseList(wrapped)
	if len(profs2) != 2 {
		t.Fatalf("base64 订阅应解析出 2 个节点，实际 %d", len(profs2))
	}
}

func TestEncodeRoundTrip(t *testing.T) {
	cases := []string{
		"vless://11111111-2222-3333-4444-555555555555@hk.example.com:443?encryption=none&security=reality&sni=www.microsoft.com&fp=chrome&pbk=PUBLICKEY&sid=ab&type=tcp&flow=xtls-rprx-vision#HK",
		"vless://aaaa@jp.example.com:8443?encryption=none&security=tls&type=ws&path=%2Fws&host=cdn.example.com#JP",
		"trojan://pass@tj.example.com:443?sni=tj.example.com#TJ",
		"socks5://127.0.0.1:1080#S",
	}
	for _, raw := range cases {
		p, err := Parse(raw)
		if err != nil {
			t.Fatalf("%s 解析失败: %v", raw, err)
		}
		enc := Encode(p)
		p2, err := Parse(enc)
		if err != nil {
			t.Fatalf("导出的链接无法重新解析: %s (%v)", enc, err)
		}
		if p.ID != p2.ID {
			t.Fatalf("往返后 ID 不一致: %s != %s\n%s", p.ID, p2.ID, enc)
		}
	}
}

func TestUnsupportedScheme(t *testing.T) {
	if _, err := Parse("http://example.com"); err == nil {
		t.Fatal("不支持的协议应该报错")
	}
}

func TestFingerprintStable(t *testing.T) {
	raw := "vless://uuid@a.example.com:443?security=tls&type=tcp#One"
	p1, _ := Parse(raw)
	p2, _ := Parse(raw)
	if p1.ID != p2.ID {
		t.Fatalf("同一节点 ID 应该稳定: %s != %s", p1.ID, p2.ID)
	}
	p3, _ := Parse("vless://uuid@a.example.com:8443?security=tls&type=tcp#One")
	if p1.ID == p3.ID {
		t.Fatal("不同端口的节点 ID 不应相同")
	}
}
