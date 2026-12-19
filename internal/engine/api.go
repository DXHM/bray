package engine

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// API 是 mihomo 的 RESTful 客户端（external-controller）。
type API struct {
	base   string
	secret string
	hc     *http.Client
}

// NewAPI 创建 API 客户端。
func NewAPI(port int, secret string) *API {
	return &API{
		base:   "http://127.0.0.1:" + strconv.Itoa(port),
		secret: secret,
		hc:     &http.Client{Timeout: 40 * time.Second},
	}
}

func (a *API) do(method, path string, body any, out any) error {
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, a.base+path, reader)
	if err != nil {
		return err
	}
	if a.secret != "" {
		req.Header.Set("Authorization", "Bearer "+a.secret)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := a.hc.Do(req)
	if err != nil {
		return fmt.Errorf("连接内核 API 失败：%w", err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 300 {
		msg := strings.TrimSpace(string(data))
		if msg == "" {
			msg = http.StatusText(resp.StatusCode)
		}
		return fmt.Errorf("内核 API 返回 %d：%s", resp.StatusCode, msg)
	}
	if out != nil {
		if err := json.Unmarshal(data, out); err != nil {
			return fmt.Errorf("解析内核响应失败：%w", err)
		}
	}
	return nil
}

// Version 返回内核版本。
func (a *API) Version() (string, error) {
	var v struct {
		Version string `json:"version"`
	}
	if err := a.do("GET", "/version", nil, &v); err != nil {
		return "", err
	}
	return v.Version, nil
}

// Select 在策略组里切换节点。
func (a *API) Select(group, name string) error {
	return a.do("PUT", "/proxies/"+url.PathEscape(group), map[string]string{"name": name}, nil)
}

// Now 返回策略组当前选中的节点。
func (a *API) Now(group string) (string, error) {
	var v struct {
		Now string `json:"now"`
	}
	if err := a.do("GET", "/proxies/"+url.PathEscape(group), nil, &v); err != nil {
		return "", err
	}
	return v.Now, nil
}

// Delay 通过指定节点请求测速地址，返回毫秒延迟。
func (a *API) Delay(name, testURL string, timeout time.Duration) (int, error) {
	q := url.Values{}
	q.Set("timeout", strconv.Itoa(int(timeout.Milliseconds())))
	q.Set("url", testURL)
	var v struct {
		Delay int `json:"delay"`
	}
	path := "/proxies/" + url.PathEscape(name) + "/delay?" + q.Encode()
	if err := a.do("GET", path, nil, &v); err != nil {
		return 0, err
	}
	if v.Delay <= 0 {
		return 0, fmt.Errorf("测速失败")
	}
	return v.Delay, nil
}
