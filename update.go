package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const appVersion = "1.2.1"

var (
	githubLatestWebURL   = "https://github.com/tommycyl/claude-check/releases/latest"
	githubReleaseAPIBase = "https://api.github.com/repos/tommycyl/claude-check/releases/tags/"
	githubReleaseWebBase = "https://github.com/tommycyl/claude-check/releases"
)

var minUpdateBinaryBytes int64 = 1 << 20 // 1 MB

type UpdateInfo struct {
	CurrentVersion string `json:"currentVersion"`
	LatestVersion  string `json:"latestVersion"`
	HasUpdate      bool   `json:"hasUpdate"`
	ReleaseURL     string `json:"releaseUrl"`
	ReleaseNotes   string `json:"releaseNotes,omitempty"`
	AssetName      string `json:"assetName,omitempty"`
	AssetURL       string `json:"assetUrl,omitempty"`
	AssetSize      int64  `json:"assetSize,omitempty"`
	CanSelfUpdate  bool   `json:"canSelfUpdate"`
	Error          string `json:"error,omitempty"`
}

type UpdateProgress struct {
	Stage      string `json:"stage"` // downloading | installing | restarting
	Percent    int    `json:"percent"`
	Downloaded int64  `json:"downloaded"`
	Total      int64  `json:"total"`
	Message    string `json:"message"`
}

type releaseAsset struct {
	Name               string `json:"name"`
	Size               int64  `json:"size"`
	BrowserDownloadURL string `json:"browser_download_url"`
}

func parseSemver(v string) ([3]int, bool) {
	v = strings.TrimSpace(v)
	v = strings.TrimPrefix(v, "v")
	v = strings.TrimPrefix(v, "V")
	if i := strings.IndexAny(v, "-+"); i >= 0 {
		v = v[:i]
	}
	if v == "" {
		return [3]int{}, false
	}
	parts := strings.Split(v, ".")
	if len(parts) < 2 || len(parts) > 3 {
		return [3]int{}, false
	}
	var out [3]int
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return [3]int{}, false
		}
		out[i] = n
	}
	return out, true
}

func isNewerVersion(current, latest string) bool {
	c, ok1 := parseSemver(current)
	l, ok2 := parseSemver(latest)
	if !ok1 || !ok2 {
		return false
	}
	for i := 0; i < 3; i++ {
		if l[i] > c[i] {
			return true
		}
		if l[i] < c[i] {
			return false
		}
	}
	return false
}

func isTrustedUpdateURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || !strings.EqualFold(u.Scheme, "https") {
		return false
	}
	host := strings.ToLower(u.Hostname())
	return host == "github.com" ||
		strings.HasSuffix(host, ".github.com") ||
		host == "githubusercontent.com" ||
		strings.HasSuffix(host, ".githubusercontent.com")
}

var (
	isTrustedUpdateURLFn  = isTrustedUpdateURL
	newUpdateHTTPClientFn = func(customProxy string) *http.Client { return newChecker(customProxy).client }
)

func selectReleaseAsset(goos, goarch string, assets []releaseAsset) (releaseAsset, bool) {
	archLow := strings.ToLower(goarch)
	switch goos {
	case "windows":
		for _, a := range assets {
			low := strings.ToLower(a.Name)
			if strings.HasSuffix(low, ".exe") && strings.Contains(low, "windows") && strings.Contains(low, archLow) {
				return a, true
			}
		}
		for _, a := range assets {
			low := strings.ToLower(a.Name)
			if strings.HasSuffix(low, ".exe") && strings.Contains(low, "windows") {
				return a, true
			}
		}
		for _, a := range assets {
			if strings.HasSuffix(strings.ToLower(a.Name), ".exe") {
				return a, true
			}
		}
	case "darwin":
		for _, a := range assets {
			low := strings.ToLower(a.Name)
			if strings.HasSuffix(low, ".dmg") &&
				(strings.Contains(low, "macos") || strings.Contains(low, "darwin")) &&
				(strings.Contains(low, "universal") || strings.Contains(low, archLow)) {
				return a, true
			}
		}
		for _, a := range assets {
			low := strings.ToLower(a.Name)
			if strings.HasSuffix(low, ".dmg") && (strings.Contains(low, "macos") || strings.Contains(low, "darwin")) {
				return a, true
			}
		}
		for _, a := range assets {
			if strings.HasSuffix(strings.ToLower(a.Name), ".dmg") {
				return a, true
			}
		}
	}
	return releaseAsset{}, false
}

