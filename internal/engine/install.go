package engine

import (
	"archive/zip"
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/DXHM/bray/internal/config"
)

const (
	coreRepo = "MetaCubeX/mihomo"
	coreAPI  = "https://api.github.com/repos/" + coreRepo
)

// Asset 是 GitHub Release 里的一个文件。
type Asset struct {
	Name string `json:"name"`
	URL  string `json:"browser_download_url"`
	Size int64  `json:"size"`
}

// Release 是精简后的 Release 信息。
type Release struct {
	Tag    string  `json:"tag_name"`
	Assets []Asset `json:"assets"`
}

// InstallCore 从 GitHub 下载 mihomo 内核到 Bray 的 bin 目录。
//
// version 为空时下载 latest；mirror 形如 https://ghfast.top，用于加速下载。
func InstallCore(p config.Paths, s config.Settings, version string, out io.Writer) (string, error) {
	if err := p.EnsureDirs(); err != nil {
		return "", err
	}
	if out == nil {
		out = io.Discard
	}
	rel, apiErr := fetchRelease(version)
	var (
		asset Asset
		tag   string
	)
	if apiErr == nil {
		if a, err := pickAsset(rel.Assets); err == nil {
			asset, tag = a, rel.Tag
		} else {
			apiErr = err
		}
	}
	if apiErr != nil {
		// API 被限流/污染时退化为：读 releases/latest 跳转拿 tag，再按 mihomo 的命名规则拼地址
		tag = strings.TrimSpace(version)
		if tag == "" {
			t, err := latestTag()
			if err != nil {
				return "", fmt.Errorf("%v（直连 release 页也失败：%w）", apiErr, err)
			}
			tag = t
		}
		if !strings.HasPrefix(tag, "v") {
			tag = "v" + tag
		}
		name, ok := assetName(tag)
		if !ok {
			return "", apiErr
		}
		fmt.Fprintln(out, "GitHub API 不可用，改为直接构造下载地址…")
		asset = Asset{
			Name: name,
			URL:  "https://github.com/" + coreRepo + "/releases/download/" + tag + "/" + name,
		}
	}
	url := asset.URL
	fmt.Fprintf(out, "正在下载 %s…\n", asset.Name)

	tmp, err := download(url, s.GitHubMirror, out)
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp)

	final := tmp
	if strings.HasSuffix(strings.ToLower(asset.Name), ".gz") || strings.HasSuffix(strings.ToLower(asset.Name), ".zip") {
		unpacked, err := unpack(tmp, asset.Name)
		if err != nil {
			return "", err
		}
		defer os.Remove(unpacked)
		final = unpacked
	}
	st, err := os.Stat(final)
	if err != nil {
		return "", err
	}
	if st.Size() < 1<<20 {
		return "", errors.New("下载到的内核文件异常（小于 1MB），请检查网络或镜像地址")
	}
	if err := os.Chmod(final, 0o755); err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(p.CoreFile), 0o700); err != nil {
		return "", err
	}
	if err := os.Rename(final, p.CoreFile); err != nil {
		// 跨分区时退化为复制
		if err := copyFile(final, p.CoreFile); err != nil {
			return "", err
		}
	}
	// 跨分区复制会丢掉可执行位，这里统一再设一次
	if err := os.Chmod(p.CoreFile, 0o755); err != nil {
		return "", err
	}
	p.Chown(p.CoreFile)
	v := CoreVersion(p.CoreFile)
	if v == "" {
		return tag, fmt.Errorf("内核已下载但无法执行（可能是架构不匹配）：%s", p.CoreFile)
	}
	fmt.Fprintf(out, "内核就绪：%s\n", v)
	return tag, nil
}

// assetName 按 mihomo 的产物命名规则拼文件名，用于 GitHub API 不可用时直接下载。
func assetName(tag string) (string, bool) {
	arch := map[string]string{
		"amd64": "amd64",
		"arm64": "arm64",
		"386":   "386",
		"arm":   "armv7",
	}[runtime.GOARCH]
	if arch == "" {
		return "", false
	}
	switch runtime.GOOS {
	case "windows":
		return fmt.Sprintf("mihomo-windows-%s-%s.zip", arch, tag), true
	case "darwin":
		return fmt.Sprintf("mihomo-darwin-%s-%s.gz", arch, tag), true
	default:
		return fmt.Sprintf("mihomo-linux-%s-%s.gz", arch, tag), true
	}
}

// latestTag 通过 releases/latest 的 302 跳转取最新 tag，绕开 GitHub API 的匿名限流。
func latestTag() (string, error) {
	client := &http.Client{
		Timeout: 20 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	var lastErr error
	for _, base := range []string{"https://github.com", "https://ghfast.top/https://github.com"} {
		resp, err := client.Get(base + "/" + coreRepo + "/releases/latest")
		if err != nil {
			lastErr = err
			continue
		}
		loc := resp.Header.Get("Location")
		resp.Body.Close()
		if i := strings.LastIndex(loc, "/tag/"); i > 0 {
			if tag := strings.TrimSpace(loc[i+5:]); tag != "" {
				return tag, nil
			}
		}
		lastErr = fmt.Errorf("%s 没有返回跳转地址", base)
	}
	return "", lastErr
}

func fetchRelease(version string) (*Release, error) {
	url := coreAPI + "/releases/latest"
	if v := strings.TrimSpace(version); v != "" {
		if !strings.HasPrefix(v, "v") {
			v = "v" + v
		}
		url = coreAPI + "/releases/tags/" + v
	}
	if env := strings.TrimSpace(os.Getenv("BRAY_GITHUB_API")); env != "" {
		base := strings.TrimRight(env, "/")
		if v := strings.TrimSpace(version); v != "" {
			if !strings.HasPrefix(v, "v") {
				v = "v" + v
			}
			url = base + "/repos/" + coreRepo + "/releases/tags/" + v
		} else {
			url = base + "/repos/" + coreRepo + "/releases/latest"
		}
	}

	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		if attempt > 0 {
			time.Sleep(time.Duration(attempt) * 2 * time.Second)
		}
		rel, err := fetchReleaseOnce(url)
		if err == nil {
			return rel, nil
		}
		lastErr = err
	}
	return nil, lastErr
}

