// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).

package proxy

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/AndroidWrt/core/reborn/internal/sys"
)

func TestGeoCodes(t *testing.T) {
	dir, _ := filepath.Abs("../../../cores/xray")
	if _, err := os.Stat(filepath.Join(dir, "geosite.dat")); err != nil {
		t.Skip("cores/xray/geosite.dat not present")
	}
	old := sys.ShareDir
	sys.ShareDir = dir
	defer func() { sys.ShareDir = old }()

	site := GeoCodes("geosite.dat")
	ip := GeoCodes("geoip.dat")
	t.Logf("geosite codes: %d, geoip codes: %d, geosite has GFW: %v", len(site), len(ip), site["GFW"])
	for _, c := range []string{"CN", "GOOGLE", "CATEGORY-ADS-ALL"} {
		if !site[c] {
			t.Errorf("geosite should contain %s", c)
		}
	}
	for _, c := range []string{"CN", "PRIVATE"} {
		if !ip[c] {
			t.Errorf("geoip should contain %s", c)
		}
	}
	cases := map[string]bool{
		"geosite:cn": true, "geosite:google@cn": true, "geoip:!cn": true, "geoip:private": true,
		"geosite:no-such-code-xyz": false, "geoip:zz-none": false, "domain:example.com": true, "1.1.1.0/24": true,
	}
	for v, want := range cases {
		if got := GeoAvailable(v); got != want {
			t.Errorf("GeoAvailable(%q) = %v, want %v", v, got, want)
		}
	}
}

func TestIPsDropsMappedV4(t *testing.T) {
	got := ips([]string{"::ffff:0:0/96", "fc00::/7", "10.0.0.0/8", "geoip:cn", "::ffff:1.2.3.4"})
	want := []string{"fc00::/7", "10.0.0.0/8", "geoip:cn"}
	if len(got) != len(want) {
		t.Fatalf("ips() = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("ips() = %v, want %v", got, want)
		}
	}
}
