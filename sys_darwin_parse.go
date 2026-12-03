package main

import (
	"net"
	"regexp"
	"strings"
)

type darwinNetService struct {
	Name   string
	Device string
}

func shQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "'\\''") + "'"
}

var ianaZoneRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9/_+\-]*$`)

func isValidIANA(s string) bool {
	return ianaZoneRe.MatchString(s) && !strings.Contains(s, "..")
}

func toMacLocale(tag string) string {
	return strings.ReplaceAll(strings.TrimSpace(tag), "-", "_")
}

func parseScutilProxy(out string) (proxyURL, host string) {
	kv := map[string]string{}
	for _, line := range strings.Split(out, "\n") {
		idx := strings.IndexByte(line, ':')
		if idx <= 0 {
			continue
		}
		k := strings.TrimSpace(line[:idx])
		v := strings.TrimSpace(line[idx+1:])
		kv[k] = v
	}
	pick := func(enableKey, hostKey, portKey, scheme string) (string, string) {
		if kv[enableKey] != "1" {
			return "", ""
		}
		h, p := kv[hostKey], kv[portKey]
		if h == "" {
			return "", ""
		}
		hp := h
		if p != "" && p != "0" {
			hp = net.JoinHostPort(h, p)
		}
		return scheme + "://" + hp, hp
	}
	if u, h := pick("HTTPSEnable", "HTTPSProxy", "HTTPSPort", "http"); u != "" {
		return u, h
	}
	if u, h := pick("HTTPEnable", "HTTPProxy", "HTTPPort", "http"); u != "" {
		return u, h
	}
	if u, h := pick("SOCKSEnable", "SOCKSProxy", "SOCKSPort", "socks5"); u != "" {
		return u, h
	}
	return "", ""
}

func extractZoneFromLocaltime(link string) string {
	const marker = "zoneinfo/"
	if idx := strings.Index(link, marker); idx >= 0 {
		return strings.TrimPrefix(strings.TrimSpace(link[idx+len(marker):]), "/")
	}
	return ""
}

func parseAppleLanguages(out string) []string {
	var tags []string
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || line == "(" || line == ")" || line == ");" {
			continue
		}
		line = strings.TrimSuffix(line, ",")
		line = strings.TrimSpace(line)
		line = strings.Trim(line, `"`)
		if line != "" {
			tags = append(tags, line)
		}
	}
	return tags
}

var (
	svcOrderRe  = regexp.MustCompile(`^\((\d+|\*)\)\s+(.+)$`)
	svcDeviceRe = regexp.MustCompile(`Device:\s*([^\s,)]+)`)
)

func parseNetworkServiceOrder(out string) []darwinNetService {
	var services []darwinNetService
	var cur *darwinNetService
	for _, raw := range strings.Split(out, "\n") {
		line := strings.TrimSpace(raw)
		if m := svcOrderRe.FindStringSubmatch(line); m != nil {
			if m[1] == "*" {
				cur = nil
				continue
			}
			services = append(services, darwinNetService{Name: strings.TrimSpace(m[2])})
			cur = &services[len(services)-1]
			continue
		}
		if cur != nil && strings.HasPrefix(line, "(") {
			if m := svcDeviceRe.FindStringSubmatch(line); m != nil {
				cur.Device = m[1]
			}
			cur = nil
		}
	}
	return services
}

func parseNetworksetupDNS(out string) (static4, static6 string, all []string) {
	if strings.Contains(out, "There aren't any DNS Servers") {
		return "", "", nil
	}
	var v4, v6 []string
	for _, line := range strings.Split(out, "\n") {
		s := strings.TrimSpace(line)
		if s == "" {
			continue
		}
		ip := net.ParseIP(s)
		if ip == nil {
			continue
		}
		all = append(all, s)
		if ip.To4() != nil {
			v4 = append(v4, s)
		} else {
			v6 = append(v6, s)
		}
	}
	return strings.Join(v4, ","), strings.Join(v6, ","), all
}

func parseScutilDNS(out, device string) []string {
	var scoped, fallback []string
	seenScoped, seenFallback := map[string]bool{}, map[string]bool{}

	inScoped := false
	var blockName string
	var blockIPs []string
	var blockDev string
	flush := func() {
		if blockName == "" || len(blockIPs) == 0 {
			return
		}
		if device != "" && blockDev == device {
			for _, ip := range blockIPs {
				if !seenScoped[ip] {
					seenScoped[ip] = true
					scoped = append(scoped, ip)
				}
			}
		}
		if !inScoped && blockName == "resolver #1" {
			for _, ip := range blockIPs {
				if !seenFallback[ip] {
					seenFallback[ip] = true
					fallback = append(fallback, ip)
				}
			}
		}
	}

	for _, raw := range strings.Split(out, "\n") {
		line := strings.TrimSpace(raw)
		if strings.HasPrefix(line, "DNS configuration") {
			flush()
			blockName = ""
			blockIPs = nil
			blockDev = ""
			inScoped = strings.Contains(line, "scoped")
			continue
		}
		if strings.HasPrefix(line, "resolver #") {
			flush()
			blockName = line
			blockIPs = nil
			blockDev = ""
			continue
		}
		if blockName == "" {
			continue
		}
		if strings.HasPrefix(line, "nameserver[") {
			if idx := strings.IndexByte(line, ':'); idx >= 0 {
				ip := strings.TrimSpace(line[idx+1:])
				if net.ParseIP(ip) != nil {
					blockIPs = append(blockIPs, ip)
				}
			}
		} else if strings.HasPrefix(line, "if_index") {
			if l := strings.IndexByte(line, '('); l >= 0 {
				if r := strings.IndexByte(line[l:], ')'); r > 1 {
					blockDev = strings.TrimSpace(line[l+1 : l+r])
				}
			}
		}
	}
	flush()

	if len(scoped) > 0 {
		return scoped
	}
	return fallback
}