func trimRunes(s string, max int) string {
	s = strings.TrimSpace(s)
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return strings.TrimSpace(string(r[:max])) + "…"
}

var releaseHrefRe = regexp.MustCompile(`href=["']([^"']*?/releases/download/[^"']+)["']`)

func extractTagFromReleaseURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if i := strings.IndexAny(raw, "?#"); i >= 0 {
		raw = raw[:i]
	}
	const marker = "/releases/tag/"
	idx := strings.Index(raw, marker)
	if idx < 0 {
		return ""
	}
	tag := strings.Trim(raw[idx+len(marker):], "/")
	if i := strings.IndexByte(tag, '/'); i >= 0 {
		tag = tag[:i]
	}
	if unesc, err := url.PathUnescape(tag); err == nil {
		tag = unesc
	}
	return strings.TrimSpace(tag)
}

func defaultReleaseAssetName(goos, goarch string) string {
	switch goos {
	case "windows":
		if goarch == "" || strings.EqualFold(goarch, "amd64") {
			return "claude-check-windows-amd64.exe"
		}
		return "claude-check-windows-" + strings.ToLower(goarch) + ".exe"
	case "darwin":
		return "claude-check-macos-universal.dmg"
	default:
		return ""
	}
}

func extractAssetFromExpandedHTML(html, webBase, goos, goarch string) (releaseAsset, bool) {
	origin := "https://github.com"
	if u, err := url.Parse(webBase); err == nil && u.Scheme != "" && u.Host != "" {
		origin = u.Scheme + "://" + u.Host
	}
	matches := releaseHrefRe.FindAllStringSubmatch(html, -1)
	if len(matches) == 0 {
		return releaseAsset{}, false
	}
	var assets []releaseAsset
	seen := map[string]bool{}
	for _, m := range matches {
		href := strings.TrimSpace(m[1])
		if href == "" {
			continue
		}
		fullURL := href
		if strings.HasPrefix(href, "/") {
			fullURL = origin + href
		}
		u, err := url.Parse(fullURL)
		if err != nil {
			continue
		}
		name := path.Base(u.Path)
		if unesc, err := url.PathUnescape(name); err == nil {
			name = unesc
		}
		if name == "" || name == "." || seen[name] {
			continue
		}
		seen[name] = true
		assets = append(assets, releaseAsset{
			Name:               name,
			BrowserDownloadURL: fullURL,
		})
	}
	return selectReleaseAsset(goos, goarch, assets)
}

func probeLatestTagWeb(ctx context.Context, client *http.Client) (string, error) {
	noRedirect := &http.Client{
		Transport: client.Transport,
		Timeout:   8 * time.Second,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, githubLatestWebURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", probeBrowserUA)
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")

	resp, err := noRedirect.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		if loc := resp.Header.Get("Location"); loc != "" {
			if tag := extractTagFromReleaseURL(loc); tag != "" {
				return tag, nil
			}
		}
		return "", fmt.Errorf("未在跳转地址中找到版本标签")
	}
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		if resp.Request != nil && resp.Request.URL != nil {
			if tag := extractTagFromReleaseURL(resp.Request.URL.String()); tag != "" {
				return tag, nil
			}
		}
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 32*1024))
		var obj struct {
			TagName string `json:"tag_name"`
		}
		if json.Unmarshal(b, &obj) == nil && obj.TagName != "" {
			return strings.TrimSpace(obj.TagName), nil
		}
		return "", fmt.Errorf("未找到发布版本")
	}
	return "", fmt.Errorf("GitHub 返回 HTTP %d", resp.StatusCode)
}

