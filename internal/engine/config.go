// Package engine 把节点渲染成 mihomo 配置，并负责内核进程的生命周期。
//
// Bray 自身不实现任何加密协议，它只是一个"节点管理器 + 模式切换器"：
// 所有流量最终都交给 mihomo（Clash.Meta）内核处理。
package engine

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/DXHM/bray/internal/config"
	"github.com/DXHM/bray/internal/model"
)

// GroupName 是策略组名称，也是 rules 里的出口。
const GroupName = "BRAY"

// ---- 协议出口结构体（对应 mihomo 的 proxies 条目） ----

type wsOpts struct {
	Path    string            `yaml:"path,omitempty"`
	Headers map[string]string `yaml:"headers,omitempty"`
}

type grpcOpts struct {
	ServiceName string `yaml:"grpc-service-name,omitempty"`
}

type h2Opts struct {
	Host []string `yaml:"host,omitempty"`
	Path string   `yaml:"path,omitempty"`
}

type httpOpts struct {
	Method  string              `yaml:"method,omitempty"`
	Path    []string            `yaml:"path,omitempty"`
	Headers map[string][]string `yaml:"headers,omitempty"`
}

type realityOpts struct {
	PublicKey string `yaml:"public-key"`
	ShortID   string `yaml:"short-id,omitempty"`
}

// TransportFields 是 vless/vmess/trojan 共用的传输层字段。
type TransportFields struct {
	Network  string    `yaml:"network,omitempty"`
	WSOpts   *wsOpts   `yaml:"ws-opts,omitempty"`
	GRPCOpts *grpcOpts `yaml:"grpc-opts,omitempty"`
	H2Opts   *h2Opts   `yaml:"h2-opts,omitempty"`
	HTTPOpts *httpOpts `yaml:"http-opts,omitempty"`
}

// TLSFields 是 vless/vmess 共用的传输层安全字段。
type TLSFields struct {
	TLS               bool         `yaml:"tls,omitempty"`
	Servername        string       `yaml:"servername,omitempty"`
	SkipCertVerify    bool         `yaml:"skip-cert-verify,omitempty"`
	ALPN              []string     `yaml:"alpn,omitempty"`
	ClientFingerprint string       `yaml:"client-fingerprint,omitempty"`
	RealityOpts       *realityOpts `yaml:"reality-opts,omitempty"`
}

type vlessOut struct {
	Name            string `yaml:"name"`
	Type            string `yaml:"type"`
	Server          string `yaml:"server"`
	Port            int    `yaml:"port"`
	UUID            string `yaml:"uuid"`
	Flow            string `yaml:"flow,omitempty"`
	UDP             bool   `yaml:"udp"`
	TLSFields       `yaml:",inline"`
	TransportFields `yaml:",inline"`
}

type vmessOut struct {
	Name            string `yaml:"name"`
	Type            string `yaml:"type"`
	Server          string `yaml:"server"`
	Port            int    `yaml:"port"`
	UUID            string `yaml:"uuid"`
	AlterID         int    `yaml:"alterId"`
	Cipher          string `yaml:"cipher,omitempty"`
	UDP             bool   `yaml:"udp"`
	TLSFields       `yaml:",inline"`
	TransportFields `yaml:",inline"`
}

type trojanOut struct {
	Name              string   `yaml:"name"`
	Type              string   `yaml:"type"`
	Server            string   `yaml:"server"`
	Port              int      `yaml:"port"`
	Password          string   `yaml:"password"`
	UDP               bool     `yaml:"udp"`
	Servername        string   `yaml:"sni,omitempty"`
	SkipCertVerify    bool     `yaml:"skip-cert-verify,omitempty"`
	ALPN              []string `yaml:"alpn,omitempty"`
	ClientFingerprint string   `yaml:"client-fingerprint,omitempty"`
	TransportFields   `yaml:",inline"`
}

type ssOut struct {
	Name       string            `yaml:"name"`
	Type       string            `yaml:"type"`
	Server     string            `yaml:"server"`
	Port       int               `yaml:"port"`
	Cipher     string            `yaml:"cipher"`
	Password   string            `yaml:"password"`
	UDP        bool              `yaml:"udp"`
	Plugin     string            `yaml:"plugin,omitempty"`
	PluginOpts map[string]string `yaml:"plugin-opts,omitempty"`
}

