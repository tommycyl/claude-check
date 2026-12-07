package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// IPRisk 来自第三方风险库的 IP 画像信息（ipapi.is）
type IPRisk struct {
	Source       string  `json:"source"`
	CompanyType  string  `json:"companyType,omitempty"`
	ASNType      string  `json:"asnType,omitempty"`
	AbuserScore  float64 `json:"abuserScore,omitempty"`
	AbuserLabel  string  `json:"abuserLabel,omitempty"`
	IsDatacenter bool    `json:"isDatacenter,omitempty"`
	IsVPN        bool    `json:"isVpn,omitempty"`
	IsProxy      bool    `json:"isProxy,omitempty"`
	IsTor        bool    `json:"isTor,omitempty"`
	IsAbuser     bool    `json:"isAbuser,omitempty"`
}

func parseProxySpec(raw string) (func(*http.Request) (*url.URL, error), string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil, "", nil
	}
	if !strings.Contains(s, "://") {
		s = "http://" + s
	}
	u, err := url.Parse(s)
	if err != nil {
		return nil, "", fmt.Errorf("代理地址格式错误: %w", err)
	}
	scheme := strings.ToLower(u.Scheme)
	switch scheme {
	case "http", "https", "socks5", "socks5h":
	default:
		return nil, "", fmt.Errorf("不支持的代理协议 %q（仅支持 http/https/socks5）", u.Scheme)
	}
	if u.Host == "" || u.Hostname() == "" {
		return nil, "", fmt.Errorf("代理地址缺少主机名: %q", raw)
	}
	label := u.Host
	if scheme != "http" {
		label = u.String()
	}
	return http.ProxyURL(u), label, nil
}

func parseAbuserScore(raw json.RawMessage) (float64, string) {
	s := strings.TrimSpace(string(raw))
	if s == "" || s == "null" {
		return 0, ""
	}
	var num float64
	if json.Unmarshal(raw, &num) == nil {
		return num, fmt.Sprintf("%.4f", num)
	}
	var str string
	if json.Unmarshal(raw, &str) == nil {
		str = strings.TrimSpace(str)
		fields := strings.Fields(str)
		if len(fields) > 0 {
			if f, err := strconv.ParseFloat(fields[0], 64); err == nil {
				return f, str
			}
		}
		return 0, str
	}
	return 0, ""
}

func (c *checker) lookupIPRisk() *IPRisk {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.ipapi.is/", nil)
	if err != nil {
		return nil
	}
	req.Header.Set("User-Agent", "claude-check/"+appVersion)
	resp, err := c.client.Do(req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 32*1024))
	if err != nil {
		return nil
	}
	var r struct {
		Error        string `json:"error"`
		IsDatacenter bool   `json:"is_datacenter"`
		IsVPN        bool   `json:"is_vpn"`
		IsProxy      bool   `json:"is_proxy"`
		IsTor        bool   `json:"is_tor"`
		IsAbuser     bool   `json:"is_abuser"`
		Company      struct {
			Type string `json:"type"`
		} `json:"company"`
		ASN struct {
			Type        string          `json:"type"`
			AbuserScore json.RawMessage `json:"abuser_score"`
		} `json:"asn"`
	}
	if json.Unmarshal(body, &r) != nil || r.Error != "" {
		return nil
	}
	score, label := parseAbuserScore(r.ASN.AbuserScore)
	return &IPRisk{
		Source:       "ipapi.is",
		CompanyType:  r.Company.Type,
		ASNType:      r.ASN.Type,
		AbuserScore:  score,
		AbuserLabel:  label,
		IsDatacenter: r.IsDatacenter,
		IsVPN:        r.IsVPN,
		IsProxy:      r.IsProxy,
		IsTor:        r.IsTor,
		IsAbuser:     r.IsAbuser,
	}
}

func (r *IPRisk) tags() []string {
	if r == nil {
		return nil
	}
	var out []string
	if r.IsTor {
		out = append(out, "Tor")
	}
	if r.IsDatacenter {
		out = append(out, "机房")
	}
	if r.IsVPN {
		out = append(out, "VPN")
	}
	if r.IsProxy {
		out = append(out, "Proxy")
	}
	if r.IsAbuser {
		out = append(out, "Abuser")
	}
	if len(out) == 0 {
		out = append(out, "未命中风险标记")
	}
	return out
}

