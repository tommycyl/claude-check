package main

import (
	"errors"
	"net/http"
	"testing"
)

func TestParseProxySpec(t *testing.T) {
	pf, label, err := parseProxySpec("  ")
	if err != nil || pf != nil || label != "" {
		t.Fatalf("empty got pf=%v label=%q err=%v", pf != nil, label, err)
	}

	pf, label, err = parseProxySpec("127.0.0.1:7897")
	if err != nil || pf == nil || label != "127.0.0.1:7897" {
		t.Fatalf("bare host got label=%q err=%v", label, err)
	}

	pf, label, err = parseProxySpec("socks5://127.0.0.1:10808")
	if err != nil || pf == nil || label != "socks5://127.0.0.1:10808" {
		t.Fatalf("socks5 got label=%q err=%v", label, err)
	}

	if _, _, err := parseProxySpec("ftp://127.0.0.1:21"); err == nil {
		t.Fatalf("expected unsupported scheme error")
	}
	if _, _, err := parseProxySpec("http://:7897"); err == nil {
		t.Fatalf("expected missing host error")
	}
}

func TestClassifyAIResponseAndEvalAI(t *testing.T) {
	allOK := []aiServiceStatus{
		classifyAIResponse("Claude", 200, "https://claude.ai/login", nil, "<title>Claude</title>", 120, nil),
		classifyAIResponse("ChatGPT", 200, "https://chatgpt.com/", nil, "<title>ChatGPT</title>", 150, nil),
		classifyAIResponse("Gemini", 200, "https://gemini.google.com/app", nil, "<title>Gemini</title>", 180, nil),
	}
	resOK := evalAI(allOK)
	if resOK.Status != "pass" || resOK.Score != 15 {
		t.Fatalf("allOK got %+v", resOK)
	}

	cfHeaders := http.Header{"Cf-Mitigated": []string{"challenge"}}
	cfMix := []aiServiceStatus{
		classifyAIResponse("Claude", 403, "https://claude.ai/login", cfHeaders, "Just a moment...", 90, nil),
		classifyAIResponse("ChatGPT", 200, "https://chatgpt.com/", nil, "ok", 100, nil),
		classifyAIResponse("Gemini", 403, "https://gemini.google.com/faq", nil, "Gemini isn't currently supported in your country", 110, nil),
	}
	if cfMix[0].State != "challenge" {
		t.Fatalf("expected CF challenge, got %+v", cfMix[0])
	}
	if cfMix[2].State != "blocked" {
		t.Fatalf("expected Gemini region blocked, got %+v", cfMix[2])
	}
	resMix := evalAI(cfMix)
	if resMix.Status != "warn" || resMix.Risk != "中" {
		t.Fatalf("cfMix got %+v", resMix)
	}

	claudeBlocked := []aiServiceStatus{
		classifyAIResponse("Claude", 403, "https://claude.ai/app-unavailable-in-region", nil, "App unavailable", 80, nil),
		classifyAIResponse("ChatGPT", 200, "https://chatgpt.com/", nil, "ok", 90, nil),
		classifyAIResponse("Gemini", 200, "https://gemini.google.com/", nil, "ok", 100, nil),
	}
	resClaudeFail := evalAI(claudeBlocked)
	if resClaudeFail.Status != "fail" || resClaudeFail.Score > 5 {
		t.Fatalf("claudeBlocked got %+v", resClaudeFail)
	}

	allErr := []aiServiceStatus{
		classifyAIResponse("Claude", 0, "https://claude.ai/login", nil, "", 50, errors.New("timeout")),
		classifyAIResponse("ChatGPT", 403, "https://chatgpt.com/", nil, "Access denied", 50, nil),
		classifyAIResponse("Gemini", 451, "https://gemini.google.com/", nil, "Unavailable", 50, nil),
	}
	resAllFail := evalAI(allErr)
	if resAllFail.Status != "fail" || resAllFail.Score != 0 {
		t.Fatalf("allErr got %+v", resAllFail)
	}
}