func checkForUpdate(customProxy string) UpdateInfo {
	info := UpdateInfo{CurrentVersion: appVersion}
	client := newUpdateHTTPClientFn(customProxy)

	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()

	tag, err := probeLatestTagWeb(ctx, client)
	if err != nil {
		info.Error = err.Error()
		return info
	}

	info.LatestVersion = strings.TrimPrefix(strings.TrimPrefix(tag, "v"), "V")
	info.ReleaseURL = githubReleaseWebBase + "/tag/" + url.PathEscape(tag)
	info.HasUpdate = isNewerVersion(appVersion, tag)
	if !info.HasUpdate {
		return info
	}

	// 若存在新版本，再尽力补充更新日志与精确安装包信息（API 403/限流时自动降级到网页解析与默认文件名）
	enrichFromAPI := func() {
		apiCtx, apiCancel := context.WithTimeout(ctx, 5*time.Second)
		defer apiCancel()
		req, err := http.NewRequestWithContext(apiCtx, http.MethodGet, githubReleaseAPIBase+url.PathEscape(tag), nil)
		if err != nil {
			return
		}
		req.Header.Set("Accept", "application/vnd.github+json")
		req.Header.Set("User-Agent", "claude-check/"+appVersion)
		resp, err := client.Do(req)
		if err != nil {
			return
		}
		defer resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return
		}
		b, err := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
		if err != nil {
			return
		}
		var rel struct {
			HTMLURL string         `json:"html_url"`
			Body    string         `json:"body"`
			Assets  []releaseAsset `json:"assets"`
		}
		if json.Unmarshal(b, &rel) != nil {
			return
		}
		if rel.HTMLURL != "" {
			info.ReleaseURL = rel.HTMLURL
		}
		if rel.Body != "" {
			info.ReleaseNotes = trimRunes(rel.Body, 2000)
		}
		if asset, ok := selectReleaseAsset(runtime.GOOS, runtime.GOARCH, rel.Assets); ok {
			info.AssetName = asset.Name
			info.AssetURL = asset.BrowserDownloadURL
			info.AssetSize = asset.Size
		}
	}
	enrichFromAPI()

	if info.AssetURL == "" {
		expCtx, expCancel := context.WithTimeout(ctx, 5*time.Second)
		req, err := http.NewRequestWithContext(expCtx, http.MethodGet, githubReleaseWebBase+"/expanded_assets/"+url.PathEscape(tag), nil)
		if err == nil {
			req.Header.Set("User-Agent", probeBrowserUA)
			if resp, rerr := client.Do(req); rerr == nil {
				if resp.StatusCode >= 200 && resp.StatusCode < 300 {
					if b, berr := io.ReadAll(io.LimitReader(resp.Body, 256*1024)); berr == nil {
						if asset, ok := extractAssetFromExpandedHTML(string(b), githubReleaseWebBase, runtime.GOOS, runtime.GOARCH); ok {
							info.AssetName = asset.Name
							info.AssetURL = asset.BrowserDownloadURL
						}
					}
				}
				_ = resp.Body.Close()
			}
		}
		expCancel()
	}

	if info.AssetURL == "" {
		if name := defaultReleaseAssetName(runtime.GOOS, runtime.GOARCH); name != "" {
			info.AssetName = name
			info.AssetURL = githubReleaseWebBase + "/download/" + url.PathEscape(tag) + "/" + name
		}
	}

	if info.AssetURL != "" && info.AssetSize == 0 {
		headCtx, headCancel := context.WithTimeout(ctx, 4*time.Second)
		if req, err := http.NewRequestWithContext(headCtx, http.MethodHead, info.AssetURL, nil); err == nil {
			req.Header.Set("User-Agent", probeBrowserUA)
			if resp, rerr := client.Do(req); rerr == nil {
				if resp.StatusCode >= 200 && resp.StatusCode < 300 && resp.ContentLength > 0 {
					info.AssetSize = resp.ContentLength
				}
				_ = resp.Body.Close()
			}
		}
		headCancel()
	}

	info.CanSelfUpdate = info.HasUpdate && info.AssetURL != "" && isTrustedUpdateURLFn(info.AssetURL)
	return info
}

