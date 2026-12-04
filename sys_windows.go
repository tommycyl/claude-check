//go:build windows

package main

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"syscall"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// runPS 以隐藏窗口运行一段 PowerShell 脚本，返回标准输出。
func runPS(script string) (string, error) {
	full := "$ErrorActionPreference='Stop';$ProgressPreference='SilentlyContinue';" +
		"[Console]::OutputEncoding=[System.Text.Encoding]::UTF8;\n" +
		"try {\n" + script + "\n} catch { [Console]::Out.WriteLine('__ERR__' + $_.Exception.Message); exit 1 }"
	u := utf16.Encode([]rune(full))
	b := make([]byte, len(u)*2)
	for i, v := range u {
		binary.LittleEndian.PutUint16(b[i*2:], v)
	}
	cmd := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass",
		"-EncodedCommand", base64.StdEncoding.EncodeToString(b))
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	var out, errb bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errb
	err := cmd.Run()
	s := strings.TrimSpace(out.String())
	if i := strings.Index(s, "__ERR__"); i >= 0 {
		return "", errors.New(strings.TrimSpace(s[i+7:]))
	}
	if err != nil {
		msg := cleanCLIXML(errb.String())
		if msg == "" {
			msg = err.Error()
		}
		return s, errors.New(msg)
	}
	return s, nil
}

var clixmlErr = regexp.MustCompile(`<S S="Error">(.*?)</S>`)

func cleanCLIXML(s string) string {
	if !strings.Contains(s, "CLIXML") {
		return strings.TrimSpace(s)
	}
	var parts []string
	for _, m := range clixmlErr.FindAllStringSubmatch(s, -1) {
		parts = append(parts, strings.ReplaceAll(m[1], "_x000D__x000A_", ""))
	}
	return strings.TrimSpace(strings.Join(parts, " "))
}

func psQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}

func psArray(items []string) string {
	q := make([]string, len(items))
	for i, s := range items {
		q[i] = psQuote(s)
	}
	return "@(" + strings.Join(q, ",") + ")"
}

func isAdmin() bool {
	return windows.GetCurrentProcessToken().IsElevated()
}

func needAdminRelaunch() bool {
	return !isAdmin()
}

func needAdmin() error {
	if !isAdmin() {
		return errors.New(errNeedAdmin)
	}
	return nil
}

func relaunchAsAdmin() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	verb, _ := syscall.UTF16PtrFromString("runas")
	file, _ := syscall.UTF16PtrFromString(exe)
	args, _ := syscall.UTF16PtrFromString(strings.Join(os.Args[1:], " "))
	cwd, _ := os.Getwd()
	dir, _ := syscall.UTF16PtrFromString(cwd)
	return windows.ShellExecute(0, verb, file, args, dir, windows.SW_NORMAL)
}

// systemProxy 读取 Windows 系统代理（IE 代理设置），让检测流量和浏览器走同一条路。
func systemProxy() (func(*http.Request) (*url.URL, error), string) {
	k, err := registry.OpenKey(registry.CURRENT_USER,
		`Software\Microsoft\Windows\CurrentVersion\Internet Settings`, registry.QUERY_VALUE)
	if err != nil {
		return http.ProxyFromEnvironment, ""
	}
	defer k.Close()
	enable, _, _ := k.GetIntegerValue("ProxyEnable")
	server, _, _ := k.GetStringValue("ProxyServer")
	server = strings.TrimSpace(server)
	if enable == 0 || server == "" {
		return http.ProxyFromEnvironment, ""
	}
	scheme := "http"
	if strings.Contains(server, "=") {
		m := map[string]string{}
		for _, p := range strings.Split(server, ";") {
			kv := strings.SplitN(p, "=", 2)
			if len(kv) == 2 {
				m[strings.ToLower(strings.TrimSpace(kv[0]))] = strings.TrimSpace(kv[1])
			}
		}
		switch {
		case m["https"] != "":
			server = m["https"]
		case m["http"] != "":
			server = m["http"]
		case m["socks"] != "":
			server, scheme = m["socks"], "socks5"
		default:
			return http.ProxyFromEnvironment, ""
		}
	}
	if !strings.Contains(server, "://") {
		server = scheme + "://" + server
	}
	u, err := url.Parse(server)
	if err != nil {
		return http.ProxyFromEnvironment, ""
	}
	return http.ProxyURL(u), u.Host
}

const tzAutoKey = `SYSTEM\CurrentControlSet\Services\tzautoupdate`

// tzAutoStart 返回“自动设置时区”服务的启动类型：3=开启，4=关闭，-1=未知
func tzAutoStart() int {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, tzAutoKey, registry.QUERY_VALUE)
	if err != nil {
		return -1
	}
	defer k.Close()
	v, _, err := k.GetIntegerValue("Start")
	if err != nil {
		return -1
	}
	return int(v)
}

func tzAutoEnabled() bool {
	return tzAutoStart() == 3
}

func setTzAutoStart(v int) error {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, tzAutoKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	return k.SetDWordValue("Start", uint32(v))
}