type ssrOut struct {
	Name          string `yaml:"name"`
	Type          string `yaml:"type"`
	Server        string `yaml:"server"`
	Port          int    `yaml:"port"`
	Cipher        string `yaml:"cipher"`
	Password      string `yaml:"password"`
	Obfs          string `yaml:"obfs,omitempty"`
	Protocol      string `yaml:"protocol,omitempty"`
	ObfsParam     string `yaml:"obfs-param,omitempty"`
	ProtocolParam string `yaml:"protocol-param,omitempty"`
	UDP           bool   `yaml:"udp"`
}

type socksOut struct {
	Name     string `yaml:"name"`
	Type     string `yaml:"type"`
	Server   string `yaml:"server"`
	Port     int    `yaml:"port"`
	Username string `yaml:"username,omitempty"`
	Password string `yaml:"password,omitempty"`
	UDP      bool   `yaml:"udp"`
}

type httpOut struct {
	Name           string `yaml:"name"`
	Type           string `yaml:"type"`
	Server         string `yaml:"server"`
	Port           int    `yaml:"port"`
	Username       string `yaml:"username,omitempty"`
	Password       string `yaml:"password,omitempty"`
	TLS            bool   `yaml:"tls,omitempty"`
	SkipCertVerify bool   `yaml:"skip-cert-verify,omitempty"`
	SNI            string `yaml:"sni,omitempty"`
}

// ProxyGroup 是 mihomo 的策略组。
type ProxyGroup struct {
	Name    string   `yaml:"name"`
	Type    string   `yaml:"type"`
	Proxies []string `yaml:"proxies"`
}

// DNS 是 mihomo 的 DNS 配置（全局/TUN 模式需要）。
type DNS struct {
	Enable            bool     `yaml:"enable"`
	IPv6              bool     `yaml:"ipv6"`
	Listen            string   `yaml:"listen,omitempty"`
	EnhancedMode      string   `yaml:"enhanced-mode,omitempty"`
	FakeIPRange       string   `yaml:"fake-ip-range,omitempty"`
	DefaultNameserver []string `yaml:"default-nameserver,omitempty"`
	Nameserver        []string `yaml:"nameserver,omitempty"`
}

// Tun 是 mihomo 的 TUN 配置（全局模式）。
type Tun struct {
	Enable              bool     `yaml:"enable"`
	Stack               string   `yaml:"stack"`
	Device              string   `yaml:"device,omitempty"`
	AutoRoute           bool     `yaml:"auto-route"`
	AutoDetectInterface bool     `yaml:"auto-detect-interface"`
	StrictRoute         bool     `yaml:"strict-route"`
	DNSHijack           []string `yaml:"dns-hijack"`
	MTU                 int      `yaml:"mtu,omitempty"`
}

type storeProfile struct {
	StoreSelected bool `yaml:"store-selected"`
	StoreFakeIP   bool `yaml:"store-fake-ip"`
}

// Doc 是完整的 mihomo 配置文件结构。
type Doc struct {
	MixedPort          int           `yaml:"mixed-port"`
	AllowLan           bool          `yaml:"allow-lan"`
	BindAddress        string        `yaml:"bind-address"`
	Mode               string        `yaml:"mode"`
	LogLevel           string        `yaml:"log-level"`
	IPv6               bool          `yaml:"ipv6"`
	UnifiedDelay       bool          `yaml:"unified-delay"`
	TCPConcurrent      bool          `yaml:"tcp-concurrent"`
	ExternalController string        `yaml:"external-controller"`
	Secret             string        `yaml:"secret,omitempty"`
	Profile            *storeProfile `yaml:"profile,omitempty"`
	DNS                *DNS          `yaml:"dns,omitempty"`
	Tun                *Tun          `yaml:"tun,omitempty"`
	Proxies            []any         `yaml:"proxies"`
	ProxyGroups        []ProxyGroup  `yaml:"proxy-groups"`
	Rules              []string      `yaml:"rules"`
}

