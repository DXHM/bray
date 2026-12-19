// Package link 负责代理分享链接的解析与生成。
//
// 支持 vless / vmess / ss / ssr / trojan / socks 六类链接，
// 覆盖 3x-ui、x-ui、xray 面板以及常见机场导出的链接格式。
package link

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/DXHM/bray/internal/model"
)

// ErrUnsupported 表示暂不支持的协议。
var ErrUnsupported = errors.New("不支持的协议")

// Parse 解析单条分享链接。
func Parse(raw string) (*model.Profile, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, errors.New("空链接")
	}
	scheme, _, ok := strings.Cut(raw, "://")
	if !ok {
		return nil, errors.New("链接格式错误：缺少 scheme://")
	}
	switch strings.ToLower(scheme) {
	case "vless":
		return parseVLESS(raw)
	case "vmess":
		return parseVMess(raw)
	case "ss":
		return parseSS(raw)
	case "ssr":
		return parseSSR(raw)
	case "trojan", "trojan-go":
		return parseTrojan(raw)
	case "socks", "socks5", "socks5h":
		return parseSocks(raw)
	}
	return nil, fmt.Errorf("%w：%s", ErrUnsupported, scheme)
}

// LooksLikeLink 判断一行文本是否是受支持的分享链接。
func LooksLikeLink(s string) bool {
	lower := strings.ToLower(strings.TrimSpace(s))
	for _, p := range []string{
		"vless://", "vmess://", "ss://", "ssr://",
		"trojan://", "trojan-go://", "socks://", "socks5://", "socks5h://",
	} {
		if strings.HasPrefix(lower, p) {
			return true
		}
	}
	return false
}

// ParseList 解析一段文本（多条链接 / 文件内容 / base64 订阅），返回节点与逐条错误。
func ParseList(text string) ([]*model.Profile, []error) {
	text = strings.TrimSpace(strings.TrimPrefix(text, "\ufeff"))
	if text == "" {
		return nil, []error{errors.New("内容为空")}
	}

	lines := splitLines(text)
	// 订阅服务器经常把整个列表 base64 一次
	if !strings.Contains(text, "://") {
		if dec, err := b64decode(text); err == nil {
			lines = splitLines(string(dec))
		}
	}

	var out []*model.Profile
	var errs []error
	seen := make(map[string]bool)

	add := func(line string) {
		p, err := Parse(line)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s…：%w", truncate(line, 40), err))
			return
		}
		if seen[p.ID] {
			return
		}
		seen[p.ID] = true
		out = append(out, p)
	}

	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "//") {
			continue
		}
		if LooksLikeLink(line) {
			add(line)
			continue
		}
		if strings.Contains(line, "://") {
			// 少数订阅把多条链接塞在同一行
			for _, part := range strings.Fields(line) {
				if LooksLikeLink(part) {
					add(part)
				}
			}
		}
	}
	if len(out) == 0 && len(errs) == 0 {
		errs = append(errs, errors.New("没有找到可识别的代理链接（支持 vless/vmess/ss/ssr/trojan/socks）"))
	}
	return out, errs
}

// Fingerprint 生成稳定的节点 ID：同一服务器的同一凭据永远得到同一个 ID。
func Fingerprint(p *model.Profile) string {
	h := sha256.New()
	fmt.Fprintf(h, "%s|%s|%d|%s|%s|%s|%s|%s",
		p.Type, strings.ToLower(p.Server), p.Port,
		p.UUID, p.Password, p.Username, p.Cipher, p.Transport.Network)
	return hex.EncodeToString(h.Sum(nil))[:8]
}

// ---- 内部工具 ----

func finalize(p *model.Profile) (*model.Profile, error) {
	p.Server = strings.Trim(strings.TrimSpace(p.Server), "[]")
	if p.Server == "" {
		return nil, errors.New("缺少服务器地址")
	}
	if p.Port <= 0 || p.Port > 65535 {
		return nil, fmt.Errorf("端口无效：%d", p.Port)
	}
	if p.Transport.Network == "" {
		p.Transport.Network = "tcp"
	}
	if p.TLS.Reality != nil && p.TLS.Fingerprint == "" {
		p.TLS.Fingerprint = "chrome"
	}
	p.Name = model.SanitizeName(p.Name)
	if p.Name == "" {
		p.Name = fmt.Sprintf("%s-%s", p.Type, p.Server)
	}
	if p.AddedAt.IsZero() {
		p.AddedAt = time.Now()
	}
	switch p.Type {
	case model.ProtoVLESS, model.ProtoVMess, model.ProtoTrojan, model.ProtoSocks:
		p.UDP = true
	}
	p.ID = Fingerprint(p)
	return p, nil
}

func splitLines(s string) []string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	return strings.Split(s, "\n")
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}

func decodeFragment(s string) string {
	if s == "" {
		return ""
	}
	if v, err := url.QueryUnescape(s); err == nil {
		return v
	}
	return s
}

func first(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func isTrue(s string) bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "1", "true", "yes", "on", "y":
		return true
	}
	return false
}

func splitList(s string) []string {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	var out []string
	for _, part := range strings.Split(s, ",") {
		if p := strings.TrimSpace(part); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func parsePort(s string) (int, error) {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil || n <= 0 || n > 65535 {
		return 0, fmt.Errorf("端口无效：%q", s)
	}
	return n, nil
}

// hostPort 把 host:port 拆开；port 为空时使用默认端口。
func hostPort(s string, defaultPort int) (string, int, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", 0, errors.New("缺少服务器地址")
	}
	host, portStr, err := net.SplitHostPort(s)
	if err != nil {
		// 没有端口
		if strings.Count(s, ":") > 1 && !strings.HasPrefix(s, "[") {
			return strings.Trim(s, "[]"), defaultPort, nil
		}
		return strings.Trim(s, "[]"), defaultPort, nil
	}
	port, err := parsePort(portStr)
	if err != nil {
		return "", 0, err
	}
	return strings.Trim(host, "[]"), port, nil
}

func b64decode(s string) ([]byte, error) {
	s = strings.TrimSpace(s)
	s = strings.NewReplacer("\n", "", "\r", "", " ", "").Replace(s)
	if s == "" {
		return nil, errors.New("空的 base64 内容")
	}
	normalized := strings.NewReplacer("-", "+", "_", "/").Replace(s)
	padded := normalized
	if pad := len(padded) % 4; pad != 0 {
		padded += strings.Repeat("=", 4-pad)
	}
	for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding} {
		if b, err := enc.DecodeString(padded); err == nil {
			return b, nil
		}
		if b, err := enc.DecodeString(strings.TrimRight(padded, "=")); err == nil {
			return b, nil
		}
	}
	return nil, errors.New("base64 解码失败")
}

func b64url(s string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(s))
}
