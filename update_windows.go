//go:build windows

package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
)

func cleanupOldUpdate() {
	exe, err := os.Executable()
	if err != nil {
		return
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	cleanupOldExecutable(exe)
}

func performSelfUpdate(ctx context.Context, client *http.Client, info UpdateInfo, emit func(UpdateProgress)) error {
	exePath, err := os.Executable()
	if err != nil {
		return fmt.Errorf("获取程序路径失败: %w", err)
	}
	if resolved, err := filepath.EvalSymlinks(exePath); err == nil {
		exePath = resolved
	}

	newPath := exePath + ".new"
	// 先探测目录写权限，避免下载后才提示需要管理员权限
	probeFile, err := os.OpenFile(newPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		if os.IsPermission(err) && !isAdmin() {
			return errors.New(errNeedAdmin)
		}
		return fmt.Errorf("无法写入更新临时文件: %w", err)
	}
	_ = probeFile.Close()

	swapped := false
	defer func() {
		if !swapped {
			_ = os.Remove(newPath)
		}
	}()

	emit(UpdateProgress{
		Stage:   "downloading",
		Percent: 0,
		Total:   info.AssetSize,
		Message: "正在连接下载服务器…",
	})

	_, err = downloadToFile(ctx, client, info.AssetURL, newPath, info.AssetSize, func(downloaded, total int64) {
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
			Message:    "正在下载更新包…",
		})
	})
	if err != nil {
		return err
	}

	emit(UpdateProgress{
		Stage:   "installing",
		Percent: 100,
		Message: "正在校验并替换程序…",
	})

	if err := verifyPEBinary(newPath); err != nil {
		return err
	}
	if _, err := swapExecutableFile(exePath, newPath); err != nil {
		if os.IsPermission(err) && !isAdmin() {
			return errors.New(errNeedAdmin)
		}
		return fmt.Errorf("替换可执行文件失败: %w", err)
	}
	swapped = true

	emit(UpdateProgress{
		Stage:   "restarting",
		Percent: 100,
		Message: "更新完成，正在重启…",
	})

	cmd := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-WindowStyle", "Hidden", "-Command",
		"Start-Sleep -Milliseconds 700; Start-Process -FilePath "+psQuote(exePath))
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("启动新版本失败，请手动重新打开 %s: %w", exePath, err)
	}
	return nil
}
