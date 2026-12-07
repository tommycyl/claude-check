package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type ChromiumFileBackup struct {
	Path        string `json:"path"`
	IsLocal     bool   `json:"isLocal,omitempty"`
	HadIntl     bool   `json:"hadIntl"`
	HadAccept   bool   `json:"hadAccept,omitempty"`
	Accept      string `json:"accept,omitempty"`
	HadSelected bool   `json:"hadSelected,omitempty"`
	Selected    string `json:"selected,omitempty"`
	HadLocale   bool   `json:"hadLocale,omitempty"`
	Locale      string `json:"locale,omitempty"`
}

type BrowserBackup struct {
	Name  string               `json:"name"` // "Chrome" | "Edge"
	Files []ChromiumFileBackup `json:"files"`
}

type SafariLangBackup struct {
	Existed bool     `json:"existed"`
	Tags    []string `json:"tags,omitempty"`
}

type browserRoot struct {
	Name    string
	UserDir string
}

type browserLangStatus struct {
	Name    string
	Primary string
}

var (
	chromiumRootsFn      = chromiumRoots
	detectBrowserLangsFn = detectBrowserLangs
	browserRunningFn     = browserRunningInfo
	stopBrowserFn        = stopBrowser
	startBrowserFn       = startBrowser
	detectSafariLangFn   = detectSafariLang
	applySafariLangFn    = applySafariLang
	restoreSafariLangFn  = restoreSafariLang
)

func buildAcceptLanguages(targetTag, existing string) string {
	seen := map[string]bool{}
	var out []string
	add := func(tag string) {
		tag = strings.TrimSpace(tag)
		if tag == "" {
			return
		}
		key := strings.ToLower(tag)
		if seen[key] {
			return
		}
		seen[key] = true
		out = append(out, tag)
	}
	add(targetTag)
	if p := langPrefix(targetTag); p != "" && p != strings.ToLower(targetTag) {
		add(p)
	}
	for _, part := range strings.Split(existing, ",") {
		add(part)
	}
	return strings.Join(out, ",")
}

func buildSelectedLanguages(targetTag, existing string) string {
	seen := map[string]bool{}
	var out []string
	add := func(tag string) {
		tag = strings.TrimSpace(tag)
		if tag == "" {
			return
		}
		key := strings.ToLower(tag)
		if seen[key] {
			return
		}
		seen[key] = true
		out = append(out, tag)
	}
	add(targetTag)
	for _, part := range strings.Split(existing, ",") {
		add(part)
	}
	return strings.Join(out, ",")
}

func decodeJSONPreserveNumbers(raw []byte) (map[string]any, error) {
	root := map[string]any{}
	if len(bytes.TrimSpace(raw)) == 0 {
		return root, nil
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&root); err != nil {
		return nil, err
	}
	return root, nil
}

func patchChromiumPrefs(raw []byte, targetTag string) ([]byte, ChromiumFileBackup, error) {
	var bk ChromiumFileBackup
	root, err := decodeJSONPreserveNumbers(raw)
	if err != nil {
		return nil, bk, err
	}
	intl, hadIntl := root["intl"].(map[string]any)
	bk.HadIntl = hadIntl
	if !hadIntl || intl == nil {
		intl = map[string]any{}
	}

	if v, ok := intl["accept_languages"].(string); ok {
		bk.HadAccept, bk.Accept = true, v
	}
	if v, ok := intl["selected_languages"].(string); ok {
		bk.HadSelected, bk.Selected = true, v
	}

	intl["accept_languages"] = buildAcceptLanguages(targetTag, bk.Accept)
	intl["selected_languages"] = buildSelectedLanguages(targetTag, bk.Selected)
	root["intl"] = intl

	out, err := json.Marshal(root)
	return out, bk, err
}

func restoreChromiumPrefs(raw []byte, bk ChromiumFileBackup) ([]byte, error) {
	root, err := decodeJSONPreserveNumbers(raw)
	if err != nil {
		return nil, err
	}
	intl, ok := root["intl"].(map[string]any)
	if !ok || intl == nil {
		return raw, nil
	}

	if bk.HadAccept {
		intl["accept_languages"] = bk.Accept
	} else {
		delete(intl, "accept_languages")
	}
	if bk.HadSelected {
		intl["selected_languages"] = bk.Selected
	} else {
		delete(intl, "selected_languages")
	}

	if !bk.HadIntl && len(intl) == 0 {
		delete(root, "intl")
	} else {
		root["intl"] = intl
	}
	return json.Marshal(root)
}

