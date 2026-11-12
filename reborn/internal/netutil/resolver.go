// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).

package netutil

import (
	"context"
	"net"
	"runtime"
	"strings"
	"time"

	"github.com/AndroidWrt/core/reborn/internal/config"
	"github.com/AndroidWrt/core/reborn/internal/sys"
)

// Name resolution for rebornd's own connections (DDNS, direct downloads, TCPing by host name).
// Built with CGO_ENABLED=0, Go uses its own resolver; Android has no /etc/resolv.conf, so that resolver asks
// 127.0.0.1:53, where nothing listens (Go's net/conf.go prefers cgo on Android for exactly this reason).
// On Android the default resolver is therefore pointed at real servers: the local SmartDNS when it runs,
// otherwise the plain-address upstreams of the DNS settings.

// SmartdnsRunning is wired by internal/proxy to report whether local SmartDNS is up.
var SmartdnsRunning = func() bool { return false }

// ResolverServers lists the servers to try, best first
func ResolverServers(c *config.Config, smartdnsUp bool) []string {
	var out []string
	if smartdnsUp {
		out = append(out, net.JoinHostPort("127.0.0.1", sys.Itoa(c.DNS.ListenPort)))
	}
	for _, list := range [][]string{c.DNS.ChinaUpstreams, c.DNS.OverseaUpstreams} {
		for _, u := range list {
			u = strings.TrimSpace(u)
			if ip := net.ParseIP(u); ip != nil {
				out = append(out, net.JoinHostPort(u, "53"))
			} else if h, p, err := net.SplitHostPort(u); err == nil && net.ParseIP(h) != nil && p != "" {
				out = append(out, u)
			}
			// DoH / DoT / host-name upstreams are skipped: resolving them would need a resolver
		}
	}
	return append(out, "1.1.1.1:53", "8.8.8.8:53")
}

func InstallResolver() {
	if runtime.GOOS != "android" {
		return // the system resolver works here
	}
	d := net.Dialer{Timeout: 3 * time.Second}
	net.DefaultResolver = &net.Resolver{
		PreferGo: true,
		Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
			var last error
			for _, srv := range ResolverServers(config.Get(), SmartdnsRunning()) {
				conn, err := d.DialContext(ctx, network, srv)
				if err == nil {
					return conn, nil
				}
				last = err
			}
			return nil, last
		},
	}
}
