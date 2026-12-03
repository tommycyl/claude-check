package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

type ClashVergeBackup struct {
	Dir   string            `json:"dir"`
	Files map[string]string `json:"files"`
	Exist map[string]bool   `json:"exist"`
}

var clashDNSPresets = map[string][]string{
	"cloudflare": {"https://1.1.1.1/dns-query", "https://1.0.0.1/dns-query"},
	"google":     {"https://8.8.8.8/dns-query", "https://8.8.4.4/dns-query"},
	"quad9":      {"https://9.9.9.9/dns-query", "https://149.112.112.112/dns-query"},
}

var clashDNSPresetLabels = map[string]string{
	"cloudflare": "1.1.1.1",
	"google":     "8.8.8.8",
	"quad9":      "9.9.9.9",
}

var clashBackupFiles = []string{
	"dns_config.yaml",
	"verge.yaml",
	"config.yaml",
	"clash-verge.yaml",
}

var (
	detectClashVergeFn = detectClashVergeDir
	isClashRunningFn   = isClashVergeRunning
)

func isClashVergeRunning(dir string) bool {
	if dir == "" {
		return false
	}
	var pipeHint, unixHint, tcpAddr string
	if data, err := os.ReadFile(filepath.Join(dir, "clash-verge.yaml")); err == nil {
		s := string(data)
		pipeHint = extractYAMLScalar(s, "external-controller-pipe")
		unixHint = extractYAMLScalar(s, "external-controller-unix")
		tcpAddr = extractYAMLScalar(s, "external-controller")
	}
	_, _, activeEndpoint, err := dialMihomoController(pipeHint, unixHint, tcpAddr)
	return err == nil && (activeEndpoint != "" || tcpAddr != "")
}

func detectClashVergeDir() string {
	cfgDir, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	candidates := []string{
		filepath.Join(cfgDir, "io.github.clash-verge-rev.clash-verge-rev"),
		filepath.Join(cfgDir, "clash-verge"),
	}
	for _, dir := range candidates {
		if fileExists(filepath.Join(dir, "clash-verge.yaml")) || fileExists(filepath.Join(dir, "verge.yaml")) {
			return dir
		}
	}
	return ""
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func detectNewline(s string) string {
	if strings.Contains(s, "\r\n") {
		return "\r\n"
	}
	return "\n"
}

func splitLinesKeepNL(s string) ([]string, string) {
	nl := detectNewline(s)
	norm := strings.ReplaceAll(s, "\r\n", "\n")
	return strings.Split(norm, "\n"), nl
}

func extractYAMLScalar(content, key string) string {
	prefix := key + ":"
	for _, raw := range strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n") {
		if len(raw) == 0 || raw[0] == ' ' || raw[0] == '\t' || raw[0] == '#' {
			continue
		}
		if !strings.HasPrefix(raw, prefix) {
			continue
		}
		rest := raw[len(prefix):]
		if rest != "" && rest[0] != ' ' && rest[0] != '\t' {
			continue
		}
		val := strings.TrimSpace(rest)
		if len(val) >= 2 && ((val[0] == '\'' && val[len(val)-1] == '\'') || (val[0] == '"' && val[len(val)-1] == '"')) {
			return val[1 : len(val)-1]
		}
		if idx := strings.Index(val, " #"); idx >= 0 {
			val = strings.TrimSpace(val[:idx])
		}
		return val
	}
	return ""
}

func setYAMLTopScalar(content, key, value string) string {
	lines, nl := splitLinesKeepNL(content)
	prefix := key + ":"
	replaced := false
	for i, raw := range lines {
		if len(raw) == 0 || raw[0] == ' ' || raw[0] == '\t' || raw[0] == '#' {
			continue
		}
		if strings.HasPrefix(raw, prefix) {
			rest := raw[len(prefix):]
			if rest == "" || rest[0] == ' ' || rest[0] == '\t' {
				lines[i] = prefix + " " + value
				replaced = true
				break
			}
		}
	}
	if !replaced {
		if len(lines) > 0 && lines[len(lines)-1] == "" {
			lines[len(lines)-1] = prefix + " " + value
			lines = append(lines, "")
		} else {
			lines = append(lines, prefix+" "+value)
		}
	}
	return strings.Join(lines, nl)
}

func isYAMLTopKeyLine(line string) bool {
	if line == "" || line[0] == ' ' || line[0] == '\t' || line[0] == '#' || line[0] == '-' {
		return false
	}
	return strings.Contains(line, ":")
}