func getTzState() (*tzState, error) {
	out, err := runPS(`$tz=[TimeZoneInfo]::Local
[ordered]@{ id=$tz.Id; name=$tz.DisplayName; offset=[int]$tz.GetUtcOffset([DateTime]::UtcNow).TotalMinutes } | ConvertTo-Json -Compress`)
	if err != nil {
		return nil, err
	}
	var s tzState
	return &s, json.Unmarshal([]byte(out), &s)
}

const intlKey = `Control Panel\International`

func readIntlRegistry() map[string]string {
	k, err := registry.OpenKey(registry.CURRENT_USER, intlKey, registry.QUERY_VALUE)
	if err != nil {
		return nil
	}
	defer k.Close()
	names, err := k.ReadValueNames(0)
	if err != nil {
		return nil
	}
	m := make(map[string]string, len(names))
	for _, n := range names {
		if v, _, err := k.GetStringValue(n); err == nil {
			m[n] = v
		}
	}
	return m
}

func writeIntlRegistry(vals map[string]string) error {
	k, err := registry.OpenKey(registry.CURRENT_USER, intlKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	for name, val := range vals {
		if err := k.SetStringValue(name, val); err != nil {
			return err
		}
	}
	return nil
}

var sendMessageTimeoutW = syscall.NewLazyDLL("user32.dll").NewProc("SendMessageTimeoutW")

func broadcastIntlChange() {
	ptr, err := syscall.UTF16PtrFromString("intl")
	if err != nil {
		return
	}
	var res uintptr
	_, _, _ = sendMessageTimeoutW.Call(
		0xffff,                        // HWND_BROADCAST
		0x001A,                        // WM_SETTINGCHANGE
		0,                             // wParam
		uintptr(unsafe.Pointer(ptr)),  // lParam ("intl")
		0x0002,                        // SMTO_ABORTIFHUNG
		3000,                          // timeout ms
		uintptr(unsafe.Pointer(&res)), // lpdwResult
	)
}

func getLangState() (*langState, error) {
	out, err := runPS(`$l = Get-WinUserLanguageList
[ordered]@{
  tags=@($l | ForEach-Object { $_.LanguageTag })
  culture=(Get-Culture).Name
  geo=[int](Get-WinHomeLocation).GeoId
  ui=(Get-UICulture).Name
  cultureOptOut=[bool](Get-WinCultureFromLanguageListOptOut)
} | ConvertTo-Json -Compress`)
	if err != nil {
		return nil, err
	}
	var s langState
	if err := json.Unmarshal([]byte(out), &s); err != nil {
		return nil, err
	}
	if intl := readIntlRegistry(); len(intl) > 0 {
		s.Intl = intl
		if intl["LocaleName"] != "" {
			s.Culture = intl["LocaleName"]
		}
	}
	return &s, nil
}

func getAdapterDNS() ([]adapterDNS, error) {
	out, err := runPS(`$res = @()
foreach ($a in (Get-NetAdapter -Physical | Where-Object Status -eq 'Up')) {
  $g = $a.InterfaceGuid
  $v4 = (Get-ItemProperty "HKLM:\SYSTEM\CurrentControlSet\Services\Tcpip\Parameters\Interfaces\$g" -Name NameServer -ErrorAction SilentlyContinue).NameServer
  $v6 = (Get-ItemProperty "HKLM:\SYSTEM\CurrentControlSet\Services\Tcpip6\Parameters\Interfaces\$g" -Name NameServer -ErrorAction SilentlyContinue).NameServer
  $cur = @(Get-DnsClientServerAddress -InterfaceIndex $a.ifIndex | ForEach-Object { $_.ServerAddresses } | Where-Object { $_ })
  $res += [ordered]@{ index=[int]$a.ifIndex; alias=$a.Name; guid="$g"; static4="$v4"; static6="$v6"; current=$cur }
}
ConvertTo-Json -InputObject @($res) -Compress -Depth 4`)
	if err != nil {
		return nil, err
	}
	var s []adapterDNS
	if out == "" {
		return s, nil
	}
	return s, json.Unmarshal([]byte(out), &s)
}

func applyDNS(adapters []adapterDNS, servers []string) error {
	if err := needAdmin(); err != nil {
		return err
	}
	var sb strings.Builder
	for _, a := range adapters {
		fmt.Fprintf(&sb, "Set-DnsClientServerAddress -InterfaceIndex %d -ServerAddresses %s\n", a.Index, psArray(servers))
	}
	sb.WriteString("Clear-DnsClientCache\n")
	_, err := runPS(sb.String())
	return err
}

func applyRestoreDNS(adapters []adapterDNS) error {
	if err := needAdmin(); err != nil {
		return err
	}
	var sb strings.Builder
	for _, a := range adapters {
		static := append(splitServers(a.Static4), splitServers(a.Static6)...)
		fmt.Fprintf(&sb, "try {\nSet-DnsClientServerAddress -InterfaceIndex %d -ResetServerAddresses\n", a.Index)
		if len(static) > 0 {
			fmt.Fprintf(&sb, "Set-DnsClientServerAddress -InterfaceIndex %d -ServerAddresses %s\n", a.Index, psArray(static))
		}
		sb.WriteString("} catch { if ($_.Exception.Message -notmatch 'No MSFT_') { throw } }\n")
	}
	sb.WriteString("Clear-DnsClientCache\n")
	_, err := runPS(sb.String())
	return err
}

func windowsZoneFor(iana string) (string, error) {
	if id, ok := ianaToWindows[iana]; ok {
		return id, nil
	}
	off, ok := ianaOffset(iana)
	if !ok {
		return "", fmt.Errorf("未知时区 %s", iana)
	}
	out, err := runPS(fmt.Sprintf(`$z = [TimeZoneInfo]::GetSystemTimeZones() | Where-Object { [int]$_.GetUtcOffset([DateTime]::UtcNow).TotalMinutes -eq %d } | Select-Object -First 1
if ($z) { $z.Id }`, off))
	if err != nil || out == "" {
		return "", fmt.Errorf("找不到与 %s 对应的 Windows 时区", iana)
	}
	return out, nil
}

func applyTimezone(iana string) (string, error) {
	zone, err := windowsZoneFor(iana)
	if err != nil {
		return "", err
	}
	if _, err := runPS("Set-TimeZone -Id " + psQuote(zone)); err != nil {
		return "", err
	}
	broadcastTimeChange()
	msg := fmt.Sprintf("系统时区已改为 %s", zone)
	if tzAutoStart() == 3 {
		if isAdmin() {
			if err := setTzAutoStart(4); err == nil {
				msg += "，已关闭自动设置时区"
			}
		} else {
			msg += "；“自动设置时区”仍开启，可能被系统改回，建议以管理员身份运行后再修复一次"
		}
	}
	return msg + "。浏览器需重启后生效", nil
}

func applyRestoreTimezone(bk *TZBackup) error {
	if _, err := runPS("Set-TimeZone -Id " + psQuote(bk.ID)); err != nil {
		return err
	}
	broadcastTimeChange()
	if bk.AutoStart > 0 && bk.AutoStart != tzAutoStart() {
		if err := setTzAutoStart(bk.AutoStart); err != nil {
			return errors.New(errNeedAdmin)
		}
	}
	return nil
}

// 重新排列语言列表，尽量复用现有条目以保留输入法
const reorderLangPS = `$cur = Get-WinUserLanguageList
$new = New-WinUserLanguageList $order[0]
$m = $cur | Where-Object { $_.LanguageTag -eq $order[0] } | Select-Object -First 1
if ($m) { $new[0] = $m }
for ($i = 1; $i -lt $order.Count; $i++) {
  $t = $order[$i]
  $m = $cur | Where-Object { $_.LanguageTag -eq $t } | Select-Object -First 1
  if ($m) { $new.Add($m) } else { $new.Add($t) }
}
Set-WinUserLanguageList -LanguageList $new -Force
`

func applyLanguage(exp locale, cur *langState) (string, error) {
	order := []string{exp.Tag}
	for _, t := range cur.Tags {
		if !strings.EqualFold(t, exp.Tag) {
			order = append(order, t)
		}
	}
	script := "$order = " + psArray(order) + "\n" + reorderLangPS +
		"Set-WinCultureFromLanguageListOptOut -OptOut $true\n" +
		"Set-Culture -CultureInfo " + psQuote(exp.Tag) + "\n"
	if exp.GeoID > 0 {
		script += fmt.Sprintf("Set-WinHomeLocation -GeoId %d\n", exp.GeoID)
	}
	if _, err := runPS(script); err != nil {
		return "", err
	}
	broadcastIntlChange()
	return fmt.Sprintf("已将 %s 设为首选语言，区域格式改为 %s。浏览器需重启；Chrome/Edge 若单独设置过语言，请在浏览器设置中把 %s 移到第一位",
		exp.Tag, exp.Tag, exp.Tag), nil
}

func applyRestoreLanguage(bk *LangBackup) error {
	var sb strings.Builder
	if len(bk.Tags) > 0 {
		sb.WriteString("$order = " + psArray(bk.Tags) + "\n" + reorderLangPS)
	}
	if bk.Geo > 0 {
		fmt.Fprintf(&sb, "Set-WinHomeLocation -GeoId %d\n", bk.Geo)
	}
	culture := bk.Culture
	if culture == "" && bk.Intl != nil {
		culture = bk.Intl["LocaleName"]
	}
	if culture != "" {
		sb.WriteString("Set-WinCultureFromLanguageListOptOut -OptOut $true\n")
		sb.WriteString("Set-Culture -CultureInfo " + psQuote(culture) + "\n")
	}
	if bk.CultureOptOut != nil && !*bk.CultureOptOut {
		sb.WriteString("Set-WinCultureFromLanguageListOptOut -OptOut $false\n")
	}
	if sb.Len() > 0 {
		if _, err := runPS(sb.String()); err != nil {
			return err
		}
	}
	if len(bk.Intl) > 0 {
		if err := writeIntlRegistry(bk.Intl); err != nil {
			return err
		}
	}
	broadcastIntlChange()
	return nil
}
