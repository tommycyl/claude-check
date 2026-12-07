package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type MihomoClientBackup struct {
	Kind        string            `json:"kind"`
	Name        string            `json:"name"`
	Dir         string            `json:"dir"`
	RuntimeFile string            `json:"runtimeFile"`
	Files       map[string]string `json:"files"`
	Exist       map[string]bool   `json:"exist"`
}

type mihomoClientEnv struct {
	Kind         string
	Name         string
	Dir          string
	RuntimeFile  string
	PatchFiles   []string
	PipeKeywords []string
	UnixGlobs    []string
	Running      bool
}

var (
	detectMihomoClientsFn = detectMihomoClients
	reloadMihomoClientFn  = reloadMihomoClient
)

type mihomoClientSpec struct {
	kind         string
	name         string
	dirNames     []string
	pipeKeywords []string
	unixGlobs    []string
	probeDir     func(dir string) (runtimeFile string, patchFiles []string, ok bool)
}

var mihomoClientSpecs = []mihomoClientSpec{
	{
		kind:         "mihomo-party",
		name:         "Mihomo Party",
		dirNames:     []string{"mihomo-party", "clash-party"},
		pipeKeywords: []string{"mihomoparty", "mihomo-party", "clash-party"},
		unixGlobs:    []string{"/tmp/mihomo-party*.sock", "/tmp/clash-party*.sock"},
		probeDir: func(dir string) (string, []string, bool) {
			candidates := []string{filepath.Join("work", "config.yaml"), "mihomo.yaml"}
			var patch []string
			runtimeFile := ""
			for _, rel := range candidates {
				if fileExists(filepath.Join(dir, rel)) {
					patch = append(patch, rel)
					if runtimeFile == "" {
						runtimeFile = rel
					}
				}
			}
			return runtimeFile, patch, len(patch) > 0
		},
	},
	{
		kind:         "clash-nyanpasu",
		name:         "Clash Nyanpasu",
		dirNames:     []string{"com.github.libnyanpasu.clash-nyanpasu", "clash-nyanpasu"},
		pipeKeywords: []string{"nyanpasu"},
		unixGlobs:    []string{"/tmp/nyanpasu*.sock", "/tmp/clash-nyanpasu*.sock"},
		probeDir: func(dir string) (string, []string, bool) {
			hasMarker := fileExists(filepath.Join(dir, "clash-config.yaml")) ||
				fileExists(filepath.Join(dir, "nyanpasu-config.yaml"))
			var patch []string
			runtimeFile := ""
			for _, rel := range []string{"clash-config.yaml", "config.yaml"} {
				p := filepath.Join(dir, rel)
				if fileExists(p) && (hasMarker || looksLikeMihomoConfig(p)) {
					patch = append(patch, rel)
					if runtimeFile == "" {
						runtimeFile = rel
					}
				}
			}
			return runtimeFile, patch, len(patch) > 0
		},
	},
	{
		kind:         "flclash",
		name:         "FlClash",
		dirNames:     []string{"com.chen08209.flclash", "FlClash", "com.follow.clash"},
		pipeKeywords: []string{"flclash"},
		unixGlobs:    []string{"/tmp/flclash*.sock"},
		probeDir: func(dir string) (string, []string, bool) {
			cfg := filepath.Join(dir, "config.yaml")
			if fileExists(cfg) && looksLikeMihomoConfig(cfg) {
				return "config.yaml", []string{"config.yaml"}, true
			}
			return "", nil, false
		},
	},
}

func looksLikeMihomoConfig(path string) bool {
	b, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	s := string(b)
	for _, k := range []string{"mixed-port:", "port:", "proxies:", "proxy-groups:", "rules:", "dns:"} {
		if extractYAMLScalar(s, strings.TrimSuffix(k, ":")) != "" || strings.Contains(s, "\n"+k) || strings.HasPrefix(s, k) {
			return true
		}
	}
	return false
}

func mihomoConfigSearchRoots() []string {
	var roots []string
	if cfgDir, err := os.UserConfigDir(); err == nil && cfgDir != "" {
		roots = append(roots, cfgDir)
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		dotCfg := filepath.Join(home, ".config")
		if len(roots) == 0 || !strings.EqualFold(roots[0], dotCfg) {
			roots = append(roots, dotCfg)
		}
	}
	return roots
}

func probeMihomoClientSpec(spec mihomoClientSpec, roots []string) *mihomoClientEnv {
	for _, root := range roots {
		for _, dn := range spec.dirNames {
			dir := filepath.Join(root, dn)
			rt, patch, ok := spec.probeDir(dir)
			if !ok {
				continue
			}
			env := &mihomoClientEnv{
				Kind:         spec.kind,
				Name:         spec.name,
				Dir:          dir,
				RuntimeFile:  rt,
				PatchFiles:   patch,
				PipeKeywords: spec.pipeKeywords,
				UnixGlobs:    spec.unixGlobs,
			}
			env.Running = isMihomoClientRunning(env)
			return env
		}
	}
	return nil
}