func replaceYAMLBlock(content, key, newBlock string) string {
	lines, nl := splitLinesKeepNL(content)
	newLines := strings.Split(strings.TrimRight(strings.ReplaceAll(newBlock, "\r\n", "\n"), "\n"), "\n")
	prefix := key + ":"

	start := -1
	for i, raw := range lines {
		if len(raw) == 0 || raw[0] == ' ' || raw[0] == '\t' || raw[0] == '#' {
			continue
		}
		if strings.HasPrefix(raw, prefix) {
			rest := raw[len(prefix):]
			if rest == "" || rest[0] == ' ' || rest[0] == '\t' || rest[0] == '#' {
				start = i
				break
			}
		}
	}
	if start == -1 {
		if len(lines) > 0 && lines[len(lines)-1] == "" {
			lines = lines[:len(lines)-1]
		}
		out := append(lines, newLines...)
		out = append(out, "")
		return strings.Join(out, nl)
	}

	end := start + 1
	for end < len(lines) && !isYAMLTopKeyLine(lines[end]) {
		end++
	}
	out := make([]string, 0, len(lines)-(end-start)+len(newLines))
	out = append(out, lines[:start]...)
	out = append(out, newLines...)
	out = append(out, lines[end:]...)
	return strings.Join(out, nl)
}

func enableVergeDNS(content, profileID string) string {
	out := setYAMLTopScalar(content, "enable_dns_settings", "true")
	if profileID == "" {
		return out
	}

	lines, nl := splitLinesKeepNL(out)
	blockStart := -1
	for i, raw := range lines {
		if strings.TrimSpace(raw) == "profile_dns_settings:" && len(raw) > 0 && raw[0] != ' ' {
			blockStart = i
			break
		}
	}
	if blockStart == -1 {
		block := []string{"profile_dns_settings:", "  " + profileID + ":", "    enabled: true"}
		if len(lines) > 0 && lines[len(lines)-1] == "" {
			lines = append(lines[:len(lines)-1], append(block, "")...)
		} else {
			lines = append(lines, block...)
		}
		return strings.Join(lines, nl)
	}

	blockEnd := blockStart + 1
	for blockEnd < len(lines) && !isYAMLTopKeyLine(lines[blockEnd]) {
		blockEnd++
	}

	profHeader := "  " + profileID + ":"
	profStart := -1
	for i := blockStart + 1; i < blockEnd; i++ {
		trimmed := strings.TrimRight(lines[i], " \t")
		if trimmed == profHeader || strings.HasPrefix(trimmed, profHeader+" ") {
			profStart = i
			break
		}
	}
	if profStart == -1 {
		insert := []string{"  " + profileID + ":", "    enabled: true"}
		res := make([]string, 0, len(lines)+2)
		res = append(res, lines[:blockStart+1]...)
		res = append(res, insert...)
		res = append(res, lines[blockStart+1:]...)
		return strings.Join(res, nl)
	}

	profEnd := profStart + 1
	for profEnd < blockEnd {
		raw := lines[profEnd]
		if raw != "" && !strings.HasPrefix(raw, "    ") && !strings.HasPrefix(raw, "\t") && raw[0] != '#' {
			break
		}
		profEnd++
	}
	for i := profStart + 1; i < profEnd; i++ {
		if strings.HasPrefix(strings.TrimSpace(lines[i]), "enabled:") {
			lines[i] = "    enabled: true"
			return strings.Join(lines, nl)
		}
	}
	res := make([]string, 0, len(lines)+1)
	res = append(res, lines[:profStart+1]...)
	res = append(res, "    enabled: true")
	res = append(res, lines[profStart+1:]...)
	return strings.Join(res, nl)
}

func buildClashDNSBlock(preset string, indented bool) string {
	servers, ok := clashDNSPresets[preset]
	if !ok {
		servers = clashDNSPresets["cloudflare"]
	}
	pad := ""
	var lines []string
	if indented {
		pad = "  "
		lines = append(lines, "dns:")
	} else {
		lines = append(lines, "# Clash Verge DNS Config", "")
	}
	add := func(s string) {
		if s == "" {
			lines = append(lines, "")
		} else {
			lines = append(lines, pad+s)
		}
	}

	add("enable: true")
	add("listen: :53")
	add("ipv6: true")
	add("enhanced-mode: fake-ip")
	add("fake-ip-range: 198.18.0.1/16")
	add("fake-ip-range6: 2001:2::0/64")
	add("fake-ip-filter-mode: blacklist")
	add("prefer-h3: false")
	add("respect-rules: true")
	add("use-hosts: true")
	add("use-system-hosts: false")
	add("fake-ip-filter:")
	for _, f := range []string{
		"'*.lan'",
		"'*.local'",
		"'*.arpa'",
		"time.*.com",
		"ntp.*.com",
		"+.market.xiaomi.com",
		"localhost.ptlogin2.qq.com",
		"'*.msftncsi.com'",
		"www.msftconnecttest.com",
	} {
		add("- " + f)
	}
	add("default-nameserver:")
	add("- 223.6.6.6")
	add("- 119.29.29.29")
	add("nameserver:")
	for _, s := range servers {
		add("- " + s)
	}
	add("fallback: []")
	add("nameserver-policy: {}")
	add("proxy-server-nameserver:")
	add("- https://223.6.6.6/dns-query")
	add("- https://doh.pub/dns-query")
	add("direct-nameserver:")
	add("- https://223.6.6.6/dns-query")
	add("- https://doh.pub/dns-query")
	add("direct-nameserver-follow-policy: false")

	return strings.Join(lines, "\n") + "\n"
}