// Build 生成 mihomo 配置。current 节点会被排在策略组第一位，
// 这样即使不调用 API，内核重启后默认出口也会回到当前节点。
func Build(c *config.Config, mode, secret string) (*Doc, error) {
	if len(c.Profiles) == 0 {
		return nil, fmt.Errorf("还没有任何节点，先执行 bray import <分享链接>")
	}
	if !config.ValidMode(mode) {
		return nil, fmt.Errorf("未知模式 %q（可选：proxy / system / global）", mode)
	}
	current := c.CurrentProfile()
	if current == nil {
		current = &c.Profiles[0]
	}

	ordered := make([]model.Profile, 0, len(c.Profiles))
	ordered = append(ordered, *current)
	for i := range c.Profiles {
		if c.Profiles[i].ID == current.ID {
			continue
		}
		ordered = append(ordered, c.Profiles[i])
	}

	names := make([]string, 0, len(ordered))
	proxies := make([]any, 0, len(ordered))
	for i := range ordered {
		out, err := outbound(&ordered[i])
		if err != nil {
			return nil, fmt.Errorf("节点 %q 生成配置失败：%w", ordered[i].Name, err)
		}
		proxies = append(proxies, out)
		names = append(names, ordered[i].Name)
	}

	doc := &Doc{
		MixedPort:          c.Settings.Port,
		AllowLan:           false,
		BindAddress:        "127.0.0.1",
		Mode:               "rule",
		LogLevel:           c.Settings.LogLevel,
		IPv6:               true,
		UnifiedDelay:       true,
		TCPConcurrent:      true,
		ExternalController: "127.0.0.1:" + strconv.Itoa(c.Settings.ControllerPort),
		Secret:             secret,
		Profile:            &storeProfile{StoreSelected: false, StoreFakeIP: false},
		Proxies:            proxies,
		ProxyGroups: []ProxyGroup{{
			Name:    GroupName,
			Type:    "select",
			Proxies: names,
		}},
		Rules: []string{
			"IP-CIDR,127.0.0.0/8,DIRECT,no-resolve",
			"IP-CIDR,10.0.0.0/8,DIRECT,no-resolve",
			"IP-CIDR,172.16.0.0/12,DIRECT,no-resolve",
			"IP-CIDR,192.168.0.0/16,DIRECT,no-resolve",
			"IP-CIDR,169.254.0.0/16,DIRECT,no-resolve",
			"MATCH," + GroupName,
		},
	}

	if mode == config.ModeGlobal {
		doc.DNS = &DNS{
			Enable:            true,
			IPv6:              true,
			Listen:            "0.0.0.0:1053",
			EnhancedMode:      "fake-ip",
			FakeIPRange:       "198.18.0.1/16",
			DefaultNameserver: []string{"223.5.5.5", "1.1.1.1"},
			Nameserver: []string{
				"https://223.5.5.5/dns-query",
				"https://1.1.1.1/dns-query",
				"tls://8.8.8.8:853",
			},
		}
		doc.Tun = &Tun{
			Enable:              true,
			Stack:               "gvisor",
			Device:              "bray0",
			AutoRoute:           true,
			AutoDetectInterface: true,
			StrictRoute:         true,
			DNSHijack:           []string{"any:53", "tcp://any:53"},
			MTU:                 9000,
		}
	}
	return doc, nil
}

