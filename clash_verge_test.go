package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestExtractYAMLScalar(t *testing.T) {
	src := "mode: rule\nexternal-controller: ''\nsecret: \"abc#123\"\nexternal-controller-pipe: \\\\.\\pipe\\verge-mihomo-1\ncurrent: RkFd9m9hzQri # comment\n"
	if got := extractYAMLScalar(src, "mode"); got != "rule" {
		t.Fatalf("mode = %q", got)
	}
	if got := extractYAMLScalar(src, "external-controller"); got != "" {
		t.Fatalf("external-controller = %q", got)
	}
	if got := extractYAMLScalar(src, "secret"); got != "abc#123" {
		t.Fatalf("secret = %q", got)
	}
	if got := extractYAMLScalar(src, "external-controller-pipe"); got != `\\.\pipe\verge-mihomo-1` {
		t.Fatalf("pipe = %q", got)
	}
	if got := extractYAMLScalar(src, "current"); got != "RkFd9m9hzQri" {
		t.Fatalf("current = %q", got)
	}
}

func TestSetYAMLTopScalarAndEnableVergeDNS(t *testing.T) {
	verge := "enable_tun_mode: true\r\nenable_dns_settings: null\r\nprofile_dns_settings:\r\n  AAA:\r\n    enabled: false\r\n  BBB:\r\n    enabled: false\r\nuse_default_bypass: true\r\n"
	got := enableVergeDNS(verge, "BBB")
	if !strings.Contains(got, "\r\n") {
		t.Fatalf("expected CRLF preserved")
	}
	if !strings.Contains(got, "enable_dns_settings: true") {
		t.Fatalf("expected enable_dns_settings: true, got:\n%s", got)
	}
	if !strings.Contains(got, "  AAA:\r\n    enabled: false") {
		t.Fatalf("expected AAA untouched, got:\n%s", got)
	}
	if !strings.Contains(got, "  BBB:\r\n    enabled: true") {
		t.Fatalf("expected BBB enabled, got:\n%s", got)
	}
}

func TestReplaceYAMLBlockPreservesProxiesAndRules(t *testing.T) {
	src := "mode: rule\nipv6: true\nsecret: keep-me\ndns:\n  enable: true\n  nameserver:\n  - https://dns.alidns.com/dns-query\n  fallback:\n  - https://223.5.5.5/dns-query\nproxies:\n- name: ❇️Test\nrules:\n- MATCH,Proxy\n"
	updated := setYAMLTopScalar(src, "ipv6", "false")
	updated = replaceYAMLBlock(updated, "dns", buildClashDNSBlock("cloudflare", true))

	if strings.Contains(updated, "alidns.com") {
		t.Fatalf("old nameserver still present:\n%s", updated)
	}
	if !strings.Contains(updated, "https://1.1.1.1/dns-query") || !strings.Contains(updated, "respect-rules: true") {
		t.Fatalf("new dns config missing:\n%s", updated)
	}
	if !strings.Contains(updated, "ipv6: false") || !strings.Contains(updated, "secret: keep-me") ||
		!strings.Contains(updated, "- name: ❇️Test") || !strings.Contains(updated, "- MATCH,Proxy") {
		t.Fatalf("surrounding sections corrupted:\n%s", updated)
	}
}

func TestClashVergeBackupApplyRestoreRoundTrip(t *testing.T) {
	origReload := reloadMihomoFn
	reloadMihomoFn = func(_, _ string) (bool, error) { return true, nil }
	defer func() { reloadMihomoFn = origReload }()

	dir := t.TempDir()
	origDNS := "# old dns\nenable: true\nnameserver:\n- https://dns.alidns.com/dns-query\n"
	origVerge := "enable_dns_settings: null\nprofile_dns_settings:\n  P1:\n    enabled: false\n"
	origCfg := "mixed-port: 7897\nipv6: true\n"
	origRuntime := "mode: rule\nipv6: true\ndns:\n  enable: true\n  nameserver:\n  - https://doh.pub/dns-query\nrules:\n- MATCH,Proxy\n"
	origProfiles := "current: P1\n"

	write := func(name, content string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("dns_config.yaml", origDNS)
	write("verge.yaml", origVerge)
	write("config.yaml", origCfg)
	write("clash-verge.yaml", origRuntime)
	write("profiles.yaml", origProfiles)

	bk, err := backupClashVerge(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := applyClashVergeDNS(dir, "google"); err != nil {
		t.Fatal(err)
	}

	gotRuntime, _ := os.ReadFile(filepath.Join(dir, "clash-verge.yaml"))
	if !strings.Contains(string(gotRuntime), "https://8.8.8.8/dns-query") || !strings.Contains(string(gotRuntime), "ipv6: true") {
		t.Fatalf("runtime yaml not updated or ipv6 changed:\n%s", string(gotRuntime))
	}
	gotVerge, _ := os.ReadFile(filepath.Join(dir, "verge.yaml"))
	if !strings.Contains(string(gotVerge), "enable_dns_settings: true") || !strings.Contains(string(gotVerge), "enabled: true") {
		t.Fatalf("verge yaml not updated:\n%s", string(gotVerge))
	}

	if _, err := restoreClashVergeBackup(bk); err != nil {
		t.Fatal(err)
	}
	check := func(name, want string) {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil || string(b) != want {
			t.Fatalf("%s mismatch: err=%v\ngot:\n%s\nwant:\n%s", name, err, string(b), want)
		}
	}
	check("dns_config.yaml", origDNS)
	check("verge.yaml", origVerge)
	check("config.yaml", origCfg)
	check("clash-verge.yaml", origRuntime)
}

func TestPrepareMihomoReloadPayload(t *testing.T) {
	src := "mode: rule\nexternal-controller-pipe: \\\\.\\pipe\\old\nexternal-controller-unix: /tmp/old.sock\n"
	if runtime.GOOS == "windows" {
		got := prepareMihomoReloadPayload(src, `\\.\pipe\verge-mihomo-production-123`)
		if extractYAMLScalar(got, "external-controller-pipe") != `\\.\pipe\verge-mihomo-production-123` {
			t.Fatalf("pipe not preserved: %s", got)
		}
	} else if runtime.GOOS == "darwin" {
		got := prepareMihomoReloadPayload(src, "/tmp/verge/new.sock")
		if extractYAMLScalar(got, "external-controller-unix") != "/tmp/verge/new.sock" {
			t.Fatalf("unix socket not preserved: %s", got)
		}
	}
}
