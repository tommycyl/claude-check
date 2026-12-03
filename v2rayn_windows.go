//go:build windows

package main

import (
	"os"
	"path/filepath"
	"strings"
)

func detectV2rayN() *v2rayNEnv {
	exe, _ := runPS(`$p = Get-Process -Name 'v2rayN' -ErrorAction SilentlyContinue | Select-Object -First 1
if ($p -and $p.Path) { $p.Path }`)
	exe = strings.TrimSpace(exe)
	running := exe != ""

	var candidates []string
	if exe != "" {
		candidates = append(candidates, filepath.Join(filepath.Dir(exe), "guiConfigs", "guiNConfig.json"))
	}
	if appData := os.Getenv("APPDATA"); appData != "" {
		candidates = append(candidates, filepath.Join(appData, "v2rayN", "guiConfigs", "guiNConfig.json"))
	}
	if localAppData := os.Getenv("LOCALAPPDATA"); localAppData != "" {
		candidates = append(candidates, filepath.Join(localAppData, "v2rayN", "guiConfigs", "guiNConfig.json"))
	}

	for _, cfg := range candidates {
		if fileExists(cfg) {
			return &v2rayNEnv{
				ConfigPath: cfg,
				ExePath:    exe,
				Running:    running,
			}
		}
	}
	return nil
}

func stopV2rayN() error {
	_, err := runPS(`$procs = @(Get-Process -Name 'v2rayN' -ErrorAction SilentlyContinue)
if ($procs.Count -eq 0) { exit 0 }
foreach ($p in $procs) {
  try { $null = $p.CloseMainWindow() } catch {}
}
for ($i = 0; $i -lt 25; $i++) {
  Start-Sleep -Milliseconds 100
  if ((Get-Process -Name 'v2rayN' -ErrorAction SilentlyContinue).Count -eq 0) { break }
}
Stop-Process -Name 'v2rayN' -Force -ErrorAction SilentlyContinue
Start-Sleep -Milliseconds 400`)
	return err
}

func startV2rayN(exePath string) error {
	_, err := runPS(
		"Start-Process -FilePath " + psQuote(exePath) +
			" -WorkingDirectory " + psQuote(filepath.Dir(exePath)),
	)
	return err
}
