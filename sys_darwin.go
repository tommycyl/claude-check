//go:build darwin

package main

import (
	"bytes"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"time"
)

func runCmd(name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...)
	var out, errb bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errb
	err := cmd.Run()
	s := strings.TrimSpace(out.String())
	if err != nil {
		msg := strings.TrimSpace(errb.String())
		if msg == "" {
			msg = err.Error()
		}
		return s, errors.New(msg)
	}
	return s, nil
}

func runAdminShell(script string) (string, error) {
	if os.Geteuid() == 0 {
		return runCmd("sh", "-c", script)
	}
	cmd := exec.Command("osascript",
		"-e", "on run argv",
		"-e", "do shell script (item 1 of argv) with administrator privileges",
		"-e", "end run",
		script,
	)
	var out, errb bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errb
	err := cmd.Run()
	s := strings.TrimSpace(out.String())
	if err != nil {
		msg := strings.TrimSpace(errb.String())
		if strings.Contains(msg, "User canceled") || strings.Contains(msg, "-128") {
			return "", errors.New("已取消管理员授权")
		}
		if msg == "" {
			msg = err.Error()
		}
		return s, errors.New(msg)
	}
	return s, nil
}

func isAdmin() bool {
	return os.Geteuid() == 0
}

func needAdminRelaunch() bool {
	return false
}

func relaunchAsAdmin() error {
	return errors.New("macOS 会在修改系统设置时自动弹出授权窗口，无需重启")
}

// systemProxy 读取 macOS 系统代理（scutil --proxy），让检测流量和浏览器走同一条路。
func systemProxy() (func(*http.Request) (*url.URL, error), string) {
	out, err := runCmd("scutil", "--proxy")
	if err != nil {
		return http.ProxyFromEnvironment, ""
	}
	rawURL, host := parseScutilProxy(out)
	if rawURL == "" {
		return http.ProxyFromEnvironment, ""
	}
	u, err := url.Parse(rawURL)
	if err != nil {
		return http.ProxyFromEnvironment, ""
	}
	return http.ProxyURL(u), host
}

// tzAutoStart 返回“自动设置时区”状态：3=开启，4=关闭，-1=未知
func tzAutoStart() int {
	out, err := runCmd("defaults", "read", "/Library/Preferences/com.apple.timezone.auto", "Active")
	if err != nil {
		msg := err.Error()
		if strings.Contains(msg, "does not exist") {
			return 4
		}
		return -1
	}
	switch strings.TrimSpace(out) {
	case "1", "true", "YES":
		return 3
	case "0", "false", "NO":
		return 4
	default:
		return -1
	}
}

func tzAutoEnabled() bool {
	return tzAutoStart() == 3
}

func getTzState() (*tzState, error) {
	var id string
	if link, err := os.Readlink("/etc/localtime"); err == nil {
		id = extractZoneFromLocaltime(link)
	}
	if id == "" {
		if out, err := runCmd("systemsetup", "-gettimezone"); err == nil {
			id = strings.TrimSpace(strings.TrimPrefix(out, "Time Zone:"))
		}
	}
	if id == "" {
		return nil, errors.New("无法读取 macOS 当前时区")
	}
	off, ok := ianaOffset(id)
	if !ok {
		_, sec := time.Now().Zone()
		off = sec / 60
	}
	return &tzState{ID: id, Name: id, Offset: off}, nil
}

func getLangState() (*langState, error) {
	out, err := runCmd("defaults", "read", "NSGlobalDomain", "AppleLanguages")
	if err != nil {
		return nil, err
	}
	tags := parseAppleLanguages(out)
	culture, _ := runCmd("defaults", "read", "NSGlobalDomain", "AppleLocale")
	return &langState{Tags: tags, Culture: culture}, nil
}

func getAdapterDNS() ([]adapterDNS, error) {
	out, err := runCmd("networksetup", "-listnetworkserviceorder")
	if err != nil {
		return nil, err
	}
	services := parseNetworkServiceOrder(out)
	scutilOut, _ := runCmd("scutil", "--dns")

	var adapters []adapterDNS
	for i, svc := range services {
		if svc.Device == "" {
			continue
		}
		ifOut, err := runCmd("ifconfig", svc.Device)
		if err != nil || !strings.Contains(ifOut, "status: active") {
			continue
		}
		dnsOut, err := runCmd("networksetup", "-getdnsservers", svc.Name)
		if err != nil {
			continue
		}
		s4, s6, all := parseNetworksetupDNS(dnsOut)
		cur := all
		if len(cur) == 0 {
			cur = parseScutilDNS(scutilOut, svc.Device)
		}
		adapters = append(adapters, adapterDNS{
			Index:   i + 1,
			Alias:   svc.Name,
			GUID:    svc.Device,
			Static4: s4,
			Static6: s6,
			Current: cur,
		})
	}
	return adapters, nil
}