func detectMihomoClients() []*mihomoClientEnv {
	roots := mihomoConfigSearchRoots()
	var out []*mihomoClientEnv
	for _, spec := range mihomoClientSpecs {
		if env := probeMihomoClientSpec(spec, roots); env != nil {
			out = append(out, env)
		}
	}
	return out
}

func findMihomoSpec(kind string) (mihomoClientSpec, bool) {
	for _, spec := range mihomoClientSpecs {
		if spec.kind == kind {
			return spec, true
		}
	}
	return mihomoClientSpec{}, false
}

func controllerHints(runtimeYAML string) (pipeHint, unixHint, tcpAddr, secret string) {
	return extractYAMLScalar(runtimeYAML, "external-controller-pipe"),
		extractYAMLScalar(runtimeYAML, "external-controller-unix"),
		extractYAMLScalar(runtimeYAML, "external-controller"),
		extractYAMLScalar(runtimeYAML, "secret")
}

func isMihomoClientRunning(env *mihomoClientEnv) bool {
	if env == nil || env.Dir == "" {
		return false
	}
	var pipeHint, unixHint, tcpAddr string
	if env.RuntimeFile != "" {
		if data, err := os.ReadFile(filepath.Join(env.Dir, env.RuntimeFile)); err == nil {
			pipeHint, unixHint, tcpAddr, _ = controllerHints(string(data))
		}
	}
	_, _, activeEndpoint, err := dialMihomoControllerFor(pipeHint, unixHint, tcpAddr, env.PipeKeywords, env.UnixGlobs)
	return err == nil && (activeEndpoint != "" || tcpAddr != "")
}

func backupMihomoClient(env *mihomoClientEnv) (*MihomoClientBackup, error) {
	if env == nil {
		return nil, nil
	}
	bk := &MihomoClientBackup{
		Kind:        env.Kind,
		Name:        env.Name,
		Dir:         env.Dir,
		RuntimeFile: env.RuntimeFile,
		Files:       map[string]string{},
		Exist:       map[string]bool{},
	}
	for _, rel := range env.PatchFiles {
		p := filepath.Join(env.Dir, rel)
		data, err := os.ReadFile(p)
		if err == nil {
			bk.Exist[rel] = true
			bk.Files[rel] = string(data)
		} else if os.IsNotExist(err) {
			bk.Exist[rel] = false
		} else {
			return nil, fmt.Errorf("读取 %s 失败: %w", rel, err)
		}
	}
	return bk, nil
}

func applyMihomoClientDNS(env *mihomoClientEnv, preset string) (bool, error) {
	if env == nil {
		return false, fmt.Errorf("未检测到可用的 Mihomo 客户端")
	}
	dnsBlock := buildClashDNSBlock(preset, true)
	var runtimeYAML string
	for _, rel := range env.PatchFiles {
		p := filepath.Join(env.Dir, rel)
		data, err := os.ReadFile(p)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return false, fmt.Errorf("读取 %s 失败: %w", rel, err)
		}
		updated := replaceYAMLBlock(string(data), "dns", dnsBlock)
		if err := os.WriteFile(p, []byte(updated), 0o644); err != nil {
			return false, fmt.Errorf("写入 %s 失败: %w", rel, err)
		}
		if rel == env.RuntimeFile {
			runtimeYAML = updated
		}
	}
	if runtimeYAML == "" {
		return false, nil
	}
	return reloadMihomoClientFn(env, runtimeYAML)
}

func restoreMihomoClientBackup(bk *MihomoClientBackup) (bool, error) {
	if bk == nil || bk.Dir == "" {
		return false, nil
	}
	for rel, existed := range bk.Exist {
		p := filepath.Join(bk.Dir, rel)
		if existed {
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				return false, err
			}
			if err := os.WriteFile(p, []byte(bk.Files[rel]), 0o644); err != nil {
				return false, fmt.Errorf("恢复 %s 失败: %w", rel, err)
			}
		} else {
			if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
				return false, fmt.Errorf("清理 %s 失败: %w", rel, err)
			}
		}
	}
	if bk.RuntimeFile != "" && bk.Exist[bk.RuntimeFile] {
		spec, _ := findMihomoSpec(bk.Kind)
		env := &mihomoClientEnv{
			Kind:         bk.Kind,
			Name:         bk.Name,
			Dir:          bk.Dir,
			RuntimeFile:  bk.RuntimeFile,
			PipeKeywords: spec.pipeKeywords,
			UnixGlobs:    spec.unixGlobs,
		}
		return reloadMihomoClientFn(env, bk.Files[bk.RuntimeFile])
	}
	return false, nil
}

func sendMihomoReload(runtimeYAML string, pipeKeywords, unixGlobs []string) (bool, error) {
	pipeHint, unixHint, tcpAddr, secret := controllerHints(runtimeYAML)
	client, baseURL, activeEndpoint, err := dialMihomoControllerFor(pipeHint, unixHint, tcpAddr, pipeKeywords, unixGlobs)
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

func reloadMihomoClient(env *mihomoClientEnv, runtimeYAML string) (bool, error) {
	if env == nil {
		return false, nil
	}
	return sendMihomoReload(runtimeYAML, env.PipeKeywords, env.UnixGlobs)
}
