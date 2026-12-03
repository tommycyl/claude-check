//go:build windows

package main

import (
	"context"
	"errors"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/Microsoft/go-winio"
	"golang.org/x/sys/windows"
)

func listMihomoPipes() []string {
	pattern, err := windows.UTF16PtrFromString(`\\.\pipe\*`)
	if err != nil {
		return nil
	}
	var data windows.Win32finddata
	handle, err := windows.FindFirstFile(pattern, &data)
	if err != nil {
		return nil
	}
	defer windows.FindClose(handle)

	var prod, other []string
	for {
		name := windows.UTF16ToString(data.FileName[:])
		low := strings.ToLower(name)
		if strings.Contains(low, "verge-mihomo") {
			full := `\\.\pipe\` + name
			if strings.Contains(low, "production") {
				prod = append(prod, full)
			} else {
				other = append(other, full)
			}
		}
		if err := windows.FindNextFile(handle, &data); err != nil {
			break
		}
	}
	return append(prod, other...)
}

func dialMihomoController(pipeHint, _, tcpAddr string) (*http.Client, string, string, error) {
	seen := map[string]bool{}
	var candidates []string
	add := func(p string) {
		p = strings.TrimSpace(p)
		if p != "" && !seen[p] {
			seen[p] = true
			candidates = append(candidates, p)
		}
	}
	for _, p := range listMihomoPipes() {
		add(p)
	}
	add(pipeHint)

	timeout := time.Second
	for _, pipePath := range candidates {
		conn, err := winio.DialPipe(pipePath, &timeout)
		if err != nil {
			continue
		}
		_ = conn.Close()
		p := pipePath
		tr := &http.Transport{
			DisableKeepAlives: true,
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				return winio.DialPipeContext(ctx, p)
			},
		}
		return &http.Client{Transport: tr, Timeout: 5 * time.Second}, "http://localhost", p, nil
	}

	if tcpAddr = strings.TrimSpace(tcpAddr); tcpAddr != "" {
		return &http.Client{Timeout: 5 * time.Second}, "http://" + tcpAddr, "", nil
	}
	return nil, "", "", errors.New("未检测到运行中的 Mihomo 内核控制器")
}
