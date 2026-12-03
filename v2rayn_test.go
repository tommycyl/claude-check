package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPatchV2rayNConfig(t *testing.T) {
	// PascalCase with existing DirectDNS & unrelated keys
	rawPascal := []byte(`{
  "Inbound": [{"LocalPort": 10808}],
  "SimpleDNSItem": {
    "FakeIP": false,
    "BlockAAAAQuery": false,
    "DirectDNS": "119.29.29.29",
    "RemoteDNS": "https://dns.alidns.com/dns-query",
    "BootstrapDNS": ""
  }
}`)
	out, err := patchV2rayNConfig(rawPascal, "cloudflare")
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(out, &m); err != nil {
		t.Fatal(err)
	}
	if m["Inbound"] == nil {
		t.Fatalf("unrelated key Inbound lost")
	}
	dnsObj := m["SimpleDNSItem"].(map[string]any)
	if dnsObj["RemoteDNS"] != "https://1.1.1.1/dns-query" {
		t.Fatalf("RemoteDNS = %v", dnsObj["RemoteDNS"])
	}
	if dnsObj["FakeIP"] != true {
		t.Fatalf("FakeIP = %v", dnsObj["FakeIP"])
	}
	if dnsObj["DirectDNS"] != "119.29.29.29" {
		t.Fatalf("existing DirectDNS overwritten: %v", dnsObj["DirectDNS"])
	}
	if dnsObj["BootstrapDNS"] != "223.5.5.5" {
		t.Fatalf("empty BootstrapDNS not filled: %v", dnsObj["BootstrapDNS"])
	}
	if dnsObj["BlockAAAAQuery"] != false {
		t.Fatalf("BlockAAAAQuery changed: %v", dnsObj["BlockAAAAQuery"])
	}

	// camelCase and google/quad9 presets + missing SimpleDNSItem
	rawCamel := []byte(`{"simpleDNSItem": {"remoteDNS": "8.8.8.8"}}`)
	out2, err := patchV2rayNConfig(rawCamel, "google")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out2), `"simpleDNSItem"`) || !strings.Contains(string(out2), `"https://8.8.8.8/dns-query"`) {
		t.Fatalf("camelCase not preserved: %s", string(out2))
	}

	out3, err := patchV2rayNConfig([]byte(`{}`), "quad9")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out3), `"https://9.9.9.9/dns-query"`) {
		t.Fatalf("quad9 missing: %s", string(out3))
	}
}

func TestV2rayNBackupApplyRestoreRoundTrip(t *testing.T) {
	origDetect := detectV2rayNFn
	origStop := stopV2rayNFn
	origStart := startV2rayNFn
	origWait := v2rayRestartWait
	defer func() {
		detectV2rayNFn = origDetect
		stopV2rayNFn = origStop
		startV2rayNFn = origStart
		v2rayRestartWait = origWait
	}()
	v2rayRestartWait = 0

	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "guiNConfig.json")
	origContent := "{\n  \"CoreBasicItem\": {\"logEnabled\": false},\n  \"SimpleDNSItem\": {\n    \"FakeIP\": false,\n    \"RemoteDNS\": \"https://doh.pub/dns-query\"\n  }\n}\n"
	if err := os.WriteFile(cfgPath, []byte(origContent), 0o644); err != nil {
		t.Fatal(err)
	}

	var events []string
	env := &v2rayNEnv{ConfigPath: cfgPath, ExePath: filepath.Join(dir, "v2rayN.exe"), Running: true}
	detectV2rayNFn = func() *v2rayNEnv { return env }
	stopV2rayNFn = func() error { events = append(events, "stop"); return nil }
	startV2rayNFn = func(p string) error { events = append(events, "start:"+filepath.Base(p)); return nil }

	bk, restarted, err := applyV2rayNWithBackup(env, "cloudflare", true)
	if err != nil || !restarted || bk == nil {
		t.Fatalf("apply failed: bk=%+v restarted=%v err=%v", bk, restarted, err)
	}
	patched, _ := os.ReadFile(cfgPath)
	if !strings.Contains(string(patched), "https://1.1.1.1/dns-query") {
		t.Fatalf("patched missing DoH: %s", string(patched))
	}

	restarted, err = restoreV2rayNBackup(bk)
	if err != nil || !restarted {
		t.Fatalf("restore failed: restarted=%v err=%v", restarted, err)
	}
	restored, _ := os.ReadFile(cfgPath)
	if string(restored) != origContent {
		t.Fatalf("restore mismatch:\ngot:\n%s\nwant:\n%s", string(restored), origContent)
	}
	if strings.Join(events, ",") != "stop,start:v2rayN.exe,stop,start:v2rayN.exe" {
		t.Fatalf("unexpected lifecycle events: %v", events)
	}
}

func TestSelectProxyClient(t *testing.T) {
	v2Off := &v2rayNEnv{Running: false}
	v2On := &v2rayNEnv{Running: true}

	if got := selectProxyClient("127.0.0.1:7897", "/clash", true, nil); got != "clash-verge" {
		t.Fatalf("got %q", got)
	}
	if got := selectProxyClient("127.0.0.1:10808", "", false, v2On); got != "v2rayn" {
		t.Fatalf("got %q", got)
	}
	if got := selectProxyClient("127.0.0.1:10809", "/clash", false, v2On); got != "v2rayn" {
		t.Fatalf("got %q", got)
	}
	if got := selectProxyClient("127.0.0.1:7897", "/clash", true, v2Off); got != "clash-verge" {
		t.Fatalf("got %q", got)
	}
	if got := selectProxyClient("127.0.0.1:10808", "/clash", true, v2On); got != "v2rayn" {
		t.Fatalf("port tie-break got %q", got)
	}
	if got := selectProxyClient("127.0.0.1:7897", "", false, nil); got != "" {
		t.Fatalf("none got %q", got)
	}
}
