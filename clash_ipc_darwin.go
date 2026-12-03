//go:build darwin

package main

import (
	"context"
	"errors"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"time"
)

func dialMihomoController(_, unixHint, tcpAddr string) (*http.Client, string, string, error) {
	seen := map[string]bool{}
	var candidates []string
	add := func(s string) {
		s = strings.TrimSpace(s)
		if s != "" && !seen[s] {
			seen[s] = true
			candidates = append(candidates, s)
		}
	}
	add(unixHint)
	if matches, err := filepath.Glob("/tmp/verge/verge-mihomo*.sock"); err == nil {
		for _, m := range matches {
			add(m)
		}
	}
	add("/tmp/verge-mihomo.sock")

	for _, sockPath := range candidates {
		conn, err := net.DialTimeout("unix", sockPath, time.Second)
		if err != nil {
			continue
		}
		_ = conn.Close()
		s := sockPath
		tr := &http.Transport{
			DisableKeepAlives: true,
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				var d net.Dialer
				return d.DialContext(ctx, "unix", s)
			},
		}
		return &http.Client{Transport: tr, Timeout: 5 * time.Second}, "http://localhost", s, nil
	}

	if tcpAddr = strings.TrimSpace(tcpAddr); tcpAddr != "" {
		return &http.Client{Timeout: 5 * time.Second}, "http://" + tcpAddr, "", nil
	}
	return nil, "", "", errors.New("未检测到运行中的 Mihomo 内核控制器")
}
