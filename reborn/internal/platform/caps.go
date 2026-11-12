// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).

package platform

import (
	"errors"
	"sync"
	"time"

	"github.com/AndroidWrt/core/reborn/internal/config"
	"github.com/AndroidWrt/core/reborn/internal/netutil"
	"github.com/AndroidWrt/core/reborn/internal/sys"
)

// Capabilities: what this device can do right now. The panel never hides a feature it does not support;
// it greys the control out and shows the reason (an error code the frontend translates), as with root-only pages.

type Cap struct {
	OK     bool   `json:"ok"`
	Reason string `json:"reason,omitempty"`
}

var capsCache struct {
	sync.Mutex
	at   time.Time
	caps map[string]Cap
}

var (
	// SMSOffByBuild is wired by internal/cellular to report whether this ROM build disables SMS.
	SMSOffByBuild = func() bool { return false }
	// EthPortCap is wired by internal/network to report built-in Ethernet port switch capability.
	EthPortCap = func() Cap { return Cap{Reason: "not_supported"} }
)

func CapIf(ok bool, reason string) Cap {
	if ok {
		return Cap{OK: true}
	}
	return Cap{Reason: reason}
}

func CapErr(err error) Cap {
	if err == nil {
		return Cap{OK: true}
	}
	var ce *sys.CodedErr
	if errors.As(err, &ce) {
		return Cap{Reason: ce.Code}
	}
	return Cap{Reason: "not_supported"}
}

func ComputeCaps() map[string]Cap {
	root := sys.EuidRoot()
	rootCap := CapIf(root, "root_required")
	agent := Current.Agent()
	hotspot := rootCap
	if root && !agent.Helper {
		hotspot = Cap{Reason: "agent_missing"}
	}
	liteUpdate := rootCap
	switch {
	case !root:
	case !agent.Installed:
		liteUpdate = Cap{Reason: "agent_missing"}
	case config.Get().LiteSource() == "":
		liteUpdate = Cap{Reason: "update_source_missing"}
	}
	_, batErr := Current.Battery()
	_, cellErr := Current.Cellular()
	_, ctOK := netutil.ReadConntrack()
	// SIMs, APNs and data plans: rebornd as root, the Lite helper for the framework APIs, and a modem
	cellManage := CapErr(cellErr)
	switch {
	case !root:
		cellManage = rootCap
	case !agent.Helper:
		cellManage = Cap{Reason: "agent_missing"}
	}
	// SMS: the installed app's receivers do the Android side, so the helper alone (share/lite.apk) is not enough
	smsCap := CapErr(cellErr)
	switch {
	case !root:
		smsCap = rootCap
	case !agent.Installed:
		smsCap = Cap{Reason: "agent_missing"}
	case smsCap.OK && SMSOffByBuild():
		smsCap = Cap{Reason: "sms_off_by_build"}
	}
	ethPortCap := rootCap
	if root {
		ethPortCap = EthPortCap()
	}
	return map[string]Cap{
		"root":           rootCap,
		"firewall":       rootCap,
		"portForward":    rootCap,
		"upnp":           rootCap,
		"typec":          rootCap,
		"ethPort":        ethPortCap,
		"reboot":         rootCap,
		"dmesg":          rootCap,
		"processKill":    rootCap,
		"hotspotSet":     hotspot,
		"bootAgent":      CapIf(agent.Installed, "agent_missing"),
		"liteUpdate":     liteUpdate,
		"battery":        CapErr(batErr),
		"cellular":       CapErr(cellErr),
		"cellularManage": cellManage,
		"sms":            smsCap,
		"conntrack":      CapIf(ctOK, "no_conntrack"),
		"ping":           CapIf(sys.Exists("/system/bin/ping"), "tool_missing"),
		"ping6":          CapIf(sys.Exists("/system/bin/ping6"), "tool_missing"),
		"traceroute":     CapIf(TracerouteBin() != "", "tool_missing"),
	}
}

// GetCaps is cached for 15 s: probing runs pm / dumpsys, and the panel polls status every few seconds
func GetCaps() map[string]Cap {
	capsCache.Lock()
	defer capsCache.Unlock()
	if capsCache.caps == nil || time.Since(capsCache.at) > 15*time.Second {
		capsCache.caps, capsCache.at = ComputeCaps(), time.Now()
	}
	return capsCache.caps
}

func InvalidateCaps() {
	capsCache.Lock()
	capsCache.at = time.Time{}
	capsCache.caps = nil
	capsCache.Unlock()
}

// TracerouteBin returns the traceroute available on this device (toybox ships one on most builds)
func TracerouteBin() string {
	for _, p := range []string{"/system/bin/traceroute", "/system/xbin/traceroute"} {
		if sys.Exists(p) {
			return p
		}
	}
	return ""
}
