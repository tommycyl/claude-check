package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestSelectReleaseAsset(t *testing.T) {
	assets := []releaseAsset{
		{Name: "claude-check-macos-universal.dmg", Size: 1000, BrowserDownloadURL: "https://github.com/tommycyl/claude-check/releases/download/v1.3.0/claude-check-macos-universal.dmg"},
		{Name: "claude-check-windows-amd64.exe", Size: 2000, BrowserDownloadURL: "https://github.com/tommycyl/claude-check/releases/download/v1.3.0/claude-check-windows-amd64.exe"},
		{Name: "other-tool.exe", Size: 500, BrowserDownloadURL: "https://github.com/tommycyl/claude-check/releases/download/v1.3.0/other-tool.exe"},
	}

	winAsset, ok := selectReleaseAsset("windows", "amd64", assets)
	if !ok || winAsset.Name != "claude-check-windows-amd64.exe" {
		t.Fatalf("windows amd64 asset = %+v ok=%v", winAsset, ok)
	}

	macAsset, ok := selectReleaseAsset("darwin", "arm64", assets)
	if !ok || macAsset.Name != "claude-check-macos-universal.dmg" {
		t.Fatalf("darwin arm64 asset = %+v ok=%v", macAsset, ok)
	}

	if _, ok := selectReleaseAsset("linux", "amd64", assets); ok {
		t.Fatalf("expected no match for linux")
	}
}

func TestIsTrustedUpdateURL(t *testing.T) {
	cases := []struct {
		raw  string
		want bool
	}{
		{"https://github.com/tommycyl/claude-check/releases/download/v1.3.0/app.exe", true},
		{"https://objects.githubusercontent.com/github-production-release-asset/123/app.exe", true},
		{"https://release-assets.githubusercontent.com/app.dmg", true},
		{"http://github.com/tommycyl/claude-check/releases/download/v1.3.0/app.exe", false},
		{"https://evil.example.com/app.exe", false},
		{"https://github.com.evil.com/app.exe", false},
		{"", false},
	}
	for _, tc := range cases {
		if got := isTrustedUpdateURL(tc.raw); got != tc.want {
			t.Errorf("isTrustedUpdateURL(%q) = %v, want %v", tc.raw, got, tc.want)
		}
	}
}

func TestFindMacAppBundle(t *testing.T) {
	cases := []struct {
		exe, want string
	}{
		{"/Applications/claude-check.app/Contents/MacOS/claude-check", "/Applications/claude-check.app"},
		{"/Users/demo/Downloads/claude-check.app/Contents/MacOS/claude-check", "/Users/demo/Downloads/claude-check.app"},
		{"/usr/local/bin/claude-check", ""},
		{`C:\Users\demo\claude-check.exe`, ""},
	}
	for _, tc := range cases {
		if got := findMacAppBundle(tc.exe); got != tc.want {
			t.Errorf("findMacAppBundle(%q) = %q, want %q", tc.exe, got, tc.want)
		}
	}
}

func TestSwapExecutableFileAndCleanup(t *testing.T) {
	dir := t.TempDir()
	exePath := filepath.Join(dir, "claude-check.exe")
	newPath := filepath.Join(dir, "claude-check.exe.new")

	if err := os.WriteFile(exePath, []byte("old-binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(newPath, []byte("new-binary"), 0o755); err != nil {
		t.Fatal(err)
	}

	oldPath, err := swapExecutableFile(exePath, newPath)
	if err != nil {
		t.Fatalf("swapExecutableFile failed: %v", err)
	}
	got, _ := os.ReadFile(exePath)
	if string(got) != "new-binary" {
		t.Fatalf("exe content = %q, want new-binary", string(got))
	}
	oldGot, _ := os.ReadFile(oldPath)
	if string(oldGot) != "old-binary" {
		t.Fatalf("old content = %q, want old-binary", string(oldGot))
	}

	cleanupOldExecutable(exePath)
	if _, err := os.Stat(oldPath); !os.IsNotExist(err) {
		t.Fatalf("expected .old to be cleaned up, stat err = %v", err)
	}

	// Missing newPath should roll back exePath intact
	if _, err := swapExecutableFile(exePath, filepath.Join(dir, "missing.new")); err == nil {
		t.Fatalf("expected error for missing new file")
	}
	afterRollback, _ := os.ReadFile(exePath)
	if string(afterRollback) != "new-binary" {
		t.Fatalf("rollback failed: got %q", string(afterRollback))
	}
}

func TestDownloadToFileAndVerifyPE(t *testing.T) {
	origTrust := isTrustedUpdateURLFn
	origMin := minUpdateBinaryBytes
	defer func() {
		isTrustedUpdateURLFn = origTrust
		minUpdateBinaryBytes = origMin
	}()
	isTrustedUpdateURLFn = func(_ string) bool { return true }
	minUpdateBinaryBytes = 4

	payload := append([]byte("MZ"), make([]byte, 1024)...)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(payload)
	}))
	defer srv.Close()

	dst := filepath.Join(t.TempDir(), "app.exe.new")
	var progressCalls int
	var lastDL int64
	n, err := downloadToFile(context.Background(), srv.Client(), srv.URL, dst, 0, func(dl, _ int64) {
		progressCalls++
		lastDL = dl
	})
	if err != nil {
		t.Fatalf("downloadToFile failed: %v", err)
	}
	if n != int64(len(payload)) || lastDL != n || progressCalls == 0 {
		t.Fatalf("unexpected download metrics: n=%d lastDL=%d calls=%d", n, lastDL, progressCalls)
	}
	if err := verifyPEBinary(dst); err != nil {
		t.Fatalf("verifyPEBinary failed on valid MZ: %v", err)
	}

	badPath := filepath.Join(t.TempDir(), "bad.exe")
	_ = os.WriteFile(badPath, []byte("<html>not exe</html>"), 0o644)
	if err := verifyPEBinary(badPath); err == nil || !strings.Contains(err.Error(), "可执行程序") {
		t.Fatalf("expected invalid PE error, got %v", err)
	}
}

