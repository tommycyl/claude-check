//go:build darwin

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func chromiumRoots() []browserRoot {
	cfgDir, err := os.UserConfigDir()
	if err != nil {
		return nil
	}
	candidates := []browserRoot{
		{Name: "Chrome", UserDir: filepath.Join(cfgDir, "Google", "Chrome")},
		{Name: "Edge", UserDir: filepath.Join(cfgDir, "Microsoft Edge")},
	}
	var out []browserRoot
	for _, c := range candidates {
		if dirExists(c.UserDir) {
			out = append(out, c)
		}
	}
	return out
}

func darwinBrowserAppName(name string) (appName, procName string) {
	switch name {
	case "Chrome":
		return "Google Chrome", "Google Chrome"
	case "Edge":
		return "Microsoft Edge", "Microsoft Edge"
	case "Safari":
		return "Safari", "Safari"
	default:
		return "", ""
	}
}

func browserRunningInfo(name string) (bool, string) {
	appName, procName := darwinBrowserAppName(name)
	if procName == "" {
		return false, ""
	}
	out, err := runCmd("pgrep", "-x", procName)
	if err != nil || strings.TrimSpace(out) == "" {
		return false, ""
	}
	return true, appName
}

func stopBrowser(name string) error {
	appName, procName := darwinBrowserAppName(name)
	if procName == "" {
		return nil
	}
	_, _ = runCmd("osascript", "-e", fmt.Sprintf(`tell application "%s" to quit`, appName))
	for i := 0; i < 25; i++ {
		time.Sleep(100 * time.Millisecond)
		if out, err := runCmd("pgrep", "-x", procName); err != nil || strings.TrimSpace(out) == "" {
			time.Sleep(300 * time.Millisecond)
			return nil
		}
	}
	_, _ = runCmd("pkill", "-x", procName)
	time.Sleep(300 * time.Millisecond)
	return nil
}

func startBrowser(name, appName string) error {
	if name == "Safari" {
		_, err := runCmd("open", "-a", appName)
		return err
	}
	_, err := runCmd("open", "-a", appName, "--args", "--restore-last-session")
	return err
}

func safariInstalled() bool {
	return dirExists("/Applications/Safari.app") ||
		dirExists("/System/Applications/Safari.app") ||
		dirExists("/System/Volumes/Preboot/Cryptexes/App/System/Applications/Safari.app")
}

func detectSafariLang() string {
	out, err := runCmd("defaults", "read", "com.apple.Safari", "AppleLanguages")
	if err != nil {
		return ""
	}
	tags := parseAppleLanguages(out)
	if len(tags) > 0 {
		return tags[0]
	}
	return ""
}

func applySafariLang(targetTag string, curTags []string, needBackup bool) (*SafariLangBackup, bool, bool, error) {
	if !safariInstalled() {
		return nil, false, false, nil
	}
	var bk *SafariLangBackup
	if needBackup {
		bk = &SafariLangBackup{}
		if out, err := runCmd("defaults", "read", "com.apple.Safari", "AppleLanguages"); err == nil {
			bk.Existed = true
			bk.Tags = parseAppleLanguages(out)
		}
	}

	wasRunning, appName := browserRunningFn("Safari")
	if wasRunning {
		if err := stopBrowserFn("Safari"); err != nil {
			return bk, false, false, fmt.Errorf("关闭 Safari 失败: %w", err)
		}
	}

	order := []string{targetTag}
	for _, t := range curTags {
		if !strings.EqualFold(t, targetTag) {
			order = append(order, t)
		}
	}
	args := append([]string{"write", "com.apple.Safari", "AppleLanguages", "-array"}, order...)
	if _, err := runCmd("defaults", args...); err != nil {
		if strings.Contains(err.Error(), "Could not write domain") {
			restarted := false
			if wasRunning && appName != "" {
				if serr := startBrowserFn("Safari", appName); serr == nil {
					restarted = true
				}
			}
			return nil, false, restarted, nil
		}
		return bk, false, false, err
	}

	restarted := false
	if wasRunning && appName != "" {
		if err := startBrowserFn("Safari", appName); err == nil {
			restarted = true
		}
	}
	return bk, true, restarted, nil
}

func restoreSafariLang(bk *SafariLangBackup) (bool, error) {
	if bk == nil {
		return false, nil
	}
	wasRunning, appName := browserRunningFn("Safari")
	if wasRunning {
		if err := stopBrowserFn("Safari"); err != nil {
			return false, fmt.Errorf("关闭 Safari 失败: %w", err)
		}
	}

	if bk.Existed && len(bk.Tags) > 0 {
		args := append([]string{"write", "com.apple.Safari", "AppleLanguages", "-array"}, bk.Tags...)
		if _, err := runCmd("defaults", args...); err != nil {
			return false, err
		}
	} else if !bk.Existed {
		if out, err := runCmd("defaults", "delete", "com.apple.Safari", "AppleLanguages"); err != nil {
			if !strings.Contains(err.Error(), "does not exist") && !strings.Contains(out, "does not exist") {
				return false, err
			}
		}
	}

	restarted := false
	if wasRunning && appName != "" {
		if err := startBrowserFn("Safari", appName); err == nil {
			restarted = true
		}
	}
	return restarted, nil
}

func broadcastTimeChange() {}
