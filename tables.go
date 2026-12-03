package main

import "strings"

// IANA 时区 -> Windows 时区 ID（常用部分，未命中时按 UTC 偏移兜底）
var ianaToWindows = map[string]string{
	"America/New_York":               "Eastern Standard Time",
	"America/Detroit":                "Eastern Standard Time",
	"America/Toronto":                "Eastern Standard Time",
	"America/Indiana/Indianapolis":   "US Eastern Standard Time",
	"America/Chicago":                "Central Standard Time",
	"America/Winnipeg":               "Central Standard Time",
	"America/Denver":                 "Mountain Standard Time",
	"America/Edmonton":               "Mountain Standard Time",
	"America/Boise":                  "Mountain Standard Time",
	"America/Phoenix":                "US Mountain Standard Time",
	"America/Los_Angeles":            "Pacific Standard Time",
	"America/Vancouver":              "Pacific Standard Time",
	"America/Anchorage":              "Alaskan Standard Time",
	"Pacific/Honolulu":               "Hawaiian Standard Time",
	"America/Halifax":                "Atlantic Standard Time",
	"America/Mexico_City":            "Central Standard Time (Mexico)",
	"America/Sao_Paulo":              "E. South America Standard Time",
	"America/Argentina/Buenos_Aires": "Argentina Standard Time",
	"Europe/London":                  "GMT Standard Time",
	"Europe/Dublin":                  "GMT Standard Time",
	"Europe/Lisbon":                  "GMT Standard Time",
	"Europe/Berlin":                  "W. Europe Standard Time",
	"Europe/Amsterdam":               "W. Europe Standard Time",
	"Europe/Zurich":                  "W. Europe Standard Time",
	"Europe/Stockholm":               "W. Europe Standard Time",
	"Europe/Oslo":                    "W. Europe Standard Time",
	"Europe/Vienna":                  "W. Europe Standard Time",
	"Europe/Rome":                    "W. Europe Standard Time",
	"Europe/Copenhagen":              "Romance Standard Time",
	"Europe/Paris":                   "Romance Standard Time",
	"Europe/Brussels":                "Romance Standard Time",
	"Europe/Madrid":                  "Romance Standard Time",
	"Europe/Warsaw":                  "Central European Standard Time",
	"Europe/Prague":                  "Central Europe Standard Time",
	"Europe/Budapest":                "Central Europe Standard Time",
	"Europe/Helsinki":                "FLE Standard Time",
	"Europe/Kiev":                    "FLE Standard Time",
	"Europe/Kyiv":                    "FLE Standard Time",
	"Europe/Athens":                  "GTB Standard Time",
	"Europe/Bucharest":               "GTB Standard Time",
	"Europe/Istanbul":                "Turkey Standard Time",
	"Europe/Moscow":                  "Russian Standard Time",
	"Asia/Tokyo":                     "Tokyo Standard Time",
	"Asia/Seoul":                     "Korea Standard Time",
	"Asia/Shanghai":                  "China Standard Time",
	"Asia/Hong_Kong":                 "China Standard Time",
	"Asia/Taipei":                    "Taipei Standard Time",
	"Asia/Singapore":                 "Singapore Standard Time",
	"Asia/Kuala_Lumpur":              "Singapore Standard Time",
	"Asia/Manila":                    "Singapore Standard Time",
	"Asia/Bangkok":                   "SE Asia Standard Time",
	"Asia/Ho_Chi_Minh":               "SE Asia Standard Time",
	"Asia/Jakarta":                   "SE Asia Standard Time",
	"Asia/Kolkata":                   "India Standard Time",
	"Asia/Calcutta":                  "India Standard Time",
	"Asia/Dubai":                     "Arabian Standard Time",
	"Asia/Jerusalem":                 "Israel Standard Time",
	"Australia/Sydney":               "AUS Eastern Standard Time",
	"Australia/Melbourne":            "AUS Eastern Standard Time",
	"Australia/Brisbane":             "E. Australia Standard Time",
	"Australia/Perth":                "W. Australia Standard Time",
	"Australia/Adelaide":             "Cen. Australia Standard Time",
	"Pacific/Auckland":               "New Zealand Standard Time",
	"Africa/Johannesburg":            "South Africa Standard Time",
	"UTC":                            "UTC",
	"Etc/UTC":                        "UTC",
}

type locale struct {
	Tag   string // 期望的首选语言
	GeoID int    // Windows 家庭位置 GeoId
}

// 国家代码 -> 期望语言 / Windows GeoId
var countryLocale = map[string]locale{
	"US": {"en-US", 244},
	"GB": {"en-GB", 242},
	"CA": {"en-CA", 39},
	"AU": {"en-AU", 12},
	"NZ": {"en-NZ", 183},
	"IE": {"en-IE", 68},
	"IN": {"en-IN", 113},
	"SG": {"en-SG", 215},
	"JP": {"ja-JP", 122},
	"KR": {"ko-KR", 134},
	"HK": {"zh-HK", 104},
	"TW": {"zh-TW", 237},
	"CN": {"zh-CN", 45},
	"DE": {"de-DE", 94},
	"FR": {"fr-FR", 84},
	"NL": {"nl-NL", 176},
	"ES": {"es-ES", 217},
	"IT": {"it-IT", 118},
	"BR": {"pt-BR", 32},
	"MX": {"es-MX", 166},
	"RU": {"ru-RU", 203},
}

func expectedLocale(cc string) locale {
	if l, ok := countryLocale[strings.ToUpper(cc)]; ok {
		return l
	}
	return locale{"en-US", 0}
}

func langPrefix(tag string) string {
	tag = strings.ToLower(strings.TrimSpace(tag))
	if i := strings.IndexAny(tag, "-_"); i > 0 {
		return tag[:i]
	}
	return tag
}

// 知名云厂商/机房 ASN
var hostingASN = map[string]string{
	"AS8075":   "Microsoft Azure",
	"AS16509":  "Amazon AWS",
	"AS14618":  "Amazon AWS",
	"AS15169":  "Google",
	"AS396982": "Google Cloud",
	"AS14061":  "DigitalOcean",
	"AS20473":  "Vultr",
	"AS63949":  "Linode/Akamai",
	"AS13335":  "Cloudflare",
	"AS31898":  "Oracle Cloud",
	"AS45102":  "Alibaba Cloud",
	"AS132203": "Tencent Cloud",
	"AS16276":  "OVH",
	"AS24940":  "Hetzner",
	"AS9009":   "M247",
	"AS62240":  "Clouvider",
	"AS40065":  "CNSERVERS",
	"AS25820":  "IT7 Networks",
}

func asnNumber(as string) string {
	as = strings.TrimSpace(as)
	if i := strings.IndexByte(as, ' '); i > 0 {
		return strings.ToUpper(as[:i])
	}
	return strings.ToUpper(as)
}
