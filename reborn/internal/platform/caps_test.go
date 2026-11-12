// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).

package platform

import (
	"testing"

	"github.com/AndroidWrt/core/reborn/internal/config"
	"github.com/AndroidWrt/core/reborn/internal/sys"
)

type fakePlat struct {
	AndroidRoot
	agent AgentStatus
}

func (f *fakePlat) Agent() AgentStatus { return f.agent }

// Every state the Software page greys the Lite update out in, each produced for real
func TestLiteUpdateCap(t *testing.T) {
	oldPlat, oldRoot, oldCfg := Current, sys.EuidRoot, config.Get()
	t.Cleanup(func() {
		Current, sys.EuidRoot = oldPlat, oldRoot
		config.Set(oldCfg)
	})
	f := &fakePlat{AndroidRoot: AndroidRoot{Sys: t.TempDir()}}
	Current = f
	for _, c := range []struct {
		name   string
		root   bool
		agent  AgentStatus
		source string
		want   Cap
	}{
		{"no root", false, AgentStatus{Installed: true}, "https://dl.example.com/lite.json", Cap{Reason: "root_required"}},
		{"app missing", true, AgentStatus{}, "https://dl.example.com/lite.json", Cap{Reason: "agent_missing"}},
		{"no source", true, AgentStatus{Installed: true}, "", Cap{Reason: "update_source_missing"}},
		{"ready", true, AgentStatus{Installed: true}, "https://dl.example.com/lite.json", Cap{OK: true}},
	} {
		sys.EuidRoot = func() bool { return c.root }
		f.agent = c.agent
		config.Set(&config.Config{LiteUpdate: config.LiteUpdateConfig{Source: c.source}})
		if got := ComputeCaps()["liteUpdate"]; got != c.want {
			t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
		}
	}
}
