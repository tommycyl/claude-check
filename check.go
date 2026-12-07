package main

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"runtime"
	"strings"
	"sync"
	"time"
	_ "time/tzdata"
)

type KV struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

type CheckItem struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Status   string `json:"status"` // pass | warn | fail | unknown
	Risk     string `json:"risk"`   // 低 | 中 | 高 | -
	Score    int    `json:"score"`
	MaxScore int    `json:"maxScore"`
	Current  string `json:"current"`
	Reason   string `json:"reason"`
	Details  []KV   `json:"details"`
	Fixable  bool   `json:"fixable"`
	Backed   bool   `json:"backed"` // 已有修改前备份，可恢复
}

type Report struct {
	Score             int         `json:"score"`
	Items             []CheckItem `json:"items"`
	IP                *IPInfo     `json:"ip"`
	Proxy             string      `json:"proxy"`
	ProxyMode         string      `json:"proxyMode"`
	ProxyError        string      `json:"proxyError,omitempty"`
	Platform          string      `json:"platform"`
	Version           string      `json:"version"`
	IsAdmin           bool        `json:"isAdmin"`
	NeedAdminRelaunch bool        `json:"needAdminRelaunch"`
	HasBackup         bool        `json:"hasBackup"`
	CheckedAt         string      `json:"checkedAt"`
}

// ClientProbe 由前端 WebView2 采集：浏览器 JS 能读到的那部分信息
type ClientProbe struct {
	Language      string   `json:"language"`
	Languages     []string `json:"languages"`
	TimeZone      string   `json:"timeZone"`
	TzOffset      int      `json:"tzOffset"` // 分钟，东区为正
	WebRTCIPs     []string `json:"webrtcIps"`
	WebRTCError   string   `json:"webrtcError"`
	WebGLVendor   string   `json:"webglVendor"`
	WebGLRenderer string   `json:"webglRenderer"`
	CanvasHash    string   `json:"canvasHash"`
	CustomProxy   string   `json:"customProxy"`
}

type IPInfo struct {
	IP          string  `json:"ip"`
	Country     string  `json:"country"`
	CountryCode string  `json:"countryCode"`
	Region      string  `json:"region"`
	City        string  `json:"city"`
	Timezone    string  `json:"timezone"`
	ISP         string  `json:"isp"`
	Org         string  `json:"org"`
	AS          string  `json:"as"`
	Hosting     bool    `json:"hosting"`
	Proxy       bool    `json:"proxy"`
	Mobile      bool    `json:"mobile"`
	Risk        *IPRisk `json:"risk,omitempty"`
}

type geoIP struct {
	IP          string `json:"query"`
	Country     string `json:"country"`
	CountryCode string `json:"countryCode"`
	Region      string `json:"regionName"`
	ISP         string `json:"isp"`
	AS          string `json:"as"`
}

type tzState struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Offset int    `json:"offset"`
}

type langState struct {
	Tags          []string          `json:"tags"`
	Culture       string            `json:"culture"`
	Geo           int               `json:"geo"`
	UI            string            `json:"ui"`
	CultureOptOut *bool             `json:"cultureOptOut,omitempty"`
	Intl          map[string]string `json:"intl,omitempty"`
}

type checker struct {
	client    *http.Client
	proxyFn   func(*http.Request) (*url.URL, error)
	proxy     string
	proxyMode string
	proxyErr  string
}

func newChecker(customProxy string) *checker {
	mode := "auto"
	proxyErr := ""
	var pf func(*http.Request) (*url.URL, error)
	var p string
	if strings.TrimSpace(customProxy) != "" {
		cpf, cp, err := parseProxySpec(customProxy)
		if err != nil {
			proxyErr = err.Error()
		} else if cpf != nil {
			pf, p, mode = cpf, cp, "custom"
		}
	}
	if pf == nil {
		pf, p = systemProxy()
	}
	tr := &http.Transport{Proxy: pf, DisableKeepAlives: true}
	return &checker{
		client:    &http.Client{Transport: tr, Timeout: 10 * time.Second},
		proxyFn:   pf,
		proxy:     p,
		proxyMode: mode,
		proxyErr:  proxyErr,
	}
}

