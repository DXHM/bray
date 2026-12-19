package link

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"github.com/DXHM/bray/internal/model"
)

// bodyOf 去掉 scheme:// 前缀。
func bodyOf(raw string) string {
	if i := strings.Index(raw, "://"); i >= 0 {
		return raw[i+3:]
	}
	return raw
}

// cutFragment 分离 #备注，返回主体与备注。
func cutFragment(body string) (string, string) {
	if i := strings.Index(body, "#"); i >= 0 {
		return body[:i], decodeFragment(body[i+1:])
	}
	return body, ""
}

// applyParams 把 vless/trojan 的 URL 查询参数映射到 Profile。
func applyParams(p *model.Profile, q url.Values) {
	network := strings.ToLower(first(q.Get("type"), q.Get("network")))
	if network == "" {
		network = "tcp"
	}
	switch network {
	case "httpupgrade":
		// mihomo 用 ws 的升级握手实现 httpupgrade
		network = "ws"
	}
	p.Transport.Network = network
	p.Transport.Path = first(q.Get("path"), q.Get("wspath"))
	p.Transport.Host = first(q.Get("host"), q.Get("ws-host"))
	p.Transport.ServiceName = first(q.Get("serviceName"), q.Get("servicename"))
	p.Transport.HeaderType = strings.ToLower(q.Get("headerType"))

	switch strings.ToLower(q.Get("security")) {
	case "tls", "xtls":
		p.TLS.Enabled = true
	case "reality":
		p.TLS.Enabled = true
		if pk := q.Get("pbk"); pk != "" {
			p.TLS.Reality = &model.Reality{
				PublicKey: pk,
				ShortID:   first(q.Get("sid"), q.Get("shortId")),
			}
		}
	}
	p.TLS.ServerName = first(q.Get("sni"), q.Get("peer"), q.Get("serverName"))
	p.TLS.Fingerprint = first(q.Get("fp"), q.Get("fingerprint"))
	p.TLS.ALPN = splitList(q.Get("alpn"))
	p.TLS.Insecure = isTrue(q.Get("allowInsecure")) || isTrue(q.Get("insecure")) || isTrue(q.Get("allow_insecure"))
}

func parseVLESS(raw string) (*model.Profile, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("vless 链接格式错误：%w", err)
	}
	uuid := ""
	if u.User != nil {
		uuid = u.User.Username()
	}
	if strings.TrimSpace(uuid) == "" {
		return nil, errors.New("vless 链接缺少 UUID")
	}
	host, port, err := hostPort(u.Host, 443)
	if err != nil {
		return nil, err
	}
	q := u.Query()
	switch strings.ToLower(q.Get("type")) {
	case "xhttp", "splithttp", "kcp", "mkcp":
		return nil, fmt.Errorf("vless 传输方式 %q 暂不支持（请改用 tcp/ws/grpc/h2）", q.Get("type"))
	}
	p := &model.Profile{
		Type:   model.ProtoVLESS,
		Server: host,
		Port:   port,
		UUID:   uuid,
		Flow:   q.Get("flow"),
		Name:   decodeFragment(u.Fragment),
	}
	applyParams(p, q)
	return finalize(p)
}