// ---------- IPv6 泄露检测 ----------

type ipv6ProbeResult struct {
	ProxyIPv6  string
	ProxyGeo   geoIP
	DirectIPv6 string
	DirectGeo  geoIP
}

func fetchIPv6WithClient(client *http.Client) string {
	endpoints := []struct {
		url    string
		isJSON bool
	}{
		{"https://api6.ipify.org?format=json", true},
		{"https://v6.ident.me", false},
	}
	for _, ep := range endpoints {
		resp, err := client.Get(ep.url)
		if err != nil {
			continue
		}
		b, err := io.ReadAll(io.LimitReader(resp.Body, 512))
		_ = resp.Body.Close()
		if err != nil || resp.StatusCode < 200 || resp.StatusCode >= 300 {
			continue
		}
		raw := strings.TrimSpace(string(b))
		if ep.isJSON {
			var obj struct {
				IP string `json:"ip"`
			}
			if json.Unmarshal(b, &obj) != nil {
				continue
			}
			raw = strings.TrimSpace(obj.IP)
		}
		ip := net.ParseIP(raw)
		if ip != nil && ip.To4() == nil && isPublicIP(raw) {
			return raw
		}
	}
	return ""
}

func (c *checker) probeIPv6() *ipv6ProbeResult {
	res := &ipv6ProbeResult{}
	var wg sync.WaitGroup
	wg.Add(2)

	go func() {
		defer wg.Done()
		tr := &http.Transport{Proxy: c.proxyFn, DisableKeepAlives: true}
		defer tr.CloseIdleConnections()
		cli := &http.Client{Transport: tr, Timeout: 4 * time.Second}
		res.ProxyIPv6 = fetchIPv6WithClient(cli)
	}()

	go func() {
		defer wg.Done()
		dialer := &net.Dialer{Timeout: 3 * time.Second}
		tr := &http.Transport{
			Proxy:             nil,
			DisableKeepAlives: true,
			DialContext: func(ctx context.Context, _, addr string) (net.Conn, error) {
				return dialer.DialContext(ctx, "tcp6", addr)
			},
		}
		defer tr.CloseIdleConnections()
		cli := &http.Client{Transport: tr, Timeout: 3 * time.Second}
		res.DirectIPv6 = fetchIPv6WithClient(cli)
	}()

	wg.Wait()

	var ips []string
	if res.ProxyIPv6 != "" {
		ips = append(ips, res.ProxyIPv6)
	}
	if res.DirectIPv6 != "" && res.DirectIPv6 != res.ProxyIPv6 {
		ips = append(ips, res.DirectIPv6)
	}
	if len(ips) > 0 {
		geos := c.batchGeo(ips)
		if res.ProxyIPv6 != "" {
			res.ProxyGeo = geos[res.ProxyIPv6]
		}
		if res.DirectIPv6 != "" {
			res.DirectGeo = geos[res.DirectIPv6]
		}
	}
	return res
}