func downloadToFile(ctx context.Context, client *http.Client, urlStr, dstPath string, expectedSize int64, onProgress func(downloaded, total int64)) (int64, error) {
	if !isTrustedUpdateURLFn(urlStr) {
		return 0, fmt.Errorf("不受信任的下载地址: %s", urlStr)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, urlStr, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("User-Agent", "claude-check/"+appVersion)

	resp, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return 0, fmt.Errorf("下载失败（HTTP %d）", resp.StatusCode)
	}

	total := resp.ContentLength
	if total <= 0 {
		total = expectedSize
	}

	f, err := os.OpenFile(dstPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return 0, err
	}

	cleanupPartial := func() {
		_ = f.Close()
		_ = os.Remove(dstPath)
	}

	buf := make([]byte, 32*1024)
	var downloaded int64
	lastEmit := time.Time{}

	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			wn, werr := f.Write(buf[:n])
			if werr != nil {
				cleanupPartial()
				return downloaded, werr
			}
			downloaded += int64(wn)
			if onProgress != nil && (lastEmit.IsZero() || time.Since(lastEmit) >= 100*time.Millisecond) {
				lastEmit = time.Now()
				onProgress(downloaded, total)
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			cleanupPartial()
			return downloaded, rerr
		}
	}

	if err := f.Close(); err != nil {
		_ = os.Remove(dstPath)
		return downloaded, err
	}
	if downloaded == 0 {
		_ = os.Remove(dstPath)
		return 0, fmt.Errorf("下载内容为空")
	}
	if resp.ContentLength > 0 && downloaded != resp.ContentLength {
		_ = os.Remove(dstPath)
		return downloaded, fmt.Errorf("文件下载不完整（%d/%d 字节）", downloaded, resp.ContentLength)
	}
	if onProgress != nil {
		onProgress(downloaded, total)
	}
	return downloaded, nil
}

func findMacAppBundle(exePath string) string {
	norm := path.Clean(strings.ReplaceAll(strings.TrimSpace(exePath), "\\", "/"))
	parts := strings.Split(norm, "/")
	for i := 0; i+3 < len(parts); i++ {
		if strings.HasSuffix(strings.ToLower(parts[i]), ".app") && parts[i+1] == "Contents" && parts[i+2] == "MacOS" {
			return strings.Join(parts[:i+1], "/")
		}
	}
	return ""
}

func swapExecutableFile(exePath, newPath string) (string, error) {
	oldPath := exePath + ".old"
	if err := os.Remove(oldPath); err != nil && !os.IsNotExist(err) {
		return "", err
	}
	if err := os.Rename(exePath, oldPath); err != nil {
		return "", err
	}
	if err := os.Rename(newPath, exePath); err != nil {
		_ = os.Rename(oldPath, exePath)
		return "", err
	}
	return oldPath, nil
}

func cleanupOldExecutable(exePath string) {
	if exePath == "" {
		return
	}
	_ = os.Remove(exePath + ".old")
}

func verifyPEBinary(filePath string) error {
	st, err := os.Stat(filePath)
	if err != nil {
		return err
	}
	if st.Size() < minUpdateBinaryBytes {
		return fmt.Errorf("下载文件体积异常（%d 字节）", st.Size())
	}
	f, err := os.Open(filePath)
	if err != nil {
		return err
	}
	defer f.Close()
	var magic [2]byte
	if _, err := io.ReadFull(f, magic[:]); err != nil {
		return fmt.Errorf("无法校验可执行文件头: %w", err)
	}
	if magic[0] != 'M' || magic[1] != 'Z' {
		return fmt.Errorf("下载的文件不是有效的 Windows 可执行程序")
	}
	return nil
}