func (c *checker) getJSON(url string, v any) error {
	resp, err := c.client.Get(url)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

func (c *checker) lookupIP() (*IPInfo, error) {
	var r struct {
		Status, Message                         string
		Query, Country, CountryCode, RegionName string
		City, Timezone, ISP, Org, AS            string
		Mobile, Proxy, Hosting                  bool
	}
	err := c.getJSON("http://ip-api.com/json/?lang=zh-CN&fields=status,message,country,countryCode,regionName,city,timezone,isp,org,as,mobile,proxy,hosting,query", &r)
	if err == nil && r.Status == "success" {
		return &IPInfo{IP: r.Query, Country: r.Country, CountryCode: r.CountryCode, Region: r.RegionName,
			City: r.City, Timezone: r.Timezone, ISP: r.ISP, Org: r.Org, AS: r.AS,
			Mobile: r.Mobile, Proxy: r.Proxy, Hosting: r.Hosting}, nil
	}
	// 备用接口
	var w struct {
		Success     bool   `json:"success"`
		IP          string `json:"ip"`
		Country     string `json:"country"`
		CountryCode string `json:"country_code"`
		Region      string `json:"region"`
		City        string `json:"city"`
		Timezone    struct {
			ID string `json:"id"`
		} `json:"timezone"`
		Connection struct {
			ASN int    `json:"asn"`
			Org string `json:"org"`
			ISP string `json:"isp"`
		} `json:"connection"`
	}
	if err2 := c.getJSON("https://ipwho.is/?lang=zh-CN", &w); err2 != nil || !w.Success {
		if err == nil {
			err = errors.New(r.Message)
		}
		return nil, fmt.Errorf("获取出口IP失败: %v", err)
	}
	return &IPInfo{IP: w.IP, Country: w.Country, CountryCode: w.CountryCode, Region: w.Region, City: w.City,
		Timezone: w.Timezone.ID, ISP: w.Connection.ISP, Org: w.Connection.Org,
		AS: fmt.Sprintf("AS%d %s", w.Connection.ASN, w.Connection.Org)}, nil
}

type dnsLeak struct {
	Resolvers []geoIP
	EDNS      []geoIP
}

// dnsLeakTest 解析随机子域名，由权威服务器回报是哪个递归 DNS 来查询的
func (c *checker) dnsLeakTest() (*dnsLeak, error) {
	resolvers, edns := map[string]bool{}, map[string]bool{}
	var lastErr error
	for i := 0; i < 3; i++ {
		buf := make([]byte, 16) // 接口要求 32 位随机标签
		_, _ = rand.Read(buf)
		var r struct {
			DNS  struct{ IP, Geo string } `json:"dns"`
			EDNS struct{ IP, Geo string } `json:"edns"`
		}
		if err := c.getJSON("http://"+hex.EncodeToString(buf)+".edns.ip-api.com/json", &r); err != nil {
			lastErr = err
			continue
		}
		if r.DNS.IP != "" {
			resolvers[r.DNS.IP] = true
		}
		if r.EDNS.IP != "" {
			edns[r.EDNS.IP] = true
		}
	}
	if len(resolvers) == 0 {
		if lastErr == nil {
			lastErr = errors.New("未获取到 DNS 解析器")
		}
		return nil, lastErr
	}
	var ips []string
	for ip := range resolvers {
		ips = append(ips, ip)
	}
	for ip := range edns {
		if !resolvers[ip] {
			ips = append(ips, ip)
		}
	}
	geos := c.batchGeo(ips)
	out := &dnsLeak{}
	for ip := range resolvers {
		out.Resolvers = append(out.Resolvers, geos[ip])
	}
	for ip := range edns {
		out.EDNS = append(out.EDNS, geos[ip])
	}
	return out, nil
}

func (c *checker) batchGeo(ips []string) map[string]geoIP {
	res := map[string]geoIP{}
	for _, ip := range ips {
		res[ip] = geoIP{IP: ip}
	}
	body, _ := json.Marshal(ips)
	resp, err := c.client.Post("http://ip-api.com/batch?lang=zh-CN&fields=status,query,country,countryCode,regionName,isp,as",
		"application/json", bytes.NewReader(body))
	if err != nil {
		return res
	}
	defer resp.Body.Close()
	var arr []geoIP
	if json.NewDecoder(resp.Body).Decode(&arr) == nil {
		for _, g := range arr {
			res[g.IP] = g
		}
	}
	return res
}

type adapterDNS struct {
	Index   int      `json:"index"`
	Alias   string   `json:"alias"`
	GUID    string   `json:"guid"`
	Static4 string   `json:"static4"`
	Static6 string   `json:"static6"`
	Current []string `json:"current"`
}

func ianaOffset(name string) (int, bool) {
	loc, err := time.LoadLocation(name)
	if err != nil {
		return 0, false
	}
	_, off := time.Now().In(loc).Zone()
	return off / 60, true
}

func fmtOffset(min int) string {
	sign := "+"
	if min < 0 {
		sign, min = "-", -min
	}
	if min%60 == 0 {
		return fmt.Sprintf("UTC%s%d", sign, min/60)
	}
	return fmt.Sprintf("UTC%s%d:%02d", sign, min/60, min%60)
}

func isPublicIP(s string) bool {
	ip := net.ParseIP(s)
	return ip != nil && !ip.IsPrivate() && !ip.IsLoopback() && !ip.IsLinkLocalUnicast() && !ip.IsUnspecified()
}

func geoLabel(g geoIP) string {
	parts := []string{g.IP}
	if g.Country != "" {
		parts = append(parts, g.Country+" "+g.Region)
	}
	if g.ISP != "" {
		parts = append(parts, g.ISP)
	}
	return strings.Join(parts, " · ")
}

// ---------- 评估 ----------

func (a *App) runCheck(p ClientProbe) *Report {
	a.setCustomProxy(p.CustomProxy)
	c := newChecker(p.CustomProxy)
	var (
		wg       sync.WaitGroup
		ip       *IPInfo
		ipErr    error
		ipRisk   *IPRisk
		leak     *dnsLeak
		leakErr  error
		v6Res    *ipv6ProbeResult
		aiRes    []aiServiceStatus
		tz       *tzState
		tzErr    error
		lang     *langState
		langErr  error
		adapters []adapterDNS
	)
	wg.Add(8)
	go func() { defer wg.Done(); ip, ipErr = c.lookupIP() }()
	go func() { defer wg.Done(); ipRisk = c.lookupIPRisk() }()
	go func() { defer wg.Done(); leak, leakErr = c.dnsLeakTest() }()
	go func() { defer wg.Done(); v6Res = c.probeIPv6() }()
	go func() { defer wg.Done(); aiRes = c.probeAIServices() }()
	go func() { defer wg.Done(); tz, tzErr = getTzState() }()
	go func() { defer wg.Done(); lang, langErr = getLangState() }()
	go func() { defer wg.Done(); adapters, _ = getAdapterDNS() }()
	wg.Wait()

	if ip != nil && ipRisk != nil {
		ip.Risk = ipRisk
	}

	a.mu.Lock()
	if ip != nil {
		a.lastIP = ip
	}
	a.mu.Unlock()

	bk := loadBackup()
	items := []CheckItem{
		evalIP(ip, ipErr),
		evalAI(aiRes),
		evalDNS(ip, leak, leakErr, adapters, c.proxy),
		evalIPv6(ip, v6Res),
		evalTZ(ip, tz, tzErr, p),
		evalLang(ip, lang, langErr, p),
		evalWebRTC(ip, p),
		evalFingerprint(p),
	}
	total, max := 0, 0
	for i := range items {
		switch items[i].ID {
		case "dns":
			items[i].Backed = bk.DNS != nil
		case "timezone":
			items[i].Backed = bk.Timezone != nil
		case "language":
			items[i].Backed = bk.Language != nil
		}
		if items[i].Status != "unknown" {
			total += items[i].Score
			max += items[i].MaxScore
		}
	}
	score := 0
	if max > 0 {
		score = int(math.Round(float64(total) * 100 / float64(max)))
	}
	return &Report{
		Score: score, Items: items, IP: ip, Proxy: c.proxy, ProxyMode: c.proxyMode, ProxyError: c.proxyErr,
		Platform: runtime.GOOS, Version: appVersion, IsAdmin: isAdmin(), NeedAdminRelaunch: needAdminRelaunch(),
		HasBackup: !bk.empty(), CheckedAt: time.Now().Format("2006-01-02 15:04:05"),
	}
}

func unknownItem(id, name string, max int, err error) CheckItem {
	return CheckItem{ID: id, Name: name, Status: "unknown", Risk: "-", MaxScore: max, Current: "检测失败", Reason: err.Error()}
}

func evalIP(ip *IPInfo, err error) CheckItem {
	const max = 20
	if ip == nil {
		return unknownItem("ip", "出口IP类型", max, err)
	}
	it := CheckItem{ID: "ip", Name: "出口IP类型", MaxScore: max}
	asn := asnNumber(ip.AS)
	cloud, isCloud := hostingASN[asn]
	it.Details = []KV{
		{"出口IP", ip.IP},
		{"位置", strings.TrimSpace(ip.Country + " " + ip.Region + " " + ip.City)},
		{"ASN", ip.AS},
		{"ISP", ip.ISP},
		{"时区", ip.Timezone},
	}
	if ip.Risk != nil {
		it.Details = append(it.Details, KV{"风险标记", strings.Join(ip.Risk.tags(), " · ")})
		if ip.Risk.CompanyType != "" || ip.Risk.ASNType != "" {
			it.Details = append(it.Details, KV{"机构/ASN 类型", strings.Trim(ip.Risk.CompanyType+" / "+ip.Risk.ASNType, " /")})
		}
		if ip.Risk.AbuserLabel != "" {
			it.Details = append(it.Details, KV{"滥用评分", ip.Risk.AbuserLabel})
		}
	}

	isTor := ip.Risk != nil && ip.Risk.IsTor
	isDC := ip.Hosting || isCloud || (ip.Risk != nil && ip.Risk.IsDatacenter)
	isProxyOrVPN := ip.Proxy || (ip.Risk != nil && (ip.Risk.IsVPN || ip.Risk.IsProxy))
	isAbuser := ip.Risk != nil && ip.Risk.IsAbuser

	switch {
	case strings.EqualFold(ip.CountryCode, "CN"):
		it.Status, it.Risk, it.Score = "fail", "高", 0
		it.Current = "中国大陆IP · " + ip.ISP
		it.Reason = "出口没有经过代理，目标网站看到的就是你的真实位置"
	case isTor:
		it.Status, it.Risk, it.Score = "fail", "高", 0
		it.Current = "Tor 出口节点 · " + ip.ISP
		it.Reason = "Tor 出口通常会被 AI 与风控系统直接拦截"
	case isDC:
		name := cloud
		if name == "" {
			name = ip.Org
		}
		it.Status, it.Risk, it.Score = "warn", "中", 10
		it.Current = fmt.Sprintf("%s 机房IP（%s）", name, asn)
		it.Reason = "机房IP比住宅IP更容易被认成代理，需要更换住宅/ISP 代理线路"
	case isProxyOrVPN:
		it.Status, it.Risk, it.Score = "warn", "中", 10
		it.Current = "已被标记为代理/VPN · " + ip.ISP
		it.Reason = "该IP在公开库中被标记为代理出口"
	case isAbuser:
		it.Status, it.Risk, it.Score = "warn", "中", 8
		it.Current = "历史滥用记录较高 · " + ip.ISP
		it.Reason = "风险库记录该IP段滥用比例偏高，容易触发验证或封控"
	default:
		kind := "住宅IP"
		if ip.Mobile {
			kind = "移动网络IP"
		}
		it.Status, it.Risk, it.Score = "pass", "低", max
		it.Current = fmt.Sprintf("%s · %s", kind, ip.ISP)
		it.Reason = "—"
	}
	return it
}

func evalDNS(ip *IPInfo, leak *dnsLeak, err error, adapters []adapterDNS, proxyHost string) CheckItem {
	const max = 25
	var local []KV
	client := detectActiveClient(proxyHost)
	switch client.Kind {
	case "clash-verge":
		local = append(local, KV{"代理客户端", "Clash Verge Rev（点击修改将直接更新 DNS 覆写）"})
	case "mihomo-party":
		local = append(local, KV{"代理客户端", "Mihomo Party（点击修改将直接更新 DNS 配置）"})
	case "clash-nyanpasu":
		local = append(local, KV{"代理客户端", "Clash Nyanpasu（点击修改将直接更新 DNS 配置）"})
	case "flclash":
		local = append(local, KV{"代理客户端", "FlClash（点击修改将直接更新 DNS 配置）"})
	case "v2rayn":
		local = append(local, KV{"代理客户端", "v2rayN（点击修改将更新 guiNConfig.json 并重启生效）"})
	}
	for _, a := range adapters {
		v := strings.Join(a.Current, ", ")
		if v == "" {
			v = "（无）"
		}
		local = append(local, KV{"本机DNS · " + a.Alias, v})
	}
	if leak == nil {
		it := unknownItem("dns", "DNS 泄露", max, err)
		it.Details = local
		it.Fixable = true
		return it
	}
	it := CheckItem{ID: "dns", Name: "DNS 泄露", MaxScore: max}
	exitCC := ""
	if ip != nil {
		exitCC = strings.ToUpper(ip.CountryCode)
	}
	cnHit, foreignMismatch := []geoIP{}, []geoIP{}
	for _, r := range leak.Resolvers {
		it.Details = append(it.Details, KV{"DNS 出口", geoLabel(r)})
		cc := strings.ToUpper(r.CountryCode)
		if cc == "CN" && exitCC != "CN" {
			cnHit = append(cnHit, r)
		} else if exitCC != "" && cc != "" && cc != exitCC {
			foreignMismatch = append(foreignMismatch, r)
		}
	}
	for _, e := range leak.EDNS {
		it.Details = append(it.Details, KV{"EDNS 子网", geoLabel(e)})
		if strings.ToUpper(e.CountryCode) == "CN" && exitCC != "CN" {
			cnHit = append(cnHit, e)
		}
	}
	it.Details = append(it.Details, local...)
	switch {
	case len(cnHit) > 0:
		g := cnHit[0]
		it.Status, it.Risk, it.Score, it.Fixable = "fail", "高", 0, true
		it.Current = strings.TrimSpace(fmt.Sprintf("DNS 出口是 %s %s · %s", g.Country, g.Region, g.ISP))
		it.Reason = "等于直接暴露了你的真实所在地"
	case len(foreignMismatch) > 0:
		g := foreignMismatch[0]
		it.Status, it.Risk, it.Score, it.Fixable = "warn", "中", 12, true
		it.Current = fmt.Sprintf("DNS 出口在%s，与出口IP国家不一致", g.Country)
		it.Reason = "DNS 所在国家和出口IP对不上"
	default:
		g := leak.Resolvers[0]
		it.Status, it.Risk, it.Score = "pass", "低", max
		it.Current = fmt.Sprintf("DNS 出口 %s · %s", g.Country, g.ISP)
		it.Reason = "—"
	}
	return it
}

func evalTZ(ip *IPInfo, tz *tzState, err error, p ClientProbe) CheckItem {
	const max = 20
	if tz == nil {
		return unknownItem("timezone", "时区", max, err)
	}
	if ip == nil || ip.Timezone == "" {
		return unknownItem("timezone", "时区", max, errors.New("无法获取出口IP所在时区"))
	}
	it := CheckItem{ID: "timezone", Name: "时区", MaxScore: max}
	ipOff, ok := ianaOffset(ip.Timezone)
	if !ok {
		return unknownItem("timezone", "时区", max, fmt.Errorf("未知时区 %s", ip.Timezone))
	}
	jsTz := p.TimeZone
	if jsTz == "" {
		jsTz = tz.ID
	}
	it.Details = []KV{
		{"系统时区", fmt.Sprintf("%s（%s）", tz.ID, fmtOffset(tz.Offset))},
		{"浏览器 JS 时区", fmt.Sprintf("%s（%s）", jsTz, fmtOffset(p.TzOffset))},
		{"出口IP时区", fmt.Sprintf("%s（%s）", ip.Timezone, fmtOffset(ipOff))},
	}
	if tzAutoEnabled() {
		it.Details = append(it.Details, KV{"自动设置时区", "开启（会被改回去）"})
	}
	diff := float64(ipOff-tz.Offset) / 60
	if tz.Offset == ipOff {
		it.Status, it.Risk, it.Score = "pass", "低", max
		it.Current = fmt.Sprintf("%s，与IP所在地一致", tz.ID)
		it.Reason = "—"
		if p.TimeZone != "" && p.TzOffset != ipOff {
			it.Reason = "系统已一致；已打开的浏览器需重启后生效"
		}
		return it
	}
	it.Status, it.Risk, it.Score, it.Fixable = "fail", "高", 0, true
	it.Current = fmt.Sprintf("%s，和IP所在地差 %s 小时", tz.ID, trimFloat(math.Abs(diff)))
	it.Reason = "浏览器 JS 能直接读到，和出口IP对不上"
	return it
}

func trimFloat(f float64) string {
	s := fmt.Sprintf("%.1f", f)
	return strings.TrimSuffix(s, ".0")
}

func evalLang(ip *IPInfo, ls *langState, err error, p ClientProbe) CheckItem {
	const max = 15
	if ls == nil {
		return unknownItem("language", "语言", max, err)
	}
	it := CheckItem{ID: "language", Name: "语言", MaxScore: max}
	cc := ""
	if ip != nil {
		cc = ip.CountryCode
	}
	exp := expectedLocale(cc)
	primary := ""
	if len(ls.Tags) > 0 {
		primary = ls.Tags[0]
	}
	jsLang := p.Language
	it.Details = []KV{
		{"系统语言列表", strings.Join(ls.Tags, ", ")},
		{"区域格式", ls.Culture},
		{"显示语言", ls.UI},
		{"navigator.languages", strings.Join(p.Languages, ", ")},
		{"期望首选", exp.Tag},
	}
	var badBrowsers []string
	for _, bl := range detectBrowserLangsFn() {
		v := bl.Primary
		if v == "" {
			v = "跟随系统"
		} else if langPrefix(v) != langPrefix(exp.Tag) {
			badBrowsers = append(badBrowsers, bl.Name)
		}
		it.Details = append(it.Details, KV{"浏览器 · " + bl.Name, v})
	}
	sysOK := langPrefix(primary) == langPrefix(exp.Tag)
	jsOK := jsLang == "" || langPrefix(jsLang) == langPrefix(exp.Tag)
	if sysOK && len(badBrowsers) == 0 {
		it.Status, it.Risk, it.Score = "pass", "低", max
		it.Current = fmt.Sprintf("%s 排第一", primary)
		it.Reason = "—"
		if !jsOK {
			it.Reason = "系统与常用浏览器已一致；内置窗口重启后同步"
		}
		return it
	}
	it.Status, it.Risk, it.Score, it.Fixable = "warn", "中", 5, true
	if sysOK && len(badBrowsers) > 0 {
		it.Current = strings.Join(badBrowsers, " / ") + " 仍为非目标语言"
		it.Reason = "点击修改可同步调整 Chrome / Edge / Safari 语言配置"
		return it
	}
	it.Current = fmt.Sprintf("%s 排第一", primary)
	it.Reason = "请求头 Accept-Language 与浏览器语言配置都会带上"
	return it
}

func evalWebRTC(ip *IPInfo, p ClientProbe) CheckItem {
	const max = 10
	it := CheckItem{ID: "webrtc", Name: "WebRTC", MaxScore: max}
	var pub []string
	for _, s := range p.WebRTCIPs {
		if isPublicIP(s) {
			pub = append(pub, s)
		}
	}
	it.Details = []KV{{"STUN 公网地址", strings.Join(pub, ", ")}}
	if p.WebRTCError != "" {
		it.Details = append(it.Details, KV{"错误", p.WebRTCError})
	}
	var leaked []string
	for _, s := range pub {
		if ip == nil || s != ip.IP {
			leaked = append(leaked, s)
		}
	}
	if len(leaked) > 0 && ip != nil {
		it.Status, it.Risk, it.Score = "fail", "高", 0
		it.Current = "泄露真实IP " + strings.Join(leaked, ", ")
		it.Reason = "WebRTC 的 UDP 流量没走代理，需开启代理 TUN 模式或在浏览器中禁用 WebRTC"
		return it
	}
	it.Status, it.Risk, it.Score = "pass", "低", max
	it.Current = "没有泄露"
	it.Reason = "—"
	return it
}

func evalFingerprint(p ClientProbe) CheckItem {
	const max = 10
	it := CheckItem{ID: "fingerprint", Name: "Canvas/WebGL 指纹", MaxScore: max}
	it.Details = []KV{
		{"WebGL Vendor", p.WebGLVendor},
		{"WebGL Renderer", p.WebGLRenderer},
		{"Canvas Hash", p.CanvasHash},
	}
	r := strings.ToLower(p.WebGLRenderer)
	switch {
	case p.WebGLRenderer == "":
		it.Status, it.Risk, it.Score = "warn", "中", 5
		it.Current = "WebGL 不可用"
		it.Reason = "缺失 WebGL 本身就是少见特征"
	case strings.Contains(r, "swiftshader") || strings.Contains(r, "llvmpipe") || strings.Contains(r, "basic render"):
		it.Status, it.Risk, it.Score = "warn", "中", 5
		it.Current = "软件渲染 " + p.WebGLRenderer
		it.Reason = "软件渲染常见于虚拟机/无头浏览器"
	default:
		it.Status, it.Risk, it.Score = "pass", "低", max
		it.Current = "正常"
		it.Reason = "不用改，乱改反而显得异常"
	}
	return it
}
