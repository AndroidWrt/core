// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).

package platform

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"
)

func TestDiagCommand(t *testing.T) {
	bin, args, ok := diagCommand("ping", "openwrt.org")
	if !ok || bin != "/system/bin/ping" || args[len(args)-1] != "openwrt.org" {
		t.Errorf("ping: %s %v %v", bin, args, ok)
	}
	if _, args, ok := diagCommand("ping6", "2001:db8::1"); !ok || args[len(args)-1] != "2001:db8::1" {
		t.Errorf("ping6 literal: %v %v", args, ok)
	}
	// A host can never become an option or carry a second argument
	for _, h := range []string{"-c 99999 openwrt.org", "-fopenwrt.org", "a;reboot", "a b", "$(id)", "", "a..b", strings.Repeat("a", 300)} {
		if _, _, ok := diagCommand("ping", h); ok {
			t.Errorf("accepted host %q", h)
		}
	}
	if _, _, ok := diagCommand("sh", "openwrt.org"); ok {
		t.Error("accepted an unknown tool")
	}
}

func TestNslookupLocal(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	// Nothing answers on this port: the failure is reported in the output, not as a crash
	out := nslookup(ctx, "example.invalid", "127.0.0.1:9")
	if !strings.Contains(out, "Server:\t\t127.0.0.1:9") || !strings.Contains(out, "can't find example.invalid") {
		t.Errorf("output %q", out)
	}
}

func TestParseProcStat(t *testing.T) {
	comm, state, ppid, ticks, rss, ok := ParseProcStat("1234 (my (odd) prog) S 1 1234 1234 0 -1 4194560 100 0 0 0 250 50 0 0 20 0 1 0 12345 1000000 321 18446744073709551615")
	if !ok || comm != "my (odd) prog" || state != "S" || ppid != 1 || ticks != 300 || rss != 321 {
		t.Errorf("parsed %q %q %d %d %d %v", comm, state, ppid, ticks, rss, ok)
	}
	if _, _, _, _, _, ok := ParseProcStat("garbage"); ok {
		t.Error("garbage parsed")
	}
	if cpuTotal("cpu  10 20 30 40 0 0 0 0 0 0\ncpu0 1 2 3 4\n") != 100 {
		t.Error("cpu total")
	}
	for uid, want := range map[int]string{0: "root", 2000: "shell", 10123: "u0_a123", 1010123: "u10_a123", 4321: "4321"} {
		if got := androidUser(uid); got != want {
			t.Errorf("uid %d = %s, want %s", uid, got, want)
		}
	}
}

func TestListProcsSelf(t *testing.T) {
	if _, err := os.Stat("/proc"); err != nil {
		t.Skip("needs /proc")
	}
	ps := ListProcs()
	ps = ListProcs() // the second call has a previous sample, so CPU shares are computed
	found := false
	for _, p := range ps {
		if p.PID > 0 && p.CPU < 0 {
			t.Errorf("negative cpu %+v", p)
		}
		if strings.Contains(p.Command, ".test") {
			found = true
		}
	}
	if !found {
		t.Error("the test process itself is missing from the list")
	}
}