func TestEvalIPv6(t *testing.T) {
	usIP := &IPInfo{CountryCode: "US", Country: "美国"}

	none := evalIPv6(usIP, &ipv6ProbeResult{})
	if none.Status != "pass" || none.Score != 10 {
		t.Fatalf("no ipv6 got %+v", none)
	}

	cnProxy := evalIPv6(usIP, &ipv6ProbeResult{
		ProxyIPv6: "2001:db8:1::1",
		ProxyGeo:  geoIP{IP: "2001:db8:1::1", CountryCode: "CN", Country: "中国", Region: "北京"},
	})
	if cnProxy.Status != "fail" || cnProxy.Score != 0 {
		t.Fatalf("cnProxy got %+v", cnProxy)
	}

	cnDirect := evalIPv6(usIP, &ipv6ProbeResult{
		DirectIPv6: "2001:db8:2::1",
		DirectGeo:  geoIP{IP: "2001:db8:2::1", CountryCode: "CN", Country: "中国", Region: "上海"},
	})
	if cnDirect.Status != "fail" || cnDirect.Score != 0 {
		t.Fatalf("cnDirect got %+v", cnDirect)
	}

	mismatch := evalIPv6(usIP, &ipv6ProbeResult{
		ProxyIPv6: "2001:db8:3::1",
		ProxyGeo:  geoIP{IP: "2001:db8:3::1", CountryCode: "JP", Country: "日本"},
	})
	if mismatch.Status != "warn" || mismatch.Score != 5 {
		t.Fatalf("mismatch got %+v", mismatch)
	}

	safeAndCNDirect := evalIPv6(usIP, &ipv6ProbeResult{
		ProxyIPv6:  "2001:db8:4::1",
		ProxyGeo:   geoIP{IP: "2001:db8:4::1", CountryCode: "US", Country: "美国"},
		DirectIPv6: "2001:db8:2::1",
		DirectGeo:  geoIP{IP: "2001:db8:2::1", CountryCode: "CN", Country: "中国"},
	})
	if safeAndCNDirect.Status != "warn" || safeAndCNDirect.Score != 7 {
		t.Fatalf("safeAndCNDirect got %+v", safeAndCNDirect)
	}

	matched := evalIPv6(usIP, &ipv6ProbeResult{
		ProxyIPv6: "2001:db8:4::1",
		ProxyGeo:  geoIP{IP: "2001:db8:4::1", CountryCode: "US", Country: "美国"},
	})
	if matched.Status != "pass" || matched.Score != 10 {
		t.Fatalf("matched got %+v", matched)
	}
}

func TestEvalIPWithRisk(t *testing.T) {
	base := &IPInfo{
		IP:          "203.0.113.45",
		Country:     "美国",
		CountryCode: "US",
		ISP:         "Example Telecom",
		AS:          "AS64512 Example",
	}

	dc := *base
	dc.Risk = &IPRisk{Source: "ipapi.is", IsDatacenter: true, CompanyType: "hosting"}
	resDC := evalIP(&dc, nil)
	if resDC.Status != "warn" || resDC.Score != 10 {
		t.Fatalf("datacenter risk got %+v", resDC)
	}

	tor := *base
	tor.Risk = &IPRisk{Source: "ipapi.is", IsTor: true}
	resTor := evalIP(&tor, nil)
	if resTor.Status != "fail" || resTor.Score != 0 {
		t.Fatalf("tor risk got %+v", resTor)
	}

	clean := *base
	clean.Risk = &IPRisk{Source: "ipapi.is", CompanyType: "isp", ASNType: "isp"}
	resClean := evalIP(&clean, nil)
	if resClean.Status != "pass" || resClean.Score != 20 {
		t.Fatalf("clean got %+v", resClean)
	}
}

func TestIsNewerVersion(t *testing.T) {
	cases := []struct {
		cur, lat string
		want     bool
	}{
		{"1.2.0", "v1.2.0", false},
		{"1.2.0", "v1.2.1", true},
		{"1.2.0", "v1.3.0", true},
		{"1.2.0", "v2.0.0", true},
		{"1.2.0", "v1.1.9", false},
		{"v1.2.0", "v1.2.1-beta.1", true},
		{"1.2.0", "invalid", false},
	}
	for _, tc := range cases {
		if got := isNewerVersion(tc.cur, tc.lat); got != tc.want {
			t.Errorf("isNewerVersion(%q, %q) = %v, want %v", tc.cur, tc.lat, got, tc.want)
		}
	}
}