func TestExtractTagFromReleaseURL(t *testing.T) {
	cases := []struct {
		raw, want string
	}{
		{"https://github.com/tommycyl/claude-check/releases/tag/v1.2.0", "v1.2.0"},
		{"/tommycyl/claude-check/releases/tag/v1.3.0-beta.1?foo=bar", "v1.3.0-beta.1"},
		{"https://github.com/tommycyl/claude-check/releases/latest", ""},
		{"", ""},
	}
	for _, tc := range cases {
		if got := extractTagFromReleaseURL(tc.raw); got != tc.want {
			t.Errorf("extractTagFromReleaseURL(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}
}

func TestExtractAssetFromExpandedHTML(t *testing.T) {
	html := `<ul>
		<li><a href="/tommycyl/claude-check/releases/download/v1.3.0/claude-check-macos-universal.dmg">mac</a></li>
		<li><a href="/tommycyl/claude-check/releases/download/v1.3.0/claude-check-windows-amd64.exe">win</a></li>
	</ul>`
	win, ok := extractAssetFromExpandedHTML(html, "https://github.com/tommycyl/claude-check/releases", "windows", "amd64")
	if !ok || win.Name != "claude-check-windows-amd64.exe" || !strings.HasPrefix(win.BrowserDownloadURL, "https://github.com/") {
		t.Fatalf("win asset = %+v ok=%v", win, ok)
	}
	mac, ok := extractAssetFromExpandedHTML(html, "https://github.com/tommycyl/claude-check/releases", "darwin", "arm64")
	if !ok || mac.Name != "claude-check-macos-universal.dmg" {
		t.Fatalf("mac asset = %+v ok=%v", mac, ok)
	}
}

func TestCheckForUpdateFallbackOnAPI403(t *testing.T) {
	origLatest := githubLatestWebURL
	origAPI := githubReleaseAPIBase
	origWeb := githubReleaseWebBase
	origTrust := isTrustedUpdateURLFn
	origClient := newUpdateHTTPClientFn
	defer func() {
		githubLatestWebURL = origLatest
		githubReleaseAPIBase = origAPI
		githubReleaseWebBase = origWeb
		isTrustedUpdateURLFn = origTrust
		newUpdateHTTPClientFn = origClient
	}()
	isTrustedUpdateURLFn = func(_ string) bool { return true }

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/releases/latest":
			http.Redirect(w, r, "/tommycyl/claude-check/releases/tag/v9.9.9", http.StatusFound)
		case strings.HasPrefix(r.URL.Path, "/api/tags/"):
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"message":"API rate limit exceeded"}`))
		case r.URL.Path == "/releases/expanded_assets/v9.9.9":
			_, _ = w.Write([]byte(`<a href="/releases/download/v9.9.9/claude-check-windows-amd64.exe">exe</a>
			<a href="/releases/download/v9.9.9/claude-check-macos-universal.dmg">dmg</a>`))
		case strings.HasPrefix(r.URL.Path, "/releases/download/v9.9.9/") && r.Method == http.MethodHead:
			w.Header().Set("Content-Length", "12345678")
			w.WriteHeader(http.StatusOK)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	newUpdateHTTPClientFn = func(_ string) *http.Client { return srv.Client() }

	githubLatestWebURL = srv.URL + "/releases/latest"
	githubReleaseAPIBase = srv.URL + "/api/tags/"
	githubReleaseWebBase = srv.URL + "/releases"

	info := checkForUpdate("")
	if info.Error != "" {
		t.Fatalf("expected no error when API 403 falls back to web, got %q", info.Error)
	}
	if !info.HasUpdate || info.LatestVersion != "9.9.9" {
		t.Fatalf("unexpected version info: %+v", info)
	}
	if !info.CanSelfUpdate || info.AssetSize != 12345678 {
		t.Fatalf("expected CanSelfUpdate=true and AssetSize=12345678 on %s/%s, got %+v", runtime.GOOS, runtime.GOARCH, info)
	}
}