func parseVMess(raw string) (*model.Profile, error) {
	body, fragName := cutFragment(bodyOf(raw))
	dec, err := b64decode(body)
	if err != nil {
		return nil, fmt.Errorf("vmess 内容不是合法的 base64：%w", err)
	}
	var m map[string]interface{}
	if err := json.Unmarshal(dec, &m); err != nil {
		return nil, fmt.Errorf("vmess 内容不是合法的 JSON：%w", err)
	}
	str := func(keys ...string) string {
		for _, k := range keys {
			if v, ok := m[k]; ok {
				if s := valueString(v); s != "" {
					return s
				}
			}
		}
		return ""
	}

	server := str("add", "address", "server")
	if server == "" {
		return nil, errors.New("vmess 链接缺少服务器地址")
	}
	port, err := parsePort(str("port"))
	if err != nil {
		return nil, err
	}
	uuid := str("id", "uuid")
	if uuid == "" {
		return nil, errors.New("vmess 链接缺少 UUID")
	}
	alterID := 0
	if v := str("aid", "alterId"); v != "" {
		alterID, _ = strconv.Atoi(v)
	}
	p := &model.Profile{
		Type:    model.ProtoVMess,
		Server:  server,
		Port:    port,
		UUID:    uuid,
		AlterID: alterID,
		Cipher:  first(str("scy", "security"), "auto"),
		Transport: model.Transport{
			Network:     first(str("net", "network"), "tcp"),
			Path:        str("path"),
			Host:        str("host"),
			HeaderType:  str("type"),
			ServiceName: str("serviceName"),
		},
		Name: first(str("ps", "remarks", "name"), fragName),
	}
	if tlsMode := strings.ToLower(str("tls")); tlsMode == "tls" || tlsMode == "reality" || tlsMode == "true" {
		p.TLS.Enabled = true
	}
	p.TLS.ServerName = first(str("sni"), str("host"))
	p.TLS.ALPN = splitList(str("alpn"))
	p.TLS.Fingerprint = str("fp")
	p.TLS.Insecure = isTrue(str("allowInsecure", "verify_cert"))
	if p.Transport.Network == "httpupgrade" {
		p.Transport.Network = "ws"
	}
	return finalize(p)
}

func parseSS(raw string) (*model.Profile, error) {
	body, name := cutFragment(bodyOf(raw))

	var query string
	if i := strings.Index(body, "?"); i >= 0 {
		query, body = body[i+1:], body[:i]
	}

	var userinfo, hostport string
	if i := strings.LastIndex(body, "@"); i >= 0 {
		userinfo, hostport = body[:i], body[i+1:]
		if !strings.Contains(userinfo, ":") {
			if dec, err := b64decode(userinfo); err == nil {
				userinfo = string(dec)
			}
		}
	} else {
		dec, err := b64decode(body)
		if err != nil {
			return nil, errors.New("ss 链接格式错误：既没有 @ 也不是合法的 base64")
		}
		s := string(dec)
		i := strings.LastIndex(s, "@")
		if i < 0 {
			return nil, errors.New("ss 链接格式错误：缺少 @")
		}
		userinfo, hostport = s[:i], s[i+1:]
	}
	if v, err := url.QueryUnescape(userinfo); err == nil {
		userinfo = v
	}
	method, password, ok := strings.Cut(userinfo, ":")
	if !ok || method == "" {
		return nil, errors.New("ss 链接缺少 method:password")
	}
	host, port, err := hostPort(hostport, 8388)
	if err != nil {
		return nil, err
	}
	p := &model.Profile{
		Type:     model.ProtoSS,
		Server:   host,
		Port:     port,
		Cipher:   method,
		Password: password,
		Name:     name,
	}
	if query != "" {
		if q, err := url.ParseQuery(query); err == nil {
			if plugin := q.Get("plugin"); plugin != "" {
				p.Plugin = parseSSPlugin(plugin)
			}
		}
	}
	return finalize(p)
}

func parseSSPlugin(raw string) *model.Plugin {
	parts := strings.Split(raw, ";")
	opts := make(map[string]string, len(parts))
	for _, kv := range parts[1:] {
		if kv == "" {
			continue
		}
		k, v, ok := strings.Cut(kv, "=")
		if ok {
			if dv, err := url.QueryUnescape(v); err == nil {
				v = dv
			}
			opts[k] = v
		} else {
			opts[k] = ""
		}
	}
	name := strings.ToLower(strings.TrimSpace(parts[0]))
	switch name {
	case "obfs-local", "simple-obfs":
		name = "obfs"
	}
	return &model.Plugin{Name: name, Opts: opts}
}