func evalIPv6(ip *IPInfo, res *ipv6ProbeResult) CheckItem {
	const max = 10
	it := CheckItem{ID: "ipv6", Name: "IPv6 泄露", MaxScore: max}
	if res == nil || (res.ProxyIPv6 == "" && res.DirectIPv6 == "") {
		it.Status, it.Risk, it.Score = "pass", "低", max
		it.Current = "未启用 IPv6 / 无泄露"
		it.Reason = "—"
		it.Details = []KV{{"IPv6 状态", "未检测到公网 IPv6 出口"}}
		return it
	}
	if res.ProxyIPv6 != "" {
		it.Details = append(it.Details, KV{"代理 IPv6", geoLabel(res.ProxyGeo)})
	}
	if res.DirectIPv6 != "" {
		it.Details = append(it.Details, KV{"直连 IPv6", geoLabel(res.DirectGeo)})
	}

	exitCC := ""
	if ip != nil {
		exitCC = strings.ToUpper(ip.CountryCode)
	}
	proxyCC := strings.ToUpper(res.ProxyGeo.CountryCode)
	directCC := strings.ToUpper(res.DirectGeo.CountryCode)

	switch {
	case res.ProxyIPv6 != "" && proxyCC == "CN" && exitCC != "CN":
		it.Status, it.Risk, it.Score = "fail", "高", 0
		it.Current = "IPv6 出口在中国大陆 · " + geoLabel(res.ProxyGeo)
		it.Reason = "IPv6 流量直连国内，会暴露真实所在地"
	case res.DirectIPv6 != "" && directCC == "CN" && exitCC != "CN" && (res.ProxyIPv6 == "" || res.ProxyIPv6 == res.DirectIPv6):
		it.Status, it.Risk, it.Score = "fail", "高", 0
		it.Current = "直连 IPv6 暴露国内位置 · " + geoLabel(res.DirectGeo)
		it.Reason = "本机 IPv6 绕过代理直连出口，建议关闭 IPv6 或开启代理 TUN"
	case res.ProxyIPv6 != "" && exitCC != "" && proxyCC != "" && proxyCC != exitCC:
		it.Status, it.Risk, it.Score = "warn", "中", 5
		it.Current = fmt.Sprintf("IPv6 出口在 %s，与 IPv4 不一致", res.ProxyGeo.Country)
		it.Reason = "双栈网站可能同时看到两个不同国家的出口"
	case res.DirectIPv6 != "" && directCC == "CN" && exitCC != "CN":
		it.Status, it.Risk, it.Score = "warn", "中", 7
		it.Current = "代理 IPv6 正常，但本机存在国内直连 IPv6"
		it.Reason = "开启 TUN 模式可防止非代理应用通过 IPv6 绕过"
	default:
		it.Status, it.Risk, it.Score = "pass", "低", max
		country := res.ProxyGeo.Country
		if country == "" {
			country = res.DirectGeo.Country
		}
		if country != "" {
			if exitCC != "" && proxyCC == exitCC {
				it.Current = fmt.Sprintf("IPv6 出口 %s，与 IPv4 一致", country)
			} else {
				it.Current = fmt.Sprintf("IPv6 出口 %s", country)
			}
		} else {
			it.Current = "IPv6 未见国内泄露"
		}
		it.Reason = "—"
	}
	return it
}

// ---------- AI 服务连通性探测 ----------

type aiServiceStatus struct {
	Name      string
	URL       string
	State     string // ok | challenge | blocked | warn | error
	Label     string
	Status    int
	LatencyMs int64
	FinalHost string
}

const probeBrowserUA = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"

func classifyAIResponse(name string, status int, finalURL string, headers http.Header, body string, latencyMs int64, err error) aiServiceStatus {
	st := aiServiceStatus{
		Name:      name,
		URL:       finalURL,
		Status:    status,
		LatencyMs: latencyMs,
	}
	if u, perr := url.Parse(finalURL); perr == nil && u.Host != "" {
		st.FinalHost = u.Host
	}
	if err != nil {
		st.State = "error"
		st.Label = "连接失败"
		return st
	}

	lowURL := strings.ToLower(finalURL)
	lowBody := strings.ToLower(body)
	regionBlocked := status == 451 ||
		strings.Contains(lowURL, "app-unavailable") ||
		strings.Contains(lowURL, "unsupported") ||
		strings.Contains(lowURL, "not-available") ||
		(strings.EqualFold(name, "Gemini") && strings.Contains(lowURL, "/faq")) ||
		strings.Contains(lowBody, "not available in your country") ||
		strings.Contains(lowBody, "app unavailable") ||
		strings.Contains(lowBody, "unsupported country") ||
		strings.Contains(lowBody, "region is not supported") ||
		strings.Contains(lowBody, "gemini isn't currently supported")
	if regionBlocked {
		st.State = "blocked"
		st.Label = "地区不支持"
		return st
	}

	var cfMitigated string
	if headers != nil {
		cfMitigated = headers.Get("Cf-Mitigated")
	}
	cfChallenge := status == 403 && (strings.EqualFold(cfMitigated, "challenge") ||
		strings.Contains(lowBody, "just a moment") ||
		strings.Contains(lowBody, "cf-challenge") ||
		strings.Contains(lowBody, "challenge-platform") ||
		strings.Contains(lowBody, "attention required"))
	if cfChallenge {
		st.State = "challenge"
		st.Label = "CF 质询"
		return st
	}

	if status == 403 {
		st.State = "blocked"
		st.Label = "403 拦截"
		return st
	}
	if status >= 200 && status < 400 {
		st.State = "ok"
		st.Label = "可访问"
		return st
	}
	st.State = "warn"
	st.Label = fmt.Sprintf("HTTP %d", status)
	return st
}

