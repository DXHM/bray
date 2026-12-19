package link

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"sort"
	"strconv"
	"strings"

	"github.com/DXHM/bray/internal/model"
)

// Encode 把节点还原成标准分享链接，便于导出/分享/迁移。
func Encode(p *model.Profile) string {
	switch p.Type {
	case model.ProtoVLESS:
		return encodeVLESS(p)
	case model.ProtoVMess:
		return encodeVMess(p)
	case model.ProtoSS:
		return encodeSS(p)
	case model.ProtoSSR:
		return encodeSSR(p)
	case model.ProtoTrojan:
		return encodeTrojan(p)
	case model.ProtoSocks:
		return encodeSocks(p)
	}
	return ""
}

func encodeVLESS(p *model.Profile) string {
	q := url.Values{}
	q.Set("encryption", "none")
	q.Set("type", p.Transport.Network)
	switch {
	case p.TLS.Reality != nil:
		q.Set("security", "reality")
		q.Set("pbk", p.TLS.Reality.PublicKey)
		if p.TLS.Reality.ShortID != "" {
			q.Set("sid", p.TLS.Reality.ShortID)
		}
	case p.TLS.Enabled:
		q.Set("security", "tls")
	default:
		q.Set("security", "none")
	}
	setIf(q, "sni", p.TLS.ServerName)
	if p.TLS.Enabled {
		setIf(q, "fp", p.TLS.Fingerprint)
	}
	if len(p.TLS.ALPN) > 0 {
		q.Set("alpn", strings.Join(p.TLS.ALPN, ","))
	}
	setIf(q, "flow", p.Flow)
	setIf(q, "path", p.Transport.Path)
	setIf(q, "host", p.Transport.Host)
	setIf(q, "serviceName", p.Transport.ServiceName)
	setIf(q, "headerType", p.Transport.HeaderType)
	if p.TLS.Insecure {
		q.Set("allowInsecure", "1")
	}
	u := url.URL{
		Scheme:   "vless",
		User:     url.User(p.UUID),
		Host:     net.JoinHostPort(p.Server, strconv.Itoa(p.Port)),
		RawQuery: q.Encode(),
		Fragment: p.Name,
	}
	return u.String()
}

func encodeVMess(p *model.Profile) string {
	m := map[string]string{
		"v":    "2",
		"ps":   p.Name,
		"add":  p.Server,
		"port": strconv.Itoa(p.Port),
		"id":   p.UUID,
		"aid":  strconv.Itoa(p.AlterID),
		"scy":  first(p.Cipher, "auto"),
		"net":  first(p.Transport.Network, "tcp"),
		"type": p.Transport.HeaderType,
		"host": p.Transport.Host,
		"path": p.Transport.Path,
		"sni":  p.TLS.ServerName,
	}
	if p.TLS.Enabled {
		m["tls"] = "tls"
	}
	if len(p.TLS.ALPN) > 0 {
		m["alpn"] = strings.Join(p.TLS.ALPN, ",")
	}
	if p.TLS.Fingerprint != "" {
		m["fp"] = p.TLS.Fingerprint
	}
	b, _ := json.Marshal(m)
	return "vmess://" + base64.StdEncoding.EncodeToString(b)
}

func encodeSS(p *model.Profile) string {
	userinfo := base64.StdEncoding.EncodeToString([]byte(p.Cipher + ":" + p.Password))
	link := "ss://" + userinfo + "@" + net.JoinHostPort(p.Server, strconv.Itoa(p.Port))
	if p.Plugin != nil && p.Plugin.Name != "" {
		q := url.Values{}
		q.Set("plugin", pluginString(p.Plugin))
		link += "?" + q.Encode()
	}
	return link + "#" + url.QueryEscape(p.Name)
}

func pluginString(p *model.Plugin) string {
	parts := []string{p.Name}
	keys := make([]string, 0, len(p.Opts))
	for k := range p.Opts {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if v := p.Opts[k]; v != "" {
			parts = append(parts, k+"="+v)
		} else {
			parts = append(parts, k)
		}
	}
	return strings.Join(parts, ";")
}

func encodeSSR(p *model.Profile) string {
	main := fmt.Sprintf("%s:%d:%s:%s:%s:%s",
		p.Server, p.Port,
		first(p.SSRProtocol, "origin"),
		p.Cipher,
		first(p.SSRObfs, "plain"),
		b64url(p.Password),
	)
	params := url.Values{}
	if p.SSRObfsParam != "" {
		params.Set("obfsparam", b64url(p.SSRObfsParam))
	}
	if p.SSRProtocolParam != "" {
		params.Set("protoparam", b64url(p.SSRProtocolParam))
	}
	params.Set("remarks", b64url(p.Name))
	raw := main + "/?" + params.Encode()
	return "ssr://" + base64.RawURLEncoding.EncodeToString([]byte(raw))
}

func encodeTrojan(p *model.Profile) string {
	q := url.Values{}
	setIf(q, "sni", p.TLS.ServerName)
	setIf(q, "type", p.Transport.Network)
	setIf(q, "path", p.Transport.Path)
	setIf(q, "host", p.Transport.Host)
	setIf(q, "serviceName", p.Transport.ServiceName)
	if len(p.TLS.ALPN) > 0 {
		q.Set("alpn", strings.Join(p.TLS.ALPN, ","))
	}
	if p.TLS.Insecure {
		q.Set("allowInsecure", "1")
	}
	u := url.URL{
		Scheme:   "trojan",
		User:     url.User(p.Password),
		Host:     net.JoinHostPort(p.Server, strconv.Itoa(p.Port)),
		RawQuery: q.Encode(),
		Fragment: p.Name,
	}
	return u.String()
}

func encodeSocks(p *model.Profile) string {
	u := url.URL{
		Scheme:   "socks5",
		Host:     net.JoinHostPort(p.Server, strconv.Itoa(p.Port)),
		Fragment: p.Name,
	}
	if p.Username != "" {
		u.User = url.UserPassword(p.Username, p.Password)
	}
	return u.String()
}

func setIf(q url.Values, key, value string) {
	if strings.TrimSpace(value) != "" {
		q.Set(key, value)
	}
}
