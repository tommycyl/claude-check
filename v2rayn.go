package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"
)

type v2rayNEnv struct {
	ConfigPath string
	ExePath    string
	Running    bool
}

type V2rayNBackup struct {
	ConfigPath string `json:"configPath"`
	ExePath    string `json:"exePath,omitempty"`
	Content    string `json:"content"`
}

var v2rayNDNSPresets = map[string]string{
	"cloudflare": "https://1.1.1.1/dns-query",
	"google":     "https://8.8.8.8/dns-query",
	"quad9":      "https://9.9.9.9/dns-query",
}

var (
	detectV2rayNFn   = detectV2rayN
	stopV2rayNFn     = stopV2rayN
	startV2rayNFn    = startV2rayN
	v2rayRestartWait = 2 * time.Second
)

func findJSONKeyCI(m map[string]any, target string) string {
	for k := range m {
		if strings.EqualFold(k, target) {
			return k
		}
	}
	return target
}

func patchV2rayNConfig(raw []byte, preset string) ([]byte, error) {
	remote, ok := v2rayNDNSPresets[preset]
	if !ok {
		remote = v2rayNDNSPresets["cloudflare"]
	}

	root := map[string]any{}
	if len(strings.TrimSpace(string(raw))) > 0 {
		if err := json.Unmarshal(raw, &root); err != nil {
			return nil, fmt.Errorf("解析 guiNConfig.json 失败: %w", err)
		}
	}

	dnsKey := findJSONKeyCI(root, "SimpleDNSItem")
	var dnsObj map[string]any
	if existing, ok := root[dnsKey].(map[string]any); ok && existing != nil {
		dnsObj = existing
	} else {
		dnsObj = map[string]any{}
	}

	remoteKey := findJSONKeyCI(dnsObj, "RemoteDNS")
	fakeIPKey := findJSONKeyCI(dnsObj, "FakeIP")
	directKey := findJSONKeyCI(dnsObj, "DirectDNS")
	bootKey := findJSONKeyCI(dnsObj, "BootstrapDNS")

	dnsObj[remoteKey] = remote
	dnsObj[fakeIPKey] = true
	if v, _ := dnsObj[directKey].(string); strings.TrimSpace(v) == "" {
		dnsObj[directKey] = "223.5.5.5"
	}
	if v, _ := dnsObj[bootKey].(string); strings.TrimSpace(v) == "" {
		dnsObj[bootKey] = "223.5.5.5"
	}

	root[dnsKey] = dnsObj
	out, err := json.MarshalIndent(root, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(out, '\n'), nil
}

func applyV2rayNWithBackup(env *v2rayNEnv, preset string, needBackup bool) (*V2rayNBackup, bool, error) {
	if env.Running {
		if err := stopV2rayNFn(); err != nil {
			return nil, false, fmt.Errorf("停止 v2rayN 失败: %w", err)
		}
	}

	raw, err := os.ReadFile(env.ConfigPath)
	if err != nil {
		return nil, false, fmt.Errorf("读取 %s 失败: %w", env.ConfigPath, err)
	}

	var bk *V2rayNBackup
	if needBackup {
		bk = &V2rayNBackup{
			ConfigPath: env.ConfigPath,
			ExePath:    env.ExePath,
			Content:    string(raw),
		}
	}

	patched, err := patchV2rayNConfig(raw, preset)
	if err != nil {
		return nil, false, err
	}
	if err := os.WriteFile(env.ConfigPath, patched, 0o644); err != nil {
		return nil, false, fmt.Errorf("写入 %s 失败: %w", env.ConfigPath, err)
	}

	restarted := false
	if env.Running && env.ExePath != "" {
		if err := startV2rayNFn(env.ExePath); err == nil {
			restarted = true
			if v2rayRestartWait > 0 {
				time.Sleep(v2rayRestartWait)
			}
		}
	}
	return bk, restarted, nil
}

func restoreV2rayNBackup(bk *V2rayNBackup) (bool, error) {
	if bk == nil || bk.ConfigPath == "" {
		return false, nil
	}
	cur := detectV2rayNFn()
	wasRunning := cur != nil && cur.Running
	exe := bk.ExePath
	if cur != nil && cur.ExePath != "" {
		exe = cur.ExePath
	}
	if wasRunning {
		if err := stopV2rayNFn(); err != nil {
			return false, fmt.Errorf("停止 v2rayN 失败: %w", err)
		}
	}
	if err := os.WriteFile(bk.ConfigPath, []byte(bk.Content), 0o644); err != nil {
		return false, fmt.Errorf("恢复 %s 失败: %w", bk.ConfigPath, err)
	}
	if wasRunning && exe != "" {
		if err := startV2rayNFn(exe); err == nil {
			if v2rayRestartWait > 0 {
				time.Sleep(v2rayRestartWait)
			}
			return true, nil
		}
	}
	return false, nil
}
