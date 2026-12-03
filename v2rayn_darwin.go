//go:build darwin

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

func detectV2rayN() *v2rayNEnv {
	running := false
	appPath := ""
	if pid, err := runCmd("pgrep", "-x", "v2rayN"); err == nil && strings.TrimSpace(pid) != "" {
		running = true
		firstPID := strings.Fields(pid)[0]
		if comm, err := runCmd("ps", "-p", firstPID, "-o", "comm="); err == nil {
			comm = strings.TrimSpace(comm)
			if idx := strings.Index(comm, ".app/"); idx > 0 {
				appPath = comm[:idx+4]
			} else {
				appPath = comm
			}
		}
	}
	if appPath == "" && dirExists("/Applications/v2rayN.app") {
		appPath = "/Applications/v2rayN.app"
	}

	var candidates []string
	if cfgDir, err := os.UserConfigDir(); err == nil {
		candidates = append(candidates, filepath.Join(cfgDir, "v2rayN", "guiConfigs", "guiNConfig.json"))
	}
	if home, err := os.UserHomeDir(); err == nil {
		candidates = append(candidates, filepath.Join(home, "Library", "Application Support", "v2rayN", "guiConfigs", "guiNConfig.json"))
	}

	for _, cfg := range candidates {
		if fileExists(cfg) {
			return &v2rayNEnv{
				ConfigPath: cfg,
				ExePath:    appPath,
				Running:    running,
			}
		}
	}
	return nil
}

func dirExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

func stopV2rayN() error {
	_, _ = runCmd("pkill", "-x", "v2rayN")
	for i := 0; i < 20; i++ {
		time.Sleep(100 * time.Millisecond)
		if _, err := runCmd("pgrep", "-x", "v2rayN"); err != nil {
			return nil
		}
	}
	_, _ = runCmd("pkill", "-9", "-x", "v2rayN")
	time.Sleep(300 * time.Millisecond)
	return nil
}

func startV2rayN(appPath string) error {
	if strings.HasSuffix(appPath, ".app") {
		_, err := runCmd("open", "-a", appPath)
		return err
	}
	return exec.Command(appPath).Start()
}