func patchChromiumLocalState(raw []byte, targetTag string) ([]byte, ChromiumFileBackup, error) {
	bk := ChromiumFileBackup{IsLocal: true}
	root, err := decodeJSONPreserveNumbers(raw)
	if err != nil {
		return nil, bk, err
	}
	intl, hadIntl := root["intl"].(map[string]any)
	bk.HadIntl = hadIntl
	if !hadIntl || intl == nil {
		intl = map[string]any{}
	}

	if v, ok := intl["app_locale"].(string); ok {
		bk.HadLocale, bk.Locale = true, v
	}
	intl["app_locale"] = targetTag
	root["intl"] = intl

	out, err := json.Marshal(root)
	return out, bk, err
}

func restoreChromiumLocalState(raw []byte, bk ChromiumFileBackup) ([]byte, error) {
	root, err := decodeJSONPreserveNumbers(raw)
	if err != nil {
		return nil, err
	}
	intl, ok := root["intl"].(map[string]any)
	if !ok || intl == nil {
		return raw, nil
	}

	if bk.HadLocale {
		intl["app_locale"] = bk.Locale
	} else {
		delete(intl, "app_locale")
	}

	if !bk.HadIntl && len(intl) == 0 {
		delete(root, "intl")
	} else {
		root["intl"] = intl
	}
	return json.Marshal(root)
}

func chromiumProfileFiles(userDir string) (localState string, prefs []string) {
	ls := filepath.Join(userDir, "Local State")
	if fileExists(ls) {
		localState = ls
	}
	def := filepath.Join(userDir, "Default", "Preferences")
	if fileExists(def) {
		prefs = append(prefs, def)
	}
	matches, _ := filepath.Glob(filepath.Join(userDir, "Profile *", "Preferences"))
	sort.Strings(matches)
	for _, m := range matches {
		if fileExists(m) {
			prefs = append(prefs, m)
		}
	}
	return localState, prefs
}

func firstTagFromList(s string) string {
	for _, part := range strings.Split(s, ",") {
		if t := strings.TrimSpace(part); t != "" {
			return t
		}
	}
	return ""
}

func readChromiumPrimaryLang(userDir string) string {
	ls, prefs := chromiumProfileFiles(userDir)
	for _, p := range prefs {
		raw, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		root, err := decodeJSONPreserveNumbers(raw)
		if err != nil {
			continue
		}
		intl, _ := root["intl"].(map[string]any)
		if intl == nil {
			continue
		}
		if s, _ := intl["accept_languages"].(string); s != "" {
			if t := firstTagFromList(s); t != "" {
				return t
			}
		}
		if s, _ := intl["selected_languages"].(string); s != "" {
			if t := firstTagFromList(s); t != "" {
				return t
			}
		}
	}
	if ls != "" {
		if raw, err := os.ReadFile(ls); err == nil {
			if root, err := decodeJSONPreserveNumbers(raw); err == nil {
				if intl, _ := root["intl"].(map[string]any); intl != nil {
					if s, _ := intl["app_locale"].(string); s != "" {
						return strings.TrimSpace(s)
					}
				}
			}
		}
	}
	return ""
}

func detectBrowserLangs() []browserLangStatus {
	var out []browserLangStatus
	for _, r := range chromiumRootsFn() {
		out = append(out, browserLangStatus{
			Name:    r.Name,
			Primary: readChromiumPrimaryLang(r.UserDir),
		})
	}
	if tag := detectSafariLangFn(); tag != "" {
		out = append(out, browserLangStatus{Name: "Safari", Primary: tag})
	}
	return out
}

func getRunningBrowsers() []string {
	var running []string
	for _, name := range []string{"Chrome", "Edge", "Safari"} {
		if ok, _ := browserRunningFn(name); ok {
			running = append(running, name)
		}
	}
	return running
}

func applyBrowsersLanguage(targetTag string, curTags []string, needBackup bool) ([]BrowserBackup, *SafariLangBackup, []string, []string, error) {
	backups, safariBk, updated, restarted, _, err := applyBrowsersLanguageOpt(targetTag, curTags, needBackup, true)
	return backups, safariBk, updated, restarted, err
}

