//go:build darwin

package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func cleanupOldUpdate() {}

func isDirWritable(dir string) bool {
	f, err := os.CreateTemp(dir, ".claude-check-perm-*")
	if err != nil {
		return false
	}
	name := f.Name()
	_ = f.Close()
	_ = os.Remove(name)
	return true
}

func findAppInDir(dir string) string {
	preferred := filepath.Join(dir, "claude-check.app")
	if fileExists(filepath.Join(preferred, "Contents", "MacOS", "claude-check")) {
		return preferred
	}
	matches, _ := filepath.Glob(filepath.Join(dir, "*.app"))
	for _, m := range matches {
		if info, err := os.Stat(filepath.Join(m, "Contents", "MacOS")); err == nil && info.IsDir() {
			return m
		}
	}
	return ""
}

func performSelfUpdate(ctx context.Context, client *http.Client, info UpdateInfo, emit func(UpdateProgress)) error {
	exePath, err := os.Executable()
	if err != nil {
		return fmt.Errorf("获取程序路径失败: %w", err)
	}
	if resolved, err := filepath.EvalSymlinks(exePath); err == nil {
		exePath = resolved
	}
	appBundle := findMacAppBundle(exePath)
	if appBundle == "" {
		return errors.New("仅支持在 .app 应用内自动更新，请前往发布页手动下载")
	}

	tmpFile, err := os.CreateTemp("", "claude-check-update-*.dmg")
	if err != nil {
		return fmt.Errorf("创建临时文件失败: %w", err)
	}
	dmgPath := tmpFile.Name()
	_ = tmpFile.Close()
	defer os.Remove(dmgPath)

	emit(UpdateProgress{
		Stage:   "downloading",
		Percent: 0,
		Total:   info.AssetSize,
		Message: "正在连接下载服务器…",
	})

	_, err = downloadToFile(ctx, client, info.AssetURL, dmgPath, info.AssetSize, func(downloaded, total int64) {
		pct := 0
		if total > 0 {
			pct = int(downloaded * 100 / total)
			if pct > 100 {
				pct = 100
			}
		}
		emit(UpdateProgress{
			Stage:      "downloading",
			Percent:    pct,
			Downloaded: downloaded,
			Total:      total,
			Message:    "正在下载更新镜像…",
		})
	})
	if err != nil {
		return err
	}

	emit(UpdateProgress{
		Stage:   "installing",
		Percent: 100,
		Message: "正在挂载镜像并替换应用…",
	})

	mountDir, err := os.MkdirTemp("", "claude-check-dmg-*")
	if err != nil {
		return fmt.Errorf("创建挂载目录失败: %w", err)
	}
	defer os.RemoveAll(mountDir)

	if out, err := runCmd("hdiutil", "attach", "-nobrowse", "-readonly", "-mountpoint", mountDir, dmgPath); err != nil {
		return fmt.Errorf("挂载镜像失败: %s (%v)", strings.TrimSpace(out), err)
	}
	defer func() {
		_, _ = runCmd("hdiutil", "detach", mountDir, "-force")
	}()

	srcApp := findAppInDir(mountDir)
	if srcApp == "" {
		return errors.New("更新镜像中未找到应用程序")
	}

	parent := filepath.Dir(appBundle)
	stageApp := filepath.Join(parent, ".claude-check-update.app")
	oldApp := filepath.Join(parent, ".claude-check-old.app")

	script := fmt.Sprintf(`set -e
rm -rf %s %s
ditto %s %s
mv %s %s
if mv %s %s; then
  rm -rf %s
else
  mv %s %s
  exit 1
fi
xattr -dr com.apple.quarantine %s 2>/dev/null || true`,
		shQuote(stageApp), shQuote(oldApp),
		shQuote(srcApp), shQuote(stageApp),
		shQuote(appBundle), shQuote(oldApp),
		shQuote(stageApp), shQuote(appBundle),
		shQuote(oldApp),
		shQuote(oldApp), shQuote(appBundle),
		shQuote(appBundle),
	)

	if isDirWritable(parent) {
		_, err = runCmd("sh", "-c", script)
	} else {
		_, err = runAdminShell(script)
	}
	if err != nil {
		return fmt.Errorf("安装更新失败: %w", err)
	}

	emit(UpdateProgress{
		Stage:   "restarting",
		Percent: 100,
		Message: "更新完成，正在重启…",
	})

	cmd := exec.Command("sh", "-c", `sleep 0.7; open -n "$1"`, "_", appBundle)
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("启动新版本失败，请手动打开应用: %w", err)
	}
	return nil
}
