package main

import (
	"reflect"
	"testing"
)

func TestShQuote(t *testing.T) {
	cases := []struct{ in, want string }{
		{"Wi-Fi", "'Wi-Fi'"},
		{"Tom's iPhone", `'Tom'\''s iPhone'`},
		{"America/Los_Angeles", "'America/Los_Angeles'"},
	}
	for _, tc := range cases {
		if got := shQuote(tc.in); got != tc.want {
			t.Errorf("shQuote(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestIsValidIANA(t *testing.T) {
	valid := []string{"Asia/Shanghai", "America/Los_Angeles", "America/Indiana/Indianapolis", "UTC", "Etc/GMT+8"}
	for _, z := range valid {
		if !isValidIANA(z) {
			t.Errorf("expected valid IANA %q", z)
		}
	}
	invalid := []string{"", "/Asia/Shanghai", "../etc/passwd", "Asia/Shanghai;rm -rf", "Asia Shanghai"}
	for _, z := range invalid {
		if isValidIANA(z) {
			t.Errorf("expected invalid IANA %q", z)
		}
	}
}

func TestParseScutilProxy(t *testing.T) {
	httpsAndHTTP := `<dictionary> {
  HTTPEnable : 1
  HTTPPort : 7897
  HTTPProxy : 127.0.0.1
  HTTPSEnable : 1
  HTTPSPort : 7897
  HTTPSProxy : 127.0.0.1
  SOCKSEnable : 1
  SOCKSPort : 7898
  SOCKSProxy : 127.0.0.1
}`
	u, h := parseScutilProxy(httpsAndHTTP)
	if u != "http://127.0.0.1:7897" || h != "127.0.0.1:7897" {
		t.Fatalf("got (%q, %q)", u, h)
	}

	socksOnly := `<dictionary> {
  HTTPEnable : 0
  SOCKSEnable : 1
  SOCKSPort : 1080
  SOCKSProxy : ::1
}`
	u, h = parseScutilProxy(socksOnly)
	if u != "socks5://[::1]:1080" || h != "[::1]:1080" {
		t.Fatalf("got (%q, %q)", u, h)
	}

	off := `<dictionary> {
  HTTPEnable : 0
  HTTPSEnable : 0
  SOCKSEnable : 0
}`
	if u, h := parseScutilProxy(off); u != "" || h != "" {
		t.Fatalf("expected empty when disabled, got (%q, %q)", u, h)
	}
}

func TestExtractZoneFromLocaltime(t *testing.T) {
	cases := []struct{ in, want string }{
		{"/var/db/timezone/zoneinfo/Asia/Shanghai", "Asia/Shanghai"},
		{"/usr/share/zoneinfo/America/Los_Angeles", "America/Los_Angeles"},
		{"/etc/something", ""},
	}
	for _, tc := range cases {
		if got := extractZoneFromLocaltime(tc.in); got != tc.want {
			t.Errorf("extractZoneFromLocaltime(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestParseAppleLanguages(t *testing.T) {
	out := `(
    "zh-Hans-CN",
    "en-US",
    ja
)`
	want := []string{"zh-Hans-CN", "en-US", "ja"}
	if got := parseAppleLanguages(out); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestParseNetworkServiceOrder(t *testing.T) {
	out := `An asterisk (*) denotes that a network service is disabled.
(1) Wi-Fi
(Hardware Port: Wi-Fi, Device: en0)

(*) Thunderbolt Bridge
(Hardware Port: Thunderbolt Bridge, Device: bridge0)

(2) USB 10/100/1000 LAN
(Hardware Port: USB 10/100/1000 LAN, Device: en5)
`
	want := []darwinNetService{
		{Name: "Wi-Fi", Device: "en0"},
		{Name: "USB 10/100/1000 LAN", Device: "en5"},
	}
	if got := parseNetworkServiceOrder(out); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestParseNetworksetupDNS(t *testing.T) {
	s4, s6, all := parseNetworksetupDNS("There aren't any DNS Servers set on Wi-Fi.\n")
	if s4 != "" || s6 != "" || len(all) != 0 {
		t.Fatalf("expected empty for DHCP, got %q %q %v", s4, s6, all)
	}

	s4, s6, all = parseNetworksetupDNS("1.1.1.1\n8.8.8.8\n2606:4700:4700::1111\n")
	if s4 != "1.1.1.1,8.8.8.8" || s6 != "2606:4700:4700::1111" || len(all) != 3 {
		t.Fatalf("got %q %q %v", s4, s6, all)
	}
}

func TestParseScutilDNS(t *testing.T) {
	out := `DNS configuration

resolver #1
  nameserver[0] : 198.18.0.2
  if_index : 14 (en0)
  flags    : Request A records

resolver #2
  domain   : local
  options  : mdns

DNS configuration (for scoped queries)

resolver #1
  nameserver[0] : 192.168.1.1
  if_index : 14 (en0)
  flags    : Scoped, Request A records

resolver #2
  nameserver[0] : 10.0.0.1
  if_index : 18 (en5)
  flags    : Scoped, Request A records
`
	if got := parseScutilDNS(out, "en5"); !reflect.DeepEqual(got, []string{"10.0.0.1"}) {
		t.Fatalf("en5 got %v", got)
	}
	if got := parseScutilDNS(out, "en0"); !reflect.DeepEqual(got, []string{"198.18.0.2", "192.168.1.1"}) {
		t.Fatalf("en0 got %v", got)
	}
	if got := parseScutilDNS(out, "en9"); !reflect.DeepEqual(got, []string{"198.18.0.2"}) {
		t.Fatalf("fallback got %v", got)
	}
}