func fetchReleaseOnce(url string) (*Release, error) {
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "bray")
	req.Header.Set("Accept", "application/vnd.github+json")
	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("访问 GitHub API 失败：%w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusForbidden {
		return nil, errors.New("GitHub API 触发限流，请稍后重试，或手动下载 mihomo 后执行 bray config set core-path /path/to/mihomo")
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GitHub API 返回 %d", resp.StatusCode)
	}
	var rel Release
	if err := json.NewDecoder(resp.Body).Decode(&rel); err != nil {
		return nil, err
	}
	if len(rel.Assets) == 0 {
		return nil, errors.New("该发行版没有可下载文件")
	}
	return &rel, nil
}

func pickAsset(assets []Asset) (Asset, error) {
	archTag := map[string]string{
		"amd64": "amd64",
		"arm64": "arm64",
		"386":   "386",
		"arm":   "armv7",
	}[runtime.GOARCH]
	if archTag == "" {
		return Asset{}, fmt.Errorf("当前架构 %s 没有预编译内核，请手动安装 mihomo 并设置 BRAY_CORE", runtime.GOARCH)
	}
	osTag := runtime.GOOS
	if osTag != "linux" && osTag != "windows" && osTag != "darwin" {
		osTag = "linux"
	}
	want := osTag + "-" + archTag

	type scored struct {
		asset Asset
		score int
	}
	var candidates []scored
	for _, a := range assets {
		n := strings.ToLower(a.Name)
		if !strings.Contains(n, want) {
			continue
		}
		if !strings.HasSuffix(n, ".gz") && !strings.HasSuffix(n, ".zip") {
			continue
		}
		score := len(n)
		for _, bad := range []string{"compatible", "-v2-", "-v3-", "go1", "go12", "musl"} {
			if strings.Contains(n, bad) {
				score += 1000
			}
		}
		candidates = append(candidates, scored{asset: a, score: score})
	}
	if len(candidates) == 0 {
		return Asset{}, fmt.Errorf("发行版中没有找到 %s 的内核二进制", want)
	}
	sort.SliceStable(candidates, func(i, j int) bool { return candidates[i].score < candidates[j].score })
	return candidates[0].asset, nil
}

// 默认镜像：大陆/受限网络下 GitHub 直连经常握手超时，按顺序自动回退。
var defaultMirrors = []string{
	"https://ghfast.top",
	"https://gh-proxy.com",
	"https://ghproxy.net",
}

func download(url, mirror string, out io.Writer) (string, error) {
	urls := make([]string, 0, 4)
	if m := strings.TrimSpace(mirror); m != "" {
		urls = append(urls, strings.TrimRight(m, "/")+"/"+url)
	}
	urls = append(urls, url)
	for _, m := range defaultMirrors {
		if strings.TrimRight(m, "/") == strings.TrimRight(strings.TrimSpace(mirror), "/") {
			continue
		}
		urls = append(urls, m+"/"+url)
	}

	var lastErr error
	for i, u := range urls {
		if i > 0 {
			fmt.Fprintf(out, "直连失败，换用镜像重试（%d/%d）…\n", i, len(urls)-1)
		}
		tmp, err := downloadOnce(u)
		if err == nil {
			return tmp, nil
		}
		lastErr = err
	}
	return "", fmt.Errorf("%w（可执行 bray config set github-mirror https://ghfast.top/ 指定可用镜像）", lastErr)
}

func downloadOnce(url string) (string, error) {
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "bray")
	client := &http.Client{Timeout: 10 * time.Minute}
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("下载内核失败：%w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("下载内核失败：HTTP %d", resp.StatusCode)
	}
	tmp, err := os.CreateTemp("", "bray-core-*")
	if err != nil {
		return "", err
	}
	if _, err := io.Copy(tmp, resp.Body); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return "", err
	}
	if err := tmp.Close(); err != nil {
		return "", err
	}
	return tmp.Name(), nil
}

func unpack(src, name string) (string, error) {
	lower := strings.ToLower(name)
	out, err := os.CreateTemp("", "bray-core-bin-*")
	if err != nil {
		return "", err
	}
	defer out.Close()

	if strings.HasSuffix(lower, ".gz") {
		f, err := os.Open(src)
		if err != nil {
			return "", err
		}
		defer f.Close()
		gz, err := gzip.NewReader(f)
		if err != nil {
			return "", err
		}
		defer gz.Close()
		if _, err := io.Copy(out, gz); err != nil {
			return "", err
		}
		return out.Name(), nil
	}

	// zip
	zr, err := zip.OpenReader(src)
	if err != nil {
		return "", err
	}
	defer zr.Close()
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return "", err
		}
		_, err = io.Copy(out, rc)
		rc.Close()
		if err != nil {
			return "", err
		}
		return out.Name(), nil
	}
	return "", errors.New("压缩包里没有可执行文件")
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return err
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}
