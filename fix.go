package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const errNeedAdmin = "NEED_ADMIN"

type DNSBackup struct {
	Adapters     []adapterDNS        `json:"adapters,omitempty"`
	ClashVerge   *ClashVergeBackup   `json:"clashVerge,omitempty"`
	MihomoClient *MihomoClientBackup `json:"mihomoClient,omitempty"`
	V2rayN       *V2rayNBackup       `json:"v2rayN,omitempty"`
}

type TZBackup struct {
	ID        string `json:"id"`
	AutoStart int    `json:"autoStart"`
}

type LangBackup struct {
	Tags          []string          `json:"tags"`
	Culture       string            `json:"culture"`
	Geo           int               `json:"geo"`
	CultureOptOut *bool             `json:"cultureOptOut,omitempty"`
	Intl          map[string]string `json:"intl,omitempty"`
	Browsers      []BrowserBackup   `json:"browsers,omitempty"`
	Safari        *SafariLangBackup `json:"safari,omitempty"`
}

// Backup 只记录“第一次修改前”的原始配置，重复修复不会覆盖
type Backup struct {
	DNS      *DNSBackup  `json:"dns,omitempty"`
	DNSAt    string      `json:"dnsAt,omitempty"`
	Timezone *TZBackup   `json:"timezone,omitempty"`
	TZAt     string      `json:"tzAt,omitempty"`
	Language *LangBackup `json:"language,omitempty"`
	LangAt   string      `json:"langAt,omitempty"`
}

func (b *Backup) empty() bool {
	return b.DNS == nil && b.Timezone == nil && b.Language == nil
}

func backupPath() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		dir = "."
	}
	return filepath.Join(dir, "claude-check", "backup.json")
}

func loadBackup() *Backup {
	b := &Backup{}
	data, err := os.ReadFile(backupPath())
	if err == nil {
		_ = json.Unmarshal(data, b)
	}
	return b
}

