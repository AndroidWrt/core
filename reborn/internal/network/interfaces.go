// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).

package network

import (
	"net/http"
	"strings"

	"github.com/AndroidWrt/core/reborn/internal/httpx"
	"github.com/AndroidWrt/core/reborn/internal/netutil"
	"github.com/AndroidWrt/core/reborn/internal/sys"
)

// HotspotStatus summarizes the device's Wi-Fi access point state.
func HotspotStatus() netutil.HotspotInfo {
	ap := netutil.DetectAPInterface("auto")
	hi := netutil.HotspotInfo{Iface: ap, Addr: netutil.IfaceAddr(ap)}
	hi.Active = hi.Addr != ""
	dump := sys.Sh("dumpsys wifi 2>/dev/null | grep -iE 'SoftAp|ApConfiguration|mSSID' | head -20")
	for _, line := range strings.Split(dump, "\n") {
		if strings.Contains(strings.ToLower(line), "ssid") && hi.SSID == "" {
			if idx := strings.Index(line, "="); idx >= 0 {
				hi.SSID = strings.TrimSpace(strings.Trim(line[idx+1:], " \"',"))
			}
		}
	}
	hi.Clients = len(netutil.APClients(ap))
	return hi
}

func HInterfaces(w http.ResponseWriter, r *http.Request) {
	httpx.OK(w, netutil.CollectInterfaces())
}

func HRoutes(w http.ResponseWriter, r *http.Request) {
	httpx.OK(w, netutil.RouteInfo{
		V4:     netutil.ParseRoutes(sys.Sh("ip -4 route show table all")),
		V6:     netutil.ParseRoutes(sys.Sh("ip -6 route show table all")),
		Rules4: netutil.ParseRules(sys.Sh("ip -4 rule show")),
		Rules6: netutil.ParseRules(sys.Sh("ip -6 rule show")),
	})
}

func HHotspot(w http.ResponseWriter, r *http.Request) {
	httpx.OK(w, HotspotStatus())
}