func parseSSR(raw string) (*model.Profile, error) {
	body, fragName := cutFragment(bodyOf(raw))
	dec, err := b64decode(body)
	if err != nil {
		return nil, fmt.Errorf("ssr 内容不是合法的 base64：%w", err)
	}
	s := strings.TrimSpace(string(dec))

	var main, params string
	if i := strings.Index(s, "/?"); i >= 0 {
		main, params = s[:i], s[i+2:]
	} else {
		main = strings.TrimSuffix(s, "/")
	}

	fields := strings.Split(main, ":")
	if len(fields) < 6 {
		return nil, fmt.Errorf("ssr 链接字段不完整（需要 host:port:protocol:method:obfs:password）")
	}
	if len(fields) > 6 {
		// IPv6 地址会被 ':' 切碎，合并回去
		host := strings.Join(fields[:len(fields)-5], ":")
		fields = append([]string{host}, fields[len(fields)-5:]...)
	}
	port, err := parsePort(fields[1])
	if err != nil {
		return nil, err
	}
	password := fields[5]
	if d, err := b64decode(password); err == nil {
		password = string(d)
	}
	p := &model.Profile{
		Type:        model.ProtoSSR,
		Server:      strings.Trim(fields[0], "[]"),
		Port:        port,
		SSRProtocol: fields[2],
		Cipher:      fields[3],
		SSRObfs:     fields[4],
		Password:    password,
		Name:        fragName,
	}
	if params != "" {
		q, _ := url.ParseQuery(params)
		if v := q.Get("obfsparam"); v != "" {
			if d, err := b64decode(v); err == nil {
				p.SSRObfsParam = string(d)
			}
		}
		if v := q.Get("protoparam"); v != "" {
			if d, err := b64decode(v); err == nil {
				p.SSRProtocolParam = string(d)
			}
		}
		if v := q.Get("remarks"); v != "" {
			if d, err := b64decode(v); err == nil {
				p.Name = string(d)
			}
		}
	}
	return finalize(p)
}

func parseTrojan(raw string) (*model.Profile, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("trojan 链接格式错误：%w", err)
	}
	password := ""
	if u.User != nil {
		password = u.User.Username()
		if pw, ok := u.User.Password(); ok && pw != "" {
			// 少数面板会把密码写成 user:pass 形式
			password = password + ":" + pw
		}
	}
	if strings.TrimSpace(password) == "" {
		return nil, errors.New("trojan 链接缺少密码")
	}
	host, port, err := hostPort(u.Host, 443)
	if err != nil {
		return nil, err
	}
	q := u.Query()
	p := &model.Profile{
		Type:     model.ProtoTrojan,
		Server:   host,
		Port:     port,
		Password: password,
		Name:     decodeFragment(u.Fragment),
	}
	p.TLS.Enabled = true
	p.Transport.Network = first(q.Get("type"), "tcp")
	p.Transport.Path = q.Get("path")
	p.Transport.Host = q.Get("host")
	p.Transport.ServiceName = q.Get("serviceName")
	p.TLS.ServerName = first(q.Get("sni"), q.Get("peer"), p.Transport.Host)
	p.TLS.ALPN = splitList(q.Get("alpn"))
	p.TLS.Fingerprint = first(q.Get("fp"), q.Get("fingerprint"))
	p.TLS.Insecure = isTrue(q.Get("allowInsecure")) || isTrue(q.Get("allow_insecure"))
	if strings.EqualFold(q.Get("security"), "none") {
		p.TLS.Enabled = false
	}
	if p.Transport.Network == "httpupgrade" {
		p.Transport.Network = "ws"
	}
	return finalize(p)
}

func parseSocks(raw string) (*model.Profile, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("socks 链接格式错误：%w", err)
	}
	var user, pass string
	if u.User != nil {
		user = u.User.Username()
		pass, _ = u.User.Password()
		if pass == "" && !strings.Contains(user, ":") {
			if dec, err := b64decode(user); err == nil {
				if i := strings.Index(string(dec), ":"); i >= 0 {
					user, pass = string(dec)[:i], string(dec)[i+1:]
				}
			}
		}
	}
	host, port, err := hostPort(u.Host, 1080)
	if err != nil {
		return nil, err
	}
	p := &model.Profile{
		Type:     model.ProtoSocks,
		Server:   host,
		Port:     port,
		Username: user,
		Password: pass,
		Name:     decodeFragment(u.Fragment),
	}
	return finalize(p)
}

func valueString(v interface{}) string {
	switch t := v.(type) {
	case string:
		return strings.TrimSpace(t)
	case float64:
		if t == float64(int64(t)) {
			return strconv.FormatInt(int64(t), 10)
		}
		return strconv.FormatFloat(t, 'f', -1, 64)
	case bool:
		if t {
			return "true"
		}
		return "false"
	case json.Number:
		return t.String()
	}
	return ""
}