func saveBackup(b *Backup) error {
	p := backupPath()
	if b.empty() {
		err := os.Remove(p)
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	data, _ := json.MarshalIndent(b, "", "  ")
	return os.WriteFile(p, data, 0o600)
}

func now() string { return time.Now().Format("2006-01-02 15:04:05") }

var dnsPresets = map[string][]string{
	"cloudflare": {"1.1.1.1", "1.0.0.1", "2606:4700:4700::1111", "2606:4700:4700::1001"},
	"google":     {"8.8.8.8", "8.8.4.4", "2001:4860:4860::8888", "2001:4860:4860::8844"},
	"quad9":      {"9.9.9.9", "149.112.112.112", "2620:fe::fe", "2620:fe::9"},
}

func splitServers(s string) []string {
	f := strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' || r == ';' })
	var out []string
	for _, x := range f {
		if x = strings.TrimSpace(x); x != "" {
			out = append(out, x)
		}
	}
	return out
}

// ---------- DNS ----------

func selectProxyClient(proxyHost, clashDir string, clashRunning bool, v2 *v2rayNEnv) string {
	hasClash := clashDir != ""
	hasV2 := v2 != nil
	switch {
	case hasClash && !hasV2:
		return "clash-verge"
	case hasV2 && !hasClash:
		return "v2rayn"
	case hasClash && hasV2:
		if v2.Running && !clashRunning {
			return "v2rayn"
		}
		if clashRunning && !v2.Running {
			return "clash-verge"
		}
		if strings.HasSuffix(proxyHost, ":10808") || strings.HasSuffix(proxyHost, ":10809") {
			return "v2rayn"
		}
		return "clash-verge"
	default:
		return ""
	}
}

type activeProxyClient struct {
	Kind     string
	ClashDir string
	Mihomo   *mihomoClientEnv
	V2rayN   *v2rayNEnv
}

func chooseActiveClient(proxyHost, clashDir string, clashRunning bool, mihomos []*mihomoClientEnv, v2 *v2rayNEnv) activeProxyClient {
	isV2Port := strings.HasSuffix(proxyHost, ":10808") || strings.HasSuffix(proxyHost, ":10809")
	isClashPort := strings.HasSuffix(proxyHost, ":7897") || strings.HasSuffix(proxyHost, ":7890")

	if isV2Port && v2 != nil && v2.Running {
		return activeProxyClient{Kind: "v2rayn", V2rayN: v2}
	}
	if isClashPort && clashRunning && clashDir != "" {
		return activeProxyClient{Kind: "clash-verge", ClashDir: clashDir}
	}
	if clashRunning && clashDir != "" && (v2 == nil || !v2.Running) {
		return activeProxyClient{Kind: "clash-verge", ClashDir: clashDir}
	}
	for _, m := range mihomos {
		if m != nil && m.Running {
			return activeProxyClient{Kind: m.Kind, Mihomo: m}
		}
	}
	if clashRunning && clashDir != "" {
		return activeProxyClient{Kind: "clash-verge", ClashDir: clashDir}
	}
	if v2 != nil && v2.Running {
		return activeProxyClient{Kind: "v2rayn", V2rayN: v2}
	}

	if isV2Port && v2 != nil {
		return activeProxyClient{Kind: "v2rayn", V2rayN: v2}
	}
	if isClashPort && clashDir != "" {
		return activeProxyClient{Kind: "clash-verge", ClashDir: clashDir}
	}
	if clashDir != "" {
		return activeProxyClient{Kind: "clash-verge", ClashDir: clashDir}
	}
	for _, m := range mihomos {
		if m != nil {
			return activeProxyClient{Kind: m.Kind, Mihomo: m}
		}
	}
	if v2 != nil {
		return activeProxyClient{Kind: "v2rayn", V2rayN: v2}
	}
	return activeProxyClient{}
}

func detectActiveClient(proxyHost string) activeProxyClient {
	clashDir := detectClashVergeFn()
	clashRunning := clashDir != "" && isClashRunningFn(clashDir)
	mihomos := detectMihomoClientsFn()
	v2 := detectV2rayNFn()
	return chooseActiveClient(proxyHost, clashDir, clashRunning, mihomos, v2)
}

func fixDNS(preset, customProxy string) (string, error) {
	proxyHost := ""
	if strings.TrimSpace(customProxy) != "" {
		if _, cp, err := parseProxySpec(customProxy); err == nil {
			proxyHost = cp
		}
	}
	if proxyHost == "" {
		_, proxyHost = systemProxy()
	}
	client := detectActiveClient(proxyHost)
	kind, dir, v2 := client.Kind, client.ClashDir, client.V2rayN
	label := clashDNSPresetLabels[preset]
	if label == "" {
		label = clashDNSPresetLabels["cloudflare"]
	}

	if kind == "clash-verge" {
		b := loadBackup()
		hadDNS := b.DNS != nil
		hadClash := b.DNS != nil && b.DNS.ClashVerge != nil
		var cvBk *ClashVergeBackup
		if !hadClash {
			var err error
			cvBk, err = backupClashVerge(dir)
			if err != nil {
				return "", err
			}
			if !hadDNS {
				b.DNS, b.DNSAt = &DNSBackup{}, now()
			}
			b.DNS.ClashVerge = cvBk
			if err := saveBackup(b); err != nil {
				return "", fmt.Errorf("保存备份失败: %w", err)
			}
		}
		reloaded, err := applyClashVergeDNS(dir, preset)
		if err != nil {
			if !hadClash {
				_, _ = restoreClashVergeBackup(cvBk)
				if !hadDNS {
					b.DNS, b.DNSAt = nil, ""
				} else {
					b.DNS.ClashVerge = nil
				}
				_ = saveBackup(b)
			}
			return "", err
		}
		if reloaded {
			return fmt.Sprintf("已将 Clash Verge DNS 覆写设为 %s（DoH + Fake-IP + 尊重规则）并热重载生效", label), nil
		}
		return fmt.Sprintf("已写入 Clash Verge DNS 覆写（%s）；未检测到运行中的内核，请重启 Clash Verge 后重新检测", label), nil
	}

	if client.Mihomo != nil {
		env := client.Mihomo
		b := loadBackup()
		hadDNS := b.DNS != nil
		hadMihomo := b.DNS != nil && b.DNS.MihomoClient != nil
		var mBk *MihomoClientBackup
		if !hadMihomo {
			var err error
			mBk, err = backupMihomoClient(env)
			if err != nil {
				return "", err
			}
			if !hadDNS {
				b.DNS, b.DNSAt = &DNSBackup{}, now()
			}
			b.DNS.MihomoClient = mBk
			if err := saveBackup(b); err != nil {
				return "", fmt.Errorf("保存备份失败: %w", err)
			}
		}
		reloaded, err := applyMihomoClientDNS(env, preset)
		if err != nil {
			if !hadMihomo {
				_, _ = restoreMihomoClientBackup(mBk)
				if !hadDNS {
					b.DNS, b.DNSAt = nil, ""
				} else {
					b.DNS.MihomoClient = nil
				}
				_ = saveBackup(b)
			}
			return "", err
		}
		if reloaded {
			return fmt.Sprintf("已将 %s DNS 设为 %s（DoH + Fake-IP）并热重载生效", env.Name, label), nil
		}
		return fmt.Sprintf("已写入 %s DNS 配置（%s）；未检测到运行中的内核，请重启 %s 后重新检测", env.Name, label, env.Name), nil
	}

	if kind == "v2rayn" {
		b := loadBackup()
		hadDNS := b.DNS != nil
		hadV2 := b.DNS != nil && b.DNS.V2rayN != nil
		v2Bk, restarted, err := applyV2rayNWithBackup(v2, preset, !hadV2)
		if err != nil {
			return "", err
		}
		if !hadV2 {
			if !hadDNS {
				b.DNS, b.DNSAt = &DNSBackup{}, now()
			}
			b.DNS.V2rayN = v2Bk
			if err := saveBackup(b); err != nil {
				_, _ = restoreV2rayNBackup(v2Bk)
				return "", fmt.Errorf("保存备份失败: %w", err)
			}
		}
		if restarted {
			return fmt.Sprintf("已将 v2rayN 远程 DNS 设为 %s（DoH + FakeIP）并自动重启生效", label), nil
		}
		return fmt.Sprintf("已将 v2rayN 远程 DNS 设为 %s（DoH + FakeIP）；请启动 v2rayN 后重新检测", label), nil
	}

	if needAdminRelaunch() {
		return "", errors.New(errNeedAdmin)
	}
	servers, ok := dnsPresets[preset]
	if !ok {
		servers = dnsPresets["cloudflare"]
	}
	adapters, err := getAdapterDNS()
	if err != nil {
		return "", err
	}
	if len(adapters) == 0 {
		return "", errors.New("没有找到已连接的网络接口")
	}
	b := loadBackup()
	created := b.DNS == nil
	if created {
		b.DNS, b.DNSAt = &DNSBackup{Adapters: adapters}, now()
		if err := saveBackup(b); err != nil {
			return "", fmt.Errorf("保存备份失败: %w", err)
		}
	}
	if err := applyDNS(adapters, servers); err != nil {
		if created {
			b.DNS, b.DNSAt = nil, ""
			_ = saveBackup(b)
		}
		return "", err
	}
	return fmt.Sprintf("已将 %d 个网络接口的 DNS 改为 %s", len(adapters), strings.Join(servers[:2], " / ")), nil
}

func restoreDNS(b *Backup) error {
	if b.DNS == nil {
		return nil
	}
	if len(b.DNS.Adapters) > 0 && needAdminRelaunch() {
		return errors.New(errNeedAdmin)
	}
	if b.DNS.ClashVerge != nil {
		if _, err := restoreClashVergeBackup(b.DNS.ClashVerge); err != nil {
			return err
		}
	}
	if b.DNS.MihomoClient != nil {
		if _, err := restoreMihomoClientBackup(b.DNS.MihomoClient); err != nil {
			return err
		}
	}
	if b.DNS.V2rayN != nil {
		if _, err := restoreV2rayNBackup(b.DNS.V2rayN); err != nil {
			return err
		}
	}
	if len(b.DNS.Adapters) > 0 {
		if err := applyRestoreDNS(b.DNS.Adapters); err != nil {
			return err
		}
	}
	b.DNS, b.DNSAt = nil, ""
	return nil
}

// ---------- 时区 ----------

func fixTimezone(ip *IPInfo, restartBrowsers bool) (string, error) {
	if ip == nil || ip.Timezone == "" {
		return "", errors.New("请先完成检测，获取出口IP所在时区")
	}
	cur, err := getTzState()
	if err != nil {
		return "", err
	}
	b := loadBackup()
	created := b.Timezone == nil
	if created {
		b.Timezone, b.TZAt = &TZBackup{ID: cur.ID, AutoStart: tzAutoStart()}, now()
		if err := saveBackup(b); err != nil {
			return "", fmt.Errorf("保存备份失败: %w", err)
		}
	}
	msg, err := applyTimezone(ip.Timezone)
	if err != nil {
		if created {
			b.Timezone, b.TZAt = nil, ""
			_ = saveBackup(b)
		}
		return "", err
	}
	if restartBrowsers {
		if restarted := syncBrowsersTimezoneOpt(true); len(restarted) > 0 {
			msg = strings.TrimSuffix(msg, "。浏览器需重启后生效") + "；已同步重启 " + strings.Join(restarted, "、") + " 以生效"
		}
	} else if len(getRunningBrowsers()) > 0 {
		msg = strings.TrimSuffix(msg, "。浏览器需重启后生效") + "（未重启浏览器，手动重启后生效）"
	}
	return msg, nil
}

func restoreTimezone(b *Backup, restartBrowsers bool) error {
	if b.Timezone == nil {
		return nil
	}
	if err := applyRestoreTimezone(b.Timezone); err != nil {
		return err
	}
	syncBrowsersTimezoneOpt(restartBrowsers)
	b.Timezone, b.TZAt = nil, ""
	return nil
}

// ---------- 语言 ----------

func fixLanguage(ip *IPInfo, restartBrowsers bool) (string, error) {
	if ip == nil {
		return "", errors.New("请先完成检测，获取出口IP所在国家")
	}
	exp := expectedLocale(ip.CountryCode)
	cur, err := getLangState()
	if err != nil {
		return "", err
	}
	b := loadBackup()
	created := b.Language == nil
	needBrowserBk := created || (len(b.Language.Browsers) == 0 && b.Language.Safari == nil)
	if created {
		b.Language, b.LangAt = &LangBackup{
			Tags:          cur.Tags,
			Culture:       cur.Culture,
			Geo:           cur.Geo,
			CultureOptOut: cur.CultureOptOut,
			Intl:          cur.Intl,
		}, now()
		if err := saveBackup(b); err != nil {
			return "", fmt.Errorf("保存备份失败: %w", err)
		}
	}
	msg, err := applyLanguage(exp, cur)
	if err != nil {
		if created {
			b.Language, b.LangAt = nil, ""
			_ = saveBackup(b)
		}
		return "", err
	}

	bBackups, safariBk, updatedBrowsers, restartedBrowsers, skippedBrowsers, berr := applyBrowsersLanguageOpt(exp.Tag, cur.Tags, needBrowserBk, restartBrowsers)
	if needBrowserBk && (len(bBackups) > 0 || safariBk != nil) {
		b.Language.Browsers = bBackups
		b.Language.Safari = safariBk
		if serr := saveBackup(b); serr != nil && berr == nil {
			berr = serr
		}
	}
	if berr != nil {
		return "", berr
	}
	if len(updatedBrowsers) > 0 {
		msg = fmt.Sprintf("已将系统及 %s 首选语言设为 %s", strings.Join(updatedBrowsers, "、"), exp.Tag)
		if len(restartedBrowsers) > 0 {
			msg += "，已重启 " + strings.Join(restartedBrowsers, "、") + " 生效"
		}
	}
	if len(skippedBrowsers) > 0 {
		msg += "（" + strings.Join(skippedBrowsers, "、") + " 运行中已跳过，关闭后重试或开启同步重启）"
	}
	return msg, nil
}

func restoreLanguage(b *Backup, restartBrowsers bool) error {
	if b.Language == nil {
		return nil
	}
	if err := applyRestoreLanguage(b.Language); err != nil {
		return err
	}
	if _, _, err := restoreBrowsersLanguageOpt(b.Language.Browsers, b.Language.Safari, restartBrowsers); err != nil {
		return err
	}
	b.Language, b.LangAt = nil, ""
	return nil
}