func applyBrowsersLanguageOpt(targetTag string, curTags []string, needBackup, restartBrowsers bool) ([]BrowserBackup, *SafariLangBackup, []string, []string, []string, error) {
	var backups []BrowserBackup
	var updated, restarted, skipped []string

	for _, r := range chromiumRootsFn() {
		ls, prefs := chromiumProfileFiles(r.UserDir)
		if ls == "" && len(prefs) == 0 {
			continue
		}
		wasRunning, exePath := browserRunningFn(r.Name)
		if wasRunning && !restartBrowsers {
			skipped = append(skipped, r.Name)
			continue
		}
		if wasRunning {
			if err := stopBrowserFn(r.Name); err != nil {
				return backups, nil, updated, restarted, skipped, fmt.Errorf("关闭 %s 失败: %w", r.Name, err)
			}
		}

		bb := BrowserBackup{Name: r.Name}
		if ls != "" {
			raw, err := os.ReadFile(ls)
			if err == nil {
				patched, fbk, perr := patchChromiumLocalState(raw, targetTag)
				if perr == nil {
					fbk.Path = ls
					if err := os.WriteFile(ls, patched, 0o644); err != nil {
						return backups, nil, updated, restarted, skipped, fmt.Errorf("写入 %s 失败: %w", ls, err)
					}
					bb.Files = append(bb.Files, fbk)
				}
			}
		}
		for _, p := range prefs {
			raw, err := os.ReadFile(p)
			if err != nil {
				continue
			}
			patched, fbk, perr := patchChromiumPrefs(raw, targetTag)
			if perr != nil {
				continue
			}
			fbk.Path = p
			if err := os.WriteFile(p, patched, 0o644); err != nil {
				return backups, nil, updated, restarted, skipped, fmt.Errorf("写入 %s 失败: %w", p, err)
			}
			bb.Files = append(bb.Files, fbk)
		}

		if len(bb.Files) > 0 {
			updated = append(updated, r.Name)
			if needBackup {
				backups = append(backups, bb)
			}
		}
		if wasRunning && exePath != "" {
			if err := startBrowserFn(r.Name, exePath); err == nil {
				restarted = append(restarted, r.Name)
			}
		}
	}

	safariRunning, _ := browserRunningFn("Safari")
	if safariRunning && !restartBrowsers {
		skipped = append(skipped, "Safari")
		return backups, nil, updated, restarted, skipped, nil
	}

	safariBk, sUpdated, sRestarted, err := applySafariLangFn(targetTag, curTags, needBackup)
	if err != nil {
		return backups, safariBk, updated, restarted, skipped, err
	}
	if sUpdated {
		updated = append(updated, "Safari")
	}
	if sRestarted {
		restarted = append(restarted, "Safari")
	}
	return backups, safariBk, updated, restarted, skipped, nil
}

func restoreBrowsersLanguage(backups []BrowserBackup, safariBk *SafariLangBackup) ([]string, error) {
	restarted, _, err := restoreBrowsersLanguageOpt(backups, safariBk, true)
	return restarted, err
}

func restoreBrowsersLanguageOpt(backups []BrowserBackup, safariBk *SafariLangBackup, restartBrowsers bool) ([]string, []string, error) {
	var restarted, skipped []string
	for _, bb := range backups {
		if len(bb.Files) == 0 {
			continue
		}
		wasRunning, exePath := browserRunningFn(bb.Name)
		if wasRunning && !restartBrowsers {
			skipped = append(skipped, bb.Name)
			continue
		}
		if wasRunning {
			if err := stopBrowserFn(bb.Name); err != nil {
				return restarted, skipped, fmt.Errorf("关闭 %s 失败: %w", bb.Name, err)
			}
		}
		for _, fbk := range bb.Files {
			raw, err := os.ReadFile(fbk.Path)
			if err != nil {
				if os.IsNotExist(err) {
					continue
				}
				return restarted, skipped, fmt.Errorf("读取 %s 失败: %w", fbk.Path, err)
			}
			var restored []byte
			if fbk.IsLocal {
				restored, err = restoreChromiumLocalState(raw, fbk)
			} else {
				restored, err = restoreChromiumPrefs(raw, fbk)
			}
			if err != nil {
				return restarted, skipped, fmt.Errorf("还原 %s 失败: %w", fbk.Path, err)
			}
			if err := os.WriteFile(fbk.Path, restored, 0o644); err != nil {
				return restarted, skipped, fmt.Errorf("写入 %s 失败: %w", fbk.Path, err)
			}
		}
		if wasRunning && exePath != "" {
			if err := startBrowserFn(bb.Name, exePath); err == nil {
				restarted = append(restarted, bb.Name)
			}
		}
	}

	if safariBk != nil {
		safariRunning, _ := browserRunningFn("Safari")
		if safariRunning && !restartBrowsers {
			skipped = append(skipped, "Safari")
			return restarted, skipped, nil
		}
		sRestarted, err := restoreSafariLangFn(safariBk)
		if err != nil {
			return restarted, skipped, err
		}
		if sRestarted {
			restarted = append(restarted, "Safari")
		}
	}
	return restarted, skipped, nil
}

func syncBrowsersTimezone() []string {
	return syncBrowsersTimezoneOpt(true)
}

func syncBrowsersTimezoneOpt(restartBrowsers bool) []string {
	if !restartBrowsers {
		return nil
	}
	var restarted []string
	for _, name := range []string{"Chrome", "Edge", "Safari"} {
		running, target := browserRunningFn(name)
		if !running || target == "" {
			continue
		}
		if err := stopBrowserFn(name); err != nil {
			continue
		}
		if err := startBrowserFn(name, target); err == nil {
			restarted = append(restarted, name)
		}
	}
	return restarted
}
