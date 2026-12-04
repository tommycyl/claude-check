//go:build windows

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unsafe"
)

func chromiumRoots() []browserRoot {
	localAppData := os.Getenv("LOCALAPPDATA")
	if localAppData == "" {
		return nil
	}
	candidates := []browserRoot{
		{Name: "Chrome", UserDir: filepath.Join(localAppData, "Google", "Chrome", "User Data")},
		{Name: "Edge", UserDir: filepath.Join(localAppData, "Microsoft", "Edge", "User Data")},
	}
	var out []browserRoot
	for _, c := range candidates {
		if info, err := os.Stat(c.UserDir); err == nil && info.IsDir() {
			out = append(out, c)
		}
	}
	return out
}

func browserProcessName(name string) string {
	switch name {
	case "Chrome":
		return "chrome"
	case "Edge":
		return "msedge"
	default:
		return ""
	}
}

func browserRunningInfo(name string) (bool, string) {
	proc := browserProcessName(name)
	if proc == "" {
		return false, ""
	}
	out, err := runPS(fmt.Sprintf(`$p = Get-Process -Name %s -ErrorAction SilentlyContinue | Where-Object { $_.Path } | Select-Object -First 1
if ($p) { $p.Path }`, psQuote(proc)))
	if err != nil {
		return false, ""
	}
	out = strings.TrimSpace(out)
	return out != "", out
}

func stopBrowser(name string) error {
	proc := browserProcessName(name)
	if proc == "" {
		return nil
	}
	q := psQuote(proc)
	_, err := runPS(fmt.Sprintf(`$procs = @(Get-Process -Name %s -ErrorAction SilentlyContinue)
if ($procs.Count -eq 0) { exit 0 }
foreach ($p in $procs) {
  try { $null = $p.CloseMainWindow() } catch {}
}
for ($i = 0; $i -lt 20; $i++) {
  Start-Sleep -Milliseconds 100
  if ((Get-Process -Name %s -ErrorAction SilentlyContinue).Count -eq 0) { break }
}
Stop-Process -Name %s -Force -ErrorAction SilentlyContinue
Start-Sleep -Milliseconds 400`, q, q, q))
	return err
}

func startBrowser(_ string, exePath string) error {
	_, err := runPS("Start-Process -FilePath " + psQuote(exePath) + " -ArgumentList '--restore-last-session'")
	return err
}

func detectSafariLang() string { return "" }

func applySafariLang(_ string, _ []string, _ bool) (*SafariLangBackup, bool, bool, error) {
	return nil, false, false, nil
}

func restoreSafariLang(_ *SafariLangBackup) (bool, error) {
	return false, nil
}

func broadcastTimeChange() {
	var res uintptr
	_, _, _ = sendMessageTimeoutW.Call(
		0xffff, // HWND_BROADCAST
		0x001E, // WM_TIMECHANGE
		0,
		0,
		0x0002, // SMTO_ABORTIFHUNG
		3000,
		uintptr(unsafe.Pointer(&res)),
	)
}
