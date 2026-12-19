// Package model 定义 Bray 的核心数据结构。
//
// 一个 Profile 就是一条可用的代理出口（节点），它从分享链接解析而来，
// 被渲染成 mihomo 的 outbound 配置，同时也可以重新导出为标准分享链接。
package model

import (
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"
)

// Proto 是代理协议类型。
type Proto string

const (
	ProtoVLESS  Proto = "vless"
	ProtoVMess  Proto = "vmess"
	ProtoSS     Proto = "ss"
	ProtoSSR    Proto = "ssr"
	ProtoTrojan Proto = "trojan"
	ProtoSocks  Proto = "socks"
	ProtoHTTP   Proto = "http"
)

// Transport 描述传输层（vless/vmess/trojan 的 network 参数）。
type Transport struct {
	Network     string `yaml:"network,omitempty"`      // tcp / ws / grpc / h2 / http / quic
	Path        string `yaml:"path,omitempty"`         // ws、h2、http 的路径
	Host        string `yaml:"host,omitempty"`         // ws/http 的 Host 头
	ServiceName string `yaml:"service_name,omitempty"` // grpc serviceName
	HeaderType  string `yaml:"header_type,omitempty"`  // tcp 伪装头：none / http
}

// Reality 描述 REALITY 传输层安全参数。
type Reality struct {
	PublicKey string `yaml:"public_key,omitempty"`
	ShortID   string `yaml:"short_id,omitempty"`
}

// TLS 描述传输层安全参数。
type TLS struct {
	Enabled     bool     `yaml:"enabled,omitempty"`
	ServerName  string   `yaml:"server_name,omitempty"`
	Insecure    bool     `yaml:"insecure,omitempty"`
	ALPN        []string `yaml:"alpn,omitempty"`
	Fingerprint string   `yaml:"fingerprint,omitempty"` // uTLS 指纹：chrome / firefox / safari ...
	Reality     *Reality `yaml:"reality,omitempty"`
}

// Plugin 描述 shadowsocks 的 SIP003 插件。
type Plugin struct {
	Name string            `yaml:"name,omitempty"` // obfs / v2ray-plugin / shadow-tls
	Opts map[string]string `yaml:"opts,omitempty"`
}

// Profile 是一个代理节点。
type Profile struct {
	ID     string `yaml:"id"`
	Name   string `yaml:"name"`
	Type   Proto  `yaml:"type"`
	Server string `yaml:"server"`
	Port   int    `yaml:"port"`

	Username string `yaml:"username,omitempty"` // socks / http 的账号
	Password string `yaml:"password,omitempty"` // ss / ssr / trojan / socks 的密码
	UUID     string `yaml:"uuid,omitempty"`     // vless / vmess 的 UUID
	Flow     string `yaml:"flow,omitempty"`     // vless 流控，例如 xtls-rprx-vision
	AlterID  int    `yaml:"alter_id,omitempty"` // vmess alterId
	Cipher   string `yaml:"cipher,omitempty"`   // ss 加密方式 / vmess scy

	Plugin *Plugin `yaml:"plugin,omitempty"`

	SSRObfs          string `yaml:"ssr_obfs,omitempty"`
	SSRProtocol      string `yaml:"ssr_protocol,omitempty"`
	SSRObfsParam     string `yaml:"ssr_obfs_param,omitempty"`
	SSRProtocolParam string `yaml:"ssr_protocol_param,omitempty"`

	Transport Transport `yaml:"transport"`
	TLS       TLS       `yaml:"tls"`

	UDP     bool      `yaml:"udp,omitempty"`
	Source  string    `yaml:"source,omitempty"` // 来自哪个订阅；手动导入为"手动"
	AddedAt time.Time `yaml:"added_at"`

	Delay   int       `yaml:"delay,omitempty"`    // 最近一次测速结果（毫秒）
	DelayAt time.Time `yaml:"delay_at,omitempty"` // 测速时间
}

// Endpoint 返回 server:port。
func (p *Profile) Endpoint() string {
	return net.JoinHostPort(p.Server, strconv.Itoa(p.Port))
}

// TransportLabel 返回用于终端展示的传输层名称。
func (p *Profile) TransportLabel() string {
	switch p.Transport.Network {
	case "", "tcp":
		if p.Transport.HeaderType == "http" {
			return "tcp+http"
		}
		return "tcp"
	default:
		return p.Transport.Network
	}
}

// SecurityLabel 返回用于终端展示的安全层名称。
func (p *Profile) SecurityLabel() string {
	switch {
	case p.TLS.Reality != nil:
		return "reality"
	case p.TLS.Enabled:
		return "tls"
	}
	switch p.Type {
	case ProtoSS:
		if p.Plugin != nil && p.Plugin.Name != "" {
			return p.Plugin.Name
		}
	case ProtoSSR:
		if p.SSRObfs != "" {
			return p.SSRObfs
		}
	}
	return "none"
}

// Latency 返回格式化后的延迟。
func (p *Profile) Latency() string {
	if p.Delay <= 0 {
		return "-"
	}
	return fmt.Sprintf("%dms", p.Delay)
}

// Detail 返回 "vless+reality" 这样的简短描述。
func (p *Profile) Detail() string {
	sec := p.SecurityLabel()
	if sec == "none" || sec == "" {
		return string(p.Type)
	}
	return string(p.Type) + "+" + sec
}

// SanitizeName 清理节点名称中的控制字符与多余空白。
func SanitizeName(name string) string {
	name = strings.Map(func(r rune) rune {
		if r == '\n' || r == '\r' || r == '\t' {
			return ' '
		}
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, name)
	name = strings.Join(strings.Fields(name), " ")
	if len([]rune(name)) > 64 {
		name = string([]rune(name)[:64])
	}
	return strings.TrimSpace(name)
}