func backupClashVerge(dir string) (*ClashVergeBackup, error) {
	bk := &ClashVergeBackup{
		Dir:   dir,
		Files: map[string]string{},
		Exist: map[string]bool{},
	}
	for _, name := range clashBackupFiles {
		p := filepath.Join(dir, name)
		data, err := os.ReadFile(p)
		if err == nil {
			bk.Exist[name] = true
			bk.Files[name] = string(data)
		} else if os.IsNotExist(err) {
			bk.Exist[name] = false
		} else {
			return nil, fmt.Errorf("读取 %s 失败: %w", name, err)
		}
	}
	return bk, nil
}

func applyClashVergeDNS(dir, preset string) (bool, error) {
	// 1. dns_config.yaml
	dnsCfgPath := filepath.Join(dir, "dns_config.yaml")
	if err := os.WriteFile(dnsCfgPath, []byte(buildClashDNSBlock(preset, false)), 0o644); err != nil {
		return false, fmt.Errorf("写入 dns_config.yaml 失败: %w", err)
	}

	// 2. profiles.yaml -> current profile ID
	currentID := ""
	if profData, err := os.ReadFile(filepath.Join(dir, "profiles.yaml")); err == nil {
		currentID = extractYAMLScalar(string(profData), "current")
	}

	// 3. verge.yaml -> enable_dns_settings: true
	vergePath := filepath.Join(dir, "verge.yaml")
	if data, err := os.ReadFile(vergePath); err == nil {
		updated := enableVergeDNS(string(data), currentID)
		if err := os.WriteFile(vergePath, []byte(updated), 0o644); err != nil {
			return false, fmt.Errorf("写入 verge.yaml 失败: %w", err)
		}
	}

	// 4. clash-verge.yaml -> replace dns block + hot-reload Mihomo (keep ipv6 untouched for IPv6-only nodes)
	runtimePath := filepath.Join(dir, "clash-verge.yaml")
	runtimeData, err := os.ReadFile(runtimePath)
	if err != nil {
		if os.IsNotExist(err) {
			return false, nil
		}
		return false, fmt.Errorf("读取 clash-verge.yaml 失败: %w", err)
	}
	updatedRuntime := replaceYAMLBlock(string(runtimeData), "dns", buildClashDNSBlock(preset, true))
	if err := os.WriteFile(runtimePath, []byte(updatedRuntime), 0o644); err != nil {
		return false, fmt.Errorf("写入 clash-verge.yaml 失败: %w", err)
	}

	return reloadMihomoFn(dir, updatedRuntime)
}

func restoreClashVergeBackup(bk *ClashVergeBackup) (bool, error) {
	if bk == nil || bk.Dir == "" {
		return false, nil
	}
	for _, name := range clashBackupFiles {
		p := filepath.Join(bk.Dir, name)
		if bk.Exist[name] {
			if err := os.WriteFile(p, []byte(bk.Files[name]), 0o644); err != nil {
				return false, fmt.Errorf("恢复 %s 失败: %w", name, err)
			}
		} else {
			if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
				return false, fmt.Errorf("清理 %s 失败: %w", name, err)
			}
		}
	}

	if bk.Exist["clash-verge.yaml"] {
		return reloadMihomoFn(bk.Dir, bk.Files["clash-verge.yaml"])
	}
	return false, nil
}

var reloadMihomoFn = reloadMihomo

func prepareMihomoReloadPayload(runtimeYAML, activeEndpoint string) string {
	if activeEndpoint == "" {
		return runtimeYAML
	}
	if runtime.GOOS == "windows" {
		return setYAMLTopScalar(runtimeYAML, "external-controller-pipe", activeEndpoint)
	}
	if runtime.GOOS == "darwin" {
		return setYAMLTopScalar(runtimeYAML, "external-controller-unix", activeEndpoint)
	}
	return runtimeYAML
}

func reloadMihomo(dir, runtimeYAML string) (bool, error) {
	pipeHint := extractYAMLScalar(runtimeYAML, "external-controller-pipe")
	unixHint := extractYAMLScalar(runtimeYAML, "external-controller-unix")
	tcpAddr := extractYAMLScalar(runtimeYAML, "external-controller")
	secret := extractYAMLScalar(runtimeYAML, "secret")

	client, baseURL, activeEndpoint, err := dialMihomoController(pipeHint, unixHint, tcpAddr)
	if err != nil {
		return false, nil
	}

	reloadYAML := prepareMihomoReloadPayload(runtimeYAML, activeEndpoint)
	payload, _ := json.Marshal(map[string]string{
		"payload": reloadYAML,
	})
	req, err := http.NewRequest(http.MethodPut, baseURL+"/configs?force=true", bytes.NewReader(payload))
	if err != nil {
		return false, err
	}
	req.Header.Set("Content-Type", "application/json")
	if secret != "" {
		req.Header.Set("Authorization", "Bearer "+secret)
	}

	resp, err := client.Do(req)
	if err != nil {
		return false, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return false, fmt.Errorf("Mihomo 热重载失败 (%d): %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	time.Sleep(300 * time.Millisecond)
	return true, nil
}
