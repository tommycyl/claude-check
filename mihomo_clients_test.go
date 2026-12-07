package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMihomoClientsBackupApplyRestoreRoundTrip(t *testing.T) {
	origReload := reloadMihomoClientFn
	defer func() { reloadMihomoClientFn = origReload }()

	var reloadedPayloads []string
	reloadMihomoClientFn = func(env *mihomoClientEnv, runtimeYAML string) (bool, error) {
		reloadedPayloads = append(reloadedPayloads, env.Kind+":"+extractYAMLScalar(runtimeYAML, "external-controller-pipe"))
		return true, nil
	}

	root := t.TempDir()

	// 1. Mihomo Party: app config.yaml must NOT be touched; work/config.yaml + mihomo.yaml should be patched
	mpDir := filepath.Join(root, "mihomo-party")
	if err := os.MkdirAll(filepath.Join(mpDir, "work"), 0o755); err != nil {
		t.Fatal(err)
	}
	appCfgOrig := "theme: dark\nsilentStart: true\n"
	mihomoOrig := "ipv6: true\ndns:\n  enable: true\n  nameserver:\n    - 223.5.5.5\n"
	workOrig := "mixed-port: 7890\nipv6: true\nexternal-controller-pipe: \\\\.\\pipe\\MihomoParty\\mihomo-user\ndns:\n  enable: false\nproxies:\n  - {name: US, type: socks5}\n"
	_ = os.WriteFile(filepath.Join(mpDir, "config.yaml"), []byte(appCfgOrig), 0o644)
	_ = os.WriteFile(filepath.Join(mpDir, "mihomo.yaml"), []byte(mihomoOrig), 0o644)
	_ = os.WriteFile(filepath.Join(mpDir, "work", "config.yaml"), []byte(workOrig), 0o644)

	// 2. Clash Nyanpasu
	nyDir := filepath.Join(root, "clash-nyanpasu")
	if err := os.MkdirAll(nyDir, 0o755); err != nil {
		t.Fatal(err)
	}
	nyOrig := "mixed-port: 7890\ndns:\n  enable: true\n  nameserver:\n    - 119.29.29.29\nrules:\n  - MATCH,PROXY\n"
	_ = os.WriteFile(filepath.Join(nyDir, "clash-config.yaml"), []byte(nyOrig), 0o644)

	// 3. FlClash
	flDir := filepath.Join(root, "FlClash")
	if err := os.MkdirAll(flDir, 0o755); err != nil {
		t.Fatal(err)
	}
	flOrig := "mixed-port: 7890\nmode: rule\ndns:\n  enable: true\n  nameserver:\n    - 223.6.6.6\n"
	_ = os.WriteFile(filepath.Join(flDir, "config.yaml"), []byte(flOrig), 0o644)

	var detected []*mihomoClientEnv
	for _, spec := range mihomoClientSpecs {
		if env := probeMihomoClientSpec(spec, []string{root}); env != nil {
			detected = append(detected, env)
		}
	}
	if len(detected) != 3 {
		t.Fatalf("expected 3 detected clients, got %d", len(detected))
	}

	for _, env := range detected {
		bk, err := backupMihomoClient(env)
		if err != nil {
			t.Fatalf("%s backup failed: %v", env.Kind, err)
		}
		reloaded, err := applyMihomoClientDNS(env, "google")
		if err != nil || !reloaded {
			t.Fatalf("%s apply failed: reloaded=%v err=%v", env.Kind, reloaded, err)
		}
		rtBytes, _ := os.ReadFile(filepath.Join(env.Dir, env.RuntimeFile))
		if !strings.Contains(string(rtBytes), "https://8.8.8.8/dns-query") {
			t.Fatalf("%s runtime missing Google DoH: %s", env.Kind, string(rtBytes))
		}
		if _, err := restoreMihomoClientBackup(bk); err != nil {
			t.Fatalf("%s restore failed: %v", env.Kind, err)
		}
	}

	// Verify exact restoration & Mihomo Party app config untouched
	gotApp, _ := os.ReadFile(filepath.Join(mpDir, "config.yaml"))
	if string(gotApp) != appCfgOrig {
		t.Fatalf("Mihomo Party app config.yaml was modified! got:\n%s", string(gotApp))
	}
	gotWork, _ := os.ReadFile(filepath.Join(mpDir, "work", "config.yaml"))
	if string(gotWork) != workOrig {
		t.Fatalf("Mihomo Party work/config.yaml not restored:\n%s", string(gotWork))
	}
	gotMihomo, _ := os.ReadFile(filepath.Join(mpDir, "mihomo.yaml"))
	if string(gotMihomo) != mihomoOrig {
		t.Fatalf("Mihomo Party mihomo.yaml not restored:\n%s", string(gotMihomo))
	}
	gotNy, _ := os.ReadFile(filepath.Join(nyDir, "clash-config.yaml"))
	if string(gotNy) != nyOrig {
		t.Fatalf("Clash Nyanpasu not restored:\n%s", string(gotNy))
	}
	gotFl, _ := os.ReadFile(filepath.Join(flDir, "config.yaml"))
	if string(gotFl) != flOrig {
		t.Fatalf("FlClash not restored:\n%s", string(gotFl))
	}
	if len(reloadedPayloads) != 6 {
		t.Fatalf("expected 6 reloads (apply+restore x3), got %d: %v", len(reloadedPayloads), reloadedPayloads)
	}
}
