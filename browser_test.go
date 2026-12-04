package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBuildBrowserLanguageLists(t *testing.T) {
	if got := buildAcceptLanguages("en-US", "zh-CN,zh,en"); got != "en-US,en,zh-CN,zh" {
		t.Fatalf("buildAcceptLanguages = %q", got)
	}
	if got := buildAcceptLanguages("ja-JP", "ja-JP,ja,en-US"); got != "ja-JP,ja,en-US" {
		t.Fatalf("buildAcceptLanguages = %q", got)
	}
	if got := buildSelectedLanguages("en-US", "zh-CN,en,en-GB,en-US"); got != "en-US,zh-CN,en,en-GB" {
		t.Fatalf("buildSelectedLanguages = %q", got)
	}
}

func TestPatchAndRestoreChromiumPrefs(t *testing.T) {
	// Include 64-bit integer timestamp and unrelated settings, with only selected_languages initially
	orig := `{"bookmark_bar":{"show_on_all_tabs":false},"intl":{"selected_languages":"zh-CN,zh"},"profile":{"last_engagement_time":13375291847123456}}`

	patched, fbk, err := patchChromiumPrefs([]byte(orig), "en-US")
	if err != nil {
		t.Fatal(err)
	}
	if !fbk.HadIntl || fbk.HadAccept || !fbk.HadSelected || fbk.Selected != "zh-CN,zh" {
		t.Fatalf("unexpected backup: %+v", fbk)
	}
	s := string(patched)
	if !strings.Contains(s, `"accept_languages":"en-US,en"`) || !strings.Contains(s, `"selected_languages":"en-US,zh-CN,zh"`) {
		t.Fatalf("patched intl unexpected: %s", s)
	}
	if !strings.Contains(s, `13375291847123456`) {
		t.Fatalf("64-bit integer precision lost: %s", s)
	}

	restored, err := restoreChromiumPrefs(patched, fbk)
	if err != nil {
		t.Fatal(err)
	}
	rs := string(restored)
	if strings.Contains(rs, "accept_languages") || !strings.Contains(rs, `"selected_languages":"zh-CN,zh"`) {
		t.Fatalf("restored intl mismatch: %s", rs)
	}
	if !strings.Contains(rs, `13375291847123456`) {
		t.Fatalf("64-bit integer lost on restore: %s", rs)
	}

	// Test case where intl did not exist at all
	noIntl := `{"profile":{"name":"Person 1"}}`
	p2, fbk2, err := patchChromiumPrefs([]byte(noIntl), "en-US")
	if err != nil || fbk2.HadIntl {
		t.Fatalf("unexpected patch noIntl: %v %+v", err, fbk2)
	}
	r2, err := restoreChromiumPrefs(p2, fbk2)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(r2), `"intl"`) {
		t.Fatalf("expected empty intl removed, got: %s", string(r2))
	}
}

func TestPatchAndRestoreChromiumLocalState(t *testing.T) {
	orig := `{"browser":{"enabled_labs_experiments":[]},"intl":{"app_locale":"zh-CN"}}`
	patched, fbk, err := patchChromiumLocalState([]byte(orig), "en-US")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(patched), `"app_locale":"en-US"`) {
		t.Fatalf("patched local state: %s", string(patched))
	}
	restored, err := restoreChromiumLocalState(patched, fbk)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(restored), `"app_locale":"zh-CN"`) {
		t.Fatalf("restored local state: %s", string(restored))
	}
}