func (c *checker) probeAIServices() []aiServiceStatus {
	targets := []struct {
		name string
		url  string
	}{
		{"Claude", "https://claude.ai/login"},
		{"ChatGPT", "https://chatgpt.com/"},
		{"Gemini", "https://gemini.google.com/"},
	}

	tr := &http.Transport{Proxy: c.proxyFn, DisableKeepAlives: true}
	defer tr.CloseIdleConnections()
	cli := &http.Client{
		Transport: tr,
		Timeout:   6 * time.Second,
		CheckRedirect: func(_ *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return http.ErrUseLastResponse
			}
			return nil
		},
	}

	results := make([]aiServiceStatus, len(targets))
	var wg sync.WaitGroup
	for i, tg := range targets {
		wg.Add(1)
		go func(idx int, name, targetURL string) {
			defer wg.Done()
			start := time.Now()
			req, err := http.NewRequest(http.MethodGet, targetURL, nil)
			if err != nil {
				results[idx] = classifyAIResponse(name, 0, targetURL, nil, "", 0, err)
				return
			}
			req.Header.Set("User-Agent", probeBrowserUA)
			req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
			req.Header.Set("Accept-Language", "en-US,en;q=0.9")

			resp, err := cli.Do(req)
			ms := time.Since(start).Milliseconds()
			if err != nil {
				results[idx] = classifyAIResponse(name, 0, targetURL, nil, "", ms, err)
				return
			}
			b, _ := io.ReadAll(io.LimitReader(resp.Body, 16*1024))
			_ = resp.Body.Close()
			finalURL := targetURL
			if resp.Request != nil && resp.Request.URL != nil {
				finalURL = resp.Request.URL.String()
			}
			results[idx] = classifyAIResponse(name, resp.StatusCode, finalURL, resp.Header, string(b), ms, nil)
		}(i, tg.name, tg.url)
	}
	wg.Wait()
	return results
}

func evalAI(results []aiServiceStatus) CheckItem {
	const max = 15
	it := CheckItem{ID: "ai", Name: "AI 服务连通性", MaxScore: max}
	if len(results) == 0 {
		it.Status, it.Risk, it.Score = "unknown", "-", 0
		it.Current = "未检测"
		it.Reason = "—"
		return it
	}

	var parts []string
	var okCount, challengeCount, blockedCount, errCount int
	var claudeBlocked bool
	score := 0

	for _, r := range results {
		parts = append(parts, r.Name+" "+r.Label)
		switch r.State {
		case "ok":
			okCount++
			score += 5
		case "challenge":
			challengeCount++
			score += 4
		case "warn":
			score += 3
		case "blocked":
			blockedCount++
			if strings.EqualFold(r.Name, "Claude") {
				claudeBlocked = true
			}
		case "error":
			errCount++
		}

		detail := r.Label
		if r.Status > 0 {
			detail += fmt.Sprintf(" · HTTP %d · %dms", r.Status, r.LatencyMs)
		} else if r.LatencyMs > 0 {
			detail += fmt.Sprintf(" · %dms", r.LatencyMs)
		}
		if r.FinalHost != "" {
			detail += " (" + r.FinalHost + ")"
		}
		it.Details = append(it.Details, KV{r.Name, detail})
	}

	it.Current = strings.Join(parts, " · ")
	switch {
	case okCount == len(results):
		it.Status, it.Risk, it.Score = "pass", "低", max
		it.Reason = "—"
	case blockedCount == 0 && errCount == 0 && challengeCount > 0:
		it.Status, it.Risk, it.Score = "pass", "低", 13
		it.Reason = "非浏览器探测触发 Cloudflare 质询，正常浏览器通常可通过"
	case blockedCount+errCount == len(results):
		it.Status, it.Risk, it.Score = "fail", "高", 0
		it.Reason = "当前出口无法访问主流 AI 服务，建议更换节点"
	case claudeBlocked:
		if score > 5 {
			score = 5
		}
		it.Status, it.Risk, it.Score = "fail", "高", score
		it.Reason = "Claude 拒绝当前出口访问，建议更换住宅/非封锁地区节点"
	default:
		if score > max-1 {
			score = max - 1
		}
		it.Status, it.Risk, it.Score = "warn", "中", score
		it.Reason = "部分 AI 服务受限，可按需切换节点地区"
	}
	return it
}
