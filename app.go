package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/wailsapp/wails/v2/pkg/runtime"
)

type App struct {
	ctx    context.Context
	mu     sync.Mutex
	lastIP *IPInfo
}

func NewApp() *App { return &App{} }

func (a *App) startup(ctx context.Context) { a.ctx = ctx }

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

// FixItem 修复单项；option 目前仅 DNS 使用（cloudflare/google/quad9）
func (a *App) FixItem(id, option string) (string, error) {
	if needAdminRelaunch() {
		return "", errors.New(errNeedAdmin)
	}
	switch id {
	case "dns":
		return fixDNS(option)
	case "timezone":
		return fixTimezone(a.ip())
	case "language":
		return fixLanguage(a.ip())
	}
	return "", fmt.Errorf("%s 不支持自动修复", id)
}

// RestoreItem 把单项恢复到修改前
func (a *App) RestoreItem(id string) (string, error) {
	if needAdminRelaunch() {
		return "", errors.New(errNeedAdmin)
	}
	b := loadBackup()
	var err error
	switch id {
	case "dns":
		err = restoreDNS(b)
	case "timezone":
		err = restoreTimezone(b)
	case "language":
		err = restoreLanguage(b)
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
func (a *App) RestoreAll() (string, error) {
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
	if err := restoreTimezone(b); err != nil {
		errs = append(errs, "时区: "+err.Error())
	}
	if err := restoreLanguage(b); err != nil {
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

// GetBackupInfo 返回当前备份内容
func (a *App) GetBackupInfo() BackupInfo {
	b := loadBackup()
	info := BackupInfo{HasBackup: !b.empty(), Path: backupPath()}
	if b.DNS != nil {
		var parts []string
		if b.DNS.ClashVerge != nil {
			parts = append(parts, "Clash Verge：原始 DNS 覆写配置")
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

func (a *App) IsAdmin() bool { return isAdmin() }

func (a *App) NeedAdminRelaunch() bool { return needAdminRelaunch() }

// RelaunchAsAdmin 以管理员身份重新启动
func (a *App) RelaunchAsAdmin() error {
	if err := relaunchAsAdmin(); err != nil {
		return err
	}
	runtime.Quit(a.ctx)
	return nil
}