func TestApplyAndRestoreBrowsersRoundTrip(t *testing.T) {
	origRoots := chromiumRootsFn
	origRunning := browserRunningFn
	origStop := stopBrowserFn
	origStart := startBrowserFn
	origDetectSafari := detectSafariLangFn
	origApplySafari := applySafariLangFn
	origRestoreSafari := restoreSafariLangFn
	defer func() {
		chromiumRootsFn = origRoots
		browserRunningFn = origRunning
		stopBrowserFn = origStop
		startBrowserFn = origStart
		detectSafariLangFn = origDetectSafari
		applySafariLangFn = origApplySafari
		restoreSafariLangFn = origRestoreSafari
	}()
	detectSafariLangFn = func() string { return "" }
	applySafariLangFn = func(_ string, _ []string, _ bool) (*SafariLangBackup, bool, bool, error) {
		return nil, false, false, nil
	}
	restoreSafariLangFn = func(_ *SafariLangBackup) (bool, error) { return false, nil }

	tmp := t.TempDir()
	chromeDir := filepath.Join(tmp, "Chrome")
	edgeDir := filepath.Join(tmp, "Edge")
	for _, d := range []string{
		filepath.Join(chromeDir, "Default"),
		filepath.Join(chromeDir, "Profile 1"),
		filepath.Join(edgeDir, "Default"),
	} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	write := func(p, c string) {
		if err := os.WriteFile(p, []byte(c), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cLocal := filepath.Join(chromeDir, "Local State")
	cDef := filepath.Join(chromeDir, "Default", "Preferences")
	cProf := filepath.Join(chromeDir, "Profile 1", "Preferences")
	eDef := filepath.Join(edgeDir, "Default", "Preferences")

	write(cLocal, `{"intl":{"app_locale":"zh-CN"}}`)
	write(cDef, `{}`)
	write(cProf, `{"intl":{"accept_languages":"zh-CN,zh,en","selected_languages":"zh-CN,zh"}}`)
	write(eDef, `{"intl":{"selected_languages":"zh-CN,en"}}`)

	chromiumRootsFn = func() []browserRoot {
		return []browserRoot{{Name: "Chrome", UserDir: chromeDir}, {Name: "Edge", UserDir: edgeDir}}
	}
	var events []string
	browserRunningFn = func(name string) (bool, string) {
		if name == "Chrome" {
			return true, `C:\Program Files\Google\Chrome\Application\chrome.exe`
		}
		return false, ""
	}
	stopBrowserFn = func(name string) error {
		events = append(events, "stop:"+name)
		return nil
	}
	startBrowserFn = func(name, _ string) error {
		events = append(events, "start:"+name)
		return nil
	}

	backups, _, updated, restarted, err := applyBrowsersLanguage("en-US", []string{"en-US", "zh-Hans-CN"}, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(backups) != 2 || len(updated) != 2 {
		t.Fatalf("backups=%d updated=%v", len(backups), updated)
	}
	if strings.Join(restarted, ",") != "Chrome" {
		t.Fatalf("restarted=%v, want [Chrome]", restarted)
	}

	statuses := detectBrowserLangs()
	for _, st := range statuses {
		if st.Name == "Chrome" || st.Name == "Edge" {
			if st.Primary != "en-US" {
				t.Fatalf("after patch %s primary = %q", st.Name, st.Primary)
			}
		}
	}

	restartedRestore, err := restoreBrowsersLanguage(backups, nil)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(restartedRestore, ",") != "Chrome" {
		t.Fatalf("restartedRestore=%v", restartedRestore)
	}

	bProf, _ := os.ReadFile(cProf)
	if !strings.Contains(string(bProf), `"accept_languages":"zh-CN,zh,en"`) {
		t.Fatalf("Chrome Profile 1 not restored: %s", string(bProf))
	}
	bDef, _ := os.ReadFile(cDef)
	if strings.Contains(string(bDef), `"intl"`) {
		t.Fatalf("Chrome Default intl not cleaned: %s", string(bDef))
	}
	bEdge, _ := os.ReadFile(eDef)
	if strings.Contains(string(bEdge), "accept_languages") || !strings.Contains(string(bEdge), `"selected_languages":"zh-CN,en"`) {
		t.Fatalf("Edge Default not restored: %s", string(bEdge))
	}
	if strings.Join(events, ",") != "stop:Chrome,start:Chrome,stop:Chrome,start:Chrome" {
		t.Fatalf("events=%v", events)
	}
}
