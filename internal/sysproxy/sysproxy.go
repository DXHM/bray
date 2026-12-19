// Package sysproxy 负责"系统代理"模式：把本机 HTTP/SOCKS 代理写进桌面环境与会话环境。
package sysproxy

import "fmt"

// Status 描述系统代理的应用情况。
type Status struct {
	Desktop string   // 识别到的桌面环境
	Applied []string // 实际生效的位置
}

// EnvPairs 返回一组代理环境变量（http_proxy / https_proxy / all_proxy …）。
func EnvPairs(port int) []string {
	addr := fmt.Sprintf("127.0.0.1:%d", port)
	httpURL := "http://" + addr
	socksURL := "socks5h://" + addr
	noProxy := "localhost,127.0.0.1,::1,10.0.0.0/8,172.16.0.0/12,192.168.0.0/16"
	return []string{
		"http_proxy=" + httpURL,
		"https_proxy=" + httpURL,
		"all_proxy=" + socksURL,
		"HTTP_PROXY=" + httpURL,
		"HTTPS_PROXY=" + httpURL,
		"ALL_PROXY=" + socksURL,
		"no_proxy=" + noProxy,
		"NO_PROXY=" + noProxy,
	}
}