func darwinSetDNSScript(service string, servers []string) string {
	var parts []string
	parts = append(parts, "networksetup", "-setdnsservers", shQuote(service))
	if len(servers) == 0 {
		parts = append(parts, "Empty")
	} else {
		for _, s := range servers {
			parts = append(parts, shQuote(s))
		}
	}
	return strings.Join(parts, " ")
}

const darwinFlushDNSCmd = "dscacheutil -flushcache; killall -HUP mDNSResponder 2>/dev/null || true"

func applyDNS(adapters []adapterDNS, servers []string) error {
	var cmds []string
	for _, a := range adapters {
		cmds = append(cmds, darwinSetDNSScript(a.Alias, servers))
	}
	cmds = append(cmds, darwinFlushDNSCmd)
	_, err := runAdminShell(strings.Join(cmds, "\n"))
	return err
}

func applyRestoreDNS(adapters []adapterDNS) error {
	var cmds []string
	for _, a := range adapters {
		static := append(splitServers(a.Static4), splitServers(a.Static6)...)
		cmds = append(cmds, darwinSetDNSScript(a.Alias, static))
	}
	cmds = append(cmds, darwinFlushDNSCmd)
	_, err := runAdminShell(strings.Join(cmds, "\n"))
	return err
}

func darwinSetZoneScript(iana string) string {
	q := shQuote(iana)
	return fmt.Sprintf(`if ! systemsetup -settimezone %s >/dev/null 2>&1; then
  if [ -e "/var/db/timezone/zoneinfo/"%s ]; then
    ln -sf "/var/db/timezone/zoneinfo/"%s /etc/localtime
  else
    ln -sf "/usr/share/zoneinfo/"%s /etc/localtime
  fi
fi`, q, q, q, q)
}

func applyTimezone(iana string) (string, error) {
	if !isValidIANA(iana) {
		return "", fmt.Errorf("无效时区 %s", iana)
	}
	if _, ok := ianaOffset(iana); !ok {
		return "", fmt.Errorf("未知时区 %s", iana)
	}
	script := "defaults write /Library/Preferences/com.apple.timezone.auto Active -bool NO\n" +
		darwinSetZoneScript(iana)
	if _, err := runAdminShell(script); err != nil {
		return "", err
	}
	return fmt.Sprintf("系统时区已改为 %s，已关闭自动设置时区。浏览器需重启后生效", iana), nil
}

func applyRestoreTimezone(bk *TZBackup) error {
	if !isValidIANA(bk.ID) {
		return fmt.Errorf("备份中的时区格式无效: %s", bk.ID)
	}
	script := darwinSetZoneScript(bk.ID)
	if bk.AutoStart == 3 {
		script += "\ndefaults write /Library/Preferences/com.apple.timezone.auto Active -bool YES"
	}
	_, err := runAdminShell(script)
	return err
}

func applyLanguage(exp locale, cur *langState) (string, error) {
	order := []string{exp.Tag}
	for _, t := range cur.Tags {
		if !strings.EqualFold(t, exp.Tag) {
			order = append(order, t)
		}
	}
	args := append([]string{"write", "NSGlobalDomain", "AppleLanguages", "-array"}, order...)
	if _, err := runCmd("defaults", args...); err != nil {
		return "", err
	}
	macLocale := toMacLocale(exp.Tag)
	if _, err := runCmd("defaults", "write", "NSGlobalDomain", "AppleLocale", "-string", macLocale); err != nil {
		return "", err
	}
	return fmt.Sprintf("已将 %s 设为首选语言，区域格式改为 %s。浏览器和已打开的应用需重启后生效", exp.Tag, macLocale), nil
}

func applyRestoreLanguage(bk *LangBackup) error {
	if len(bk.Tags) > 0 {
		args := append([]string{"write", "NSGlobalDomain", "AppleLanguages", "-array"}, bk.Tags...)
		if _, err := runCmd("defaults", args...); err != nil {
			return err
		}
	}
	if bk.Culture != "" {
		if _, err := runCmd("defaults", "write", "NSGlobalDomain", "AppleLocale", "-string", bk.Culture); err != nil {
			return err
		}
	}
	return nil
}
