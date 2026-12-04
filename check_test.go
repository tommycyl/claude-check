package main

import "testing"

func TestEvalLangSystemFirst(t *testing.T) {
	orig := detectBrowserLangsFn
	detectBrowserLangsFn = func() []browserLangStatus {
		return []browserLangStatus{{Name: "Chrome", Primary: "en-US"}, {Name: "Edge", Primary: ""}}
	}
	defer func() { detectBrowserLangsFn = orig }()

	usIP := &IPInfo{CountryCode: "US"}

	passStaleJS := evalLang(usIP, &langState{Tags: []string{"en-US", "zh-Hans-CN"}, Culture: "en-US"}, nil, ClientProbe{
		Language:  "zh-CN",
		Languages: []string{"zh-CN"},
	})
	if passStaleJS.Status != "pass" || passStaleJS.Score != 15 || passStaleJS.Fixable {
		t.Fatalf("expected pass with 15/15 and not fixable, got %+v", passStaleJS)
	}

	warnSys := evalLang(usIP, &langState{Tags: []string{"zh-Hans-CN"}, Culture: "zh-CN"}, nil, ClientProbe{
		Language: "zh-CN",
	})
	if warnSys.Status != "warn" || warnSys.Score != 5 || !warnSys.Fixable {
		t.Fatalf("expected warn with 5/15 and fixable, got %+v", warnSys)
	}
}

func TestEvalLangBrowserMismatch(t *testing.T) {
	orig := detectBrowserLangsFn
	detectBrowserLangsFn = func() []browserLangStatus {
		return []browserLangStatus{{Name: "Chrome", Primary: "zh-CN"}, {Name: "Edge", Primary: "en-US"}}
	}
	defer func() { detectBrowserLangsFn = orig }()

	usIP := &IPInfo{CountryCode: "US"}
	res := evalLang(usIP, &langState{Tags: []string{"en-US"}, Culture: "en-US"}, nil, ClientProbe{})
	if res.Status != "warn" || res.Score != 5 || !res.Fixable || res.Current != "Chrome 仍为非目标语言" {
		t.Fatalf("expected browser mismatch warn, got %+v", res)
	}
}

func TestEvalTZSystemFirst(t *testing.T) {
	laIP := &IPInfo{CountryCode: "US", Timezone: "America/Los_Angeles"}
	ipOff, ok := ianaOffset(laIP.Timezone)
	if !ok {
		t.Fatalf("failed to load America/Los_Angeles")
	}

	passStaleJS := evalTZ(laIP, &tzState{ID: "Pacific Standard Time", Offset: ipOff}, nil, ClientProbe{
		TimeZone: "Asia/Shanghai",
		TzOffset: 480,
	})
	if passStaleJS.Status != "pass" || passStaleJS.Score != 20 || passStaleJS.Fixable {
		t.Fatalf("expected pass with 20/20 and not fixable, got %+v", passStaleJS)
	}
}
