package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"
)

type App struct {
	ctx         context.Context
	mu          sync.Mutex
	lastIP      *IPInfo
	customProxy string
	allowClose  bool
	lastUpdate  *UpdateInfo
	updating    bool
}

func NewApp() *App { return &App{} }

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	go cleanupOldUpdate()
}

func (a *App) beforeClose(ctx context.Context) bool {
	a.mu.Lock()
	allow := a.allowClose
	a.mu.Unlock()
	if allow || loadBackup().empty() {
		return false
	}
	runtime.EventsEmit(ctx, "confirm-close")
	return true
}

func (a *App) setCustomProxy(p string) {
	a.mu.Lock()
	a.customProxy = strings.TrimSpace(p)
	a.mu.Unlock()
}

func (a *App) getCustomProxy() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.customProxy
}

type BackupInfo struct {
	HasBackup bool   `json:"hasBackup"`
	Items     []KV   `json:"items"`
	Path      string `json:"path"`
}

// RunCheck 执行全部检测
func (a *App) RunCheck(p ClientProbe) *Report {
	return a.runCheck(p)
}

func (a *App) ip() *IPInfo {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.lastIP
}

// GetRunningBrowsers 返回当前正在运行的受支持浏览器列表
func (a *App) GetRunningBrowsers() []string {
	return getRunningBrowsers()
}

// FixItem 修复单项；option 目前仅 DNS 使用（cloudflare/google/quad9）
func (a *App) FixItem(id, option string, restartBrowsers bool) (string, error) {
	if needAdminRelaunch() {
		return "", errors.New(errNeedAdmin)
	}
	switch id {
	case "dns":
		return fixDNS(option, a.getCustomProxy())
	case "timezone":
		return fixTimezone(a.ip(), restartBrowsers)
	case "language":
		return fixLanguage(a.ip(), restartBrowsers)
	}
	return "", fmt.Errorf("%s 不支持自动修复", id)
}

// RestoreItem 把单项恢复到修改前
func (a *App) RestoreItem(id string, restartBrowsers bool) (string, error) {
	if needAdminRelaunch() {
		return "", errors.New(errNeedAdmin)
	}
	b := loadBackup()
	var err error
	switch id {
	case "dns":
		err = restoreDNS(b)
	case "timezone":
		err = restoreTimezone(b, restartBrowsers)
	case "language":
		err = restoreLanguage(b, restartBrowsers)
	default:
		return "", fmt.Errorf("%s 没有可恢复的备份", id)
	}
	if serr := saveBackup(b); serr != nil && err == nil {
		err = serr
	}
	if err != nil {
		return "", err
	}
	return "已恢复到修改前的配置", nil
}

// RestoreAll 一键恢复全部
func (a *App) RestoreAll(restartBrowsers bool) (string, error) {
	b := loadBackup()
	if b.empty() {
		return "没有需要恢复的配置", nil
	}
	if needAdminRelaunch() {
		return "", errors.New(errNeedAdmin)
	}
	var errs []string
	if err := restoreDNS(b); err != nil {
		errs = append(errs, "DNS: "+err.Error())
	}
	tzRestart := restartBrowsers && b.Language == nil
	if err := restoreTimezone(b, tzRestart); err != nil {
		errs = append(errs, "时区: "+err.Error())
	}
	if err := restoreLanguage(b, restartBrowsers); err != nil {
		errs = append(errs, "语言: "+err.Error())
	}
	if err := saveBackup(b); err != nil {
		errs = append(errs, err.Error())
	}
	if len(errs) > 0 {
		return "", errors.New(strings.Join(errs, "；"))
	}
	return "已全部恢复到修改前的配置", nil
}

// ConfirmClose 确认关闭窗口（可选在退出前一键恢复原配置）
func (a *App) ConfirmClose(restoreFirst, restartBrowsers bool) error {
	if restoreFirst {
		if _, err := a.RestoreAll(restartBrowsers); err != nil {
			return err
		}
	}
	a.mu.Lock()
	a.allowClose = true
	a.mu.Unlock()
	runtime.Quit(a.ctx)
	return nil
}

