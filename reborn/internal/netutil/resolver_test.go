// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).

package netutil

import (
	"testing"

	"github.com/AndroidWrt/core/reborn/internal/config"
)

func TestResolverServers(t *testing.T) {
	c := config.DefaultConfig()
	c.DNS.ChinaUpstreams = []string{"223.5.5.5", "tls://dot.pub", "119.29.29.29:5353"}
	c.DNS.OverseaUpstreams = []string{"https://1.1.1.1/dns-query", "8.8.4.4"}
	got := ResolverServers(c, true)
	want := []string{"127.0.0.1:5335", "223.5.5.5:53", "119.29.29.29:5353", "8.8.4.4:53", "1.1.1.1:53", "8.8.8.8:53"}
	if len(got) != len(want) {
		t.Fatalf("servers %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("servers %v, want %v", got, want)
		}
	}
	// SmartDNS down: straight to the plain upstreams
	if got := ResolverServers(c, false); got[0] != "223.5.5.5:53" {
		t.Errorf("without smartdns: %v", got)
	}
}