func outbound(p *model.Profile) (any, error) {
	switch p.Type {
	case model.ProtoVLESS:
		o := &vlessOut{
			Name:   p.Name,
			Type:   "vless",
			Server: p.Server,
			Port:   p.Port,
			UUID:   p.UUID,
			Flow:   p.Flow,
			UDP:    true,
		}
		if p.TLS.Enabled {
			o.TLS = true
			o.Servername = p.TLS.ServerName
			o.SkipCertVerify = p.TLS.Insecure
			o.ALPN = p.TLS.ALPN
			o.ClientFingerprint = p.TLS.Fingerprint
			if p.TLS.Reality != nil {
				o.RealityOpts = &realityOpts{PublicKey: p.TLS.Reality.PublicKey, ShortID: p.TLS.Reality.ShortID}
			}
		}
		o.TransportFields = transportOf(p)
		return o, nil

	case model.ProtoVMess:
		o := &vmessOut{
			Name:    p.Name,
			Type:    "vmess",
			Server:  p.Server,
			Port:    p.Port,
			UUID:    p.UUID,
			AlterID: p.AlterID,
			Cipher:  firstNonEmpty(p.Cipher, "auto"),
			UDP:     true,
		}
		if p.TLS.Enabled {
			o.TLS = true
			o.Servername = p.TLS.ServerName
			o.SkipCertVerify = p.TLS.Insecure
			o.ALPN = p.TLS.ALPN
			o.ClientFingerprint = p.TLS.Fingerprint
		}
		o.TransportFields = transportOf(p)
		return o, nil

	case model.ProtoTrojan:
		o := &trojanOut{
			Name:              p.Name,
			Type:              "trojan",
			Server:            p.Server,
			Port:              p.Port,
			Password:          p.Password,
			UDP:               true,
			Servername:        p.TLS.ServerName,
			SkipCertVerify:    p.TLS.Insecure,
			ALPN:              p.TLS.ALPN,
			ClientFingerprint: p.TLS.Fingerprint,
		}
		o.TransportFields = transportOf(p)
		return o, nil

	case model.ProtoSS:
		o := &ssOut{
			Name:     p.Name,
			Type:     "ss",
			Server:   p.Server,
			Port:     p.Port,
			Cipher:   p.Cipher,
			Password: p.Password,
			UDP:      true,
		}
		if p.Plugin != nil && p.Plugin.Name != "" {
			o.Plugin = p.Plugin.Name
			o.PluginOpts = pluginOpts(p.Plugin)
		}
		return o, nil

	case model.ProtoSSR:
		return &ssrOut{
			Name:          p.Name,
			Type:          "ssr",
			Server:        p.Server,
			Port:          p.Port,
			Cipher:        p.Cipher,
			Password:      p.Password,
			Obfs:          firstNonEmpty(p.SSRObfs, "plain"),
			Protocol:      firstNonEmpty(p.SSRProtocol, "origin"),
			ObfsParam:     p.SSRObfsParam,
			ProtocolParam: p.SSRProtocolParam,
			UDP:           true,
		}, nil

	case model.ProtoSocks:
		return &socksOut{
			Name:     p.Name,
			Type:     "socks5",
			Server:   p.Server,
			Port:     p.Port,
			Username: p.Username,
			Password: p.Password,
			UDP:      true,
		}, nil

	case model.ProtoHTTP:
		return &httpOut{
			Name:           p.Name,
			Type:           "http",
			Server:         p.Server,
			Port:           p.Port,
			Username:       p.Username,
			Password:       p.Password,
			TLS:            p.TLS.Enabled,
			SkipCertVerify: p.TLS.Insecure,
			SNI:            p.TLS.ServerName,
		}, nil
	}
	return nil, fmt.Errorf("暂不支持协议 %s", p.Type)
}

func transportOf(p *model.Profile) TransportFields {
	network := strings.ToLower(p.Transport.Network)
	t := TransportFields{}
	switch network {
	case "", "tcp":
		if p.Transport.HeaderType == "http" {
			path := p.Transport.Path
			if path == "" {
				path = "/"
			}
			host := []string{}
			if p.Transport.Host != "" {
				host = []string{p.Transport.Host}
			}
			t.Network = "http"
			t.HTTPOpts = &httpOpts{Method: "GET", Path: []string{path}, Headers: map[string][]string{"Host": host}}
		}
		return t
	case "ws":
		path := p.Transport.Path
		if path == "" {
			path = "/"
		}
		ws := &wsOpts{Path: path}
		if p.Transport.Host != "" {
			ws.Headers = map[string]string{"Host": p.Transport.Host}
		}
		t.Network = "ws"
		t.WSOpts = ws
	case "grpc":
		t.Network = "grpc"
		t.GRPCOpts = &grpcOpts{ServiceName: p.Transport.ServiceName}
	case "h2", "http2":
		t.Network = "h2"
		h := &h2Opts{Path: p.Transport.Path}
		if p.Transport.Host != "" {
			h.Host = []string{p.Transport.Host}
		}
		t.H2Opts = h
	default:
		t.Network = network
	}
	return t
}

// pluginOpts 把 SIP003 的参数名转换成 mihomo 的 plugin-opts。
func pluginOpts(p *model.Plugin) map[string]string {
	out := map[string]string{}
	for k, v := range p.Opts {
		switch k {
		case "obfs":
			out["mode"] = v
		case "obfs-host":
			out["host"] = v
		default:
			out[k] = v
		}
	}
	return out
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}