// GetBackupInfo 返回当前备份内容
func (a *App) GetBackupInfo() BackupInfo {
	b := loadBackup()
	info := BackupInfo{HasBackup: !b.empty(), Path: backupPath()}
	if b.DNS != nil {
		var parts []string
		if b.DNS.ClashVerge != nil {
			parts = append(parts, "Clash Verge：原始 DNS 覆写配置")
		}
		if b.DNS.MihomoClient != nil {
			parts = append(parts, b.DNS.MihomoClient.Name+"：原始 DNS 配置")
		}
		if b.DNS.V2rayN != nil {
			parts = append(parts, "v2rayN：原始 guiNConfig.json DNS 配置")
		}
		for _, ad := range b.DNS.Adapters {
			v := strings.Join(ad.Current, ", ")
			if ad.Static4 == "" && ad.Static6 == "" {
				v = "自动获取（DHCP）" + prefixIf(v, " · ")
			}
			parts = append(parts, ad.Alias+"："+v)
		}
		info.Items = append(info.Items, KV{"DNS · " + b.DNSAt, strings.Join(parts, "\n")})
	}
	if b.Timezone != nil {
		v := b.Timezone.ID
		if b.Timezone.AutoStart == 3 {
			v += "（自动设置时区：开）"
		}
		info.Items = append(info.Items, KV{"时区 · " + b.TZAt, v})
	}
	if b.Language != nil {
		culture := b.Language.Culture
		if culture == "" && b.Language.Intl != nil {
			culture = b.Language.Intl["LocaleName"]
		}
		summary := strings.Join(b.Language.Tags, ", ") + " · 区域格式 " + culture
		if b.Language.Intl != nil && b.Language.Intl["sShortDate"] != "" {
			summary += "（" + b.Language.Intl["sShortDate"] + "）"
		}
		var bNames []string
		for _, bb := range b.Language.Browsers {
			bNames = append(bNames, bb.Name)
		}
		if b.Language.Safari != nil {
			bNames = append(bNames, "Safari")
		}
		if len(bNames) > 0 {
			summary += "\n浏览器：" + strings.Join(bNames, "、")
		}
		info.Items = append(info.Items, KV{"语言 · " + b.LangAt, summary})
	}
	return info
}

func prefixIf(s, p string) string {
	if s == "" {
		return ""
	}
	return p + s
}

// CheckUpdate 检查 GitHub 最新版本
func (a *App) CheckUpdate() UpdateInfo {
	info := checkForUpdate(a.getCustomProxy())
	if info.Error == "" {
		a.mu.Lock()
		cp := info
		a.lastUpdate = &cp
		a.mu.Unlock()
	}
	return info
}

// ApplyUpdate 下载并安装当前系统对应的最新 Release 更新包
func (a *App) ApplyUpdate() error {
	a.mu.Lock()
	if a.updating {
		a.mu.Unlock()
		return errors.New("正在更新中，请稍候")
	}
	if a.lastUpdate == nil || !a.lastUpdate.HasUpdate || !a.lastUpdate.CanSelfUpdate || a.lastUpdate.AssetURL == "" {
		a.mu.Unlock()
		return errors.New("当前没有可自动安装的更新，请先检查更新或前往发布页下载")
	}
	info := *a.lastUpdate
	a.updating = true
	customProxy := a.customProxy
	a.mu.Unlock()

	success := false
	defer func() {
		a.mu.Lock()
		a.updating = false
		if success {
			a.allowClose = true
		}
		a.mu.Unlock()
	}()

	c := newChecker(customProxy)
	tr := &http.Transport{
		Proxy:                 c.proxyFn,
		DisableKeepAlives:     true,
		ResponseHeaderTimeout: 30 * time.Second,
	}
	defer tr.CloseIdleConnections()

	dlClient := &http.Client{
		Transport: tr,
		Timeout:   10 * time.Minute,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 10 {
				return errors.New("下载重定向次数过多")
			}
			if !isTrustedUpdateURL(req.URL.String()) {
				return fmt.Errorf("拒绝跳转到非信任地址: %s", req.URL.Host)
			}
			return nil
		},
	}

	ctx, cancel := context.WithTimeout(a.ctx, 10*time.Minute)
	defer cancel()

	err := performSelfUpdate(ctx, dlClient, info, func(p UpdateProgress) {
		runtime.EventsEmit(a.ctx, "update-progress", p)
	})
	if err != nil {
		return err
	}
	success = true
	a.mu.Lock()
	a.allowClose = true
	a.mu.Unlock()
	runtime.Quit(a.ctx)
	return nil
}

// OpenURL 用系统默认浏览器打开指定 https 链接
func (a *App) OpenURL(raw string) error {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || !strings.EqualFold(u.Scheme, "https") || u.Host == "" {
		return errors.New("无效的链接地址")
	}
	runtime.BrowserOpenURL(a.ctx, u.String())
	return nil
}

func (a *App) IsAdmin() bool { return isAdmin() }

func (a *App) NeedAdminRelaunch() bool { return needAdminRelaunch() }

// RelaunchAsAdmin 以管理员身份重新启动
func (a *App) RelaunchAsAdmin() error {
	if err := relaunchAsAdmin(); err != nil {
		return err
	}
	a.mu.Lock()
	a.allowClose = true
	a.mu.Unlock()
	runtime.Quit(a.ctx)
	return nil
}
