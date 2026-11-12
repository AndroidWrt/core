// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).

package server

import (
	"net/http"
	"time"

	"github.com/AndroidWrt/core/reborn/internal/cellular"
	"github.com/AndroidWrt/core/reborn/internal/config"
	"github.com/AndroidWrt/core/reborn/internal/firewall"
	"github.com/AndroidWrt/core/reborn/internal/httpx"
	"github.com/AndroidWrt/core/reborn/internal/netutil"
	"github.com/AndroidWrt/core/reborn/internal/platform"
	"github.com/AndroidWrt/core/reborn/internal/proxy"
	"github.com/AndroidWrt/core/reborn/internal/sys"
)

type ProcStatus struct {
	Running bool   `json:"running"`
	PID     int    `json:"pid"`
	Uptime  int64  `json:"uptime"` // seconds
	Version string `json:"version"`
	LastErr string `json:"lastErr"`
}

type CoreVers struct {
	Xray     string `json:"xray"`
	Smartdns string `json:"smartdns"`
	Geo      string `json:"geo"`
}

type Status struct {
	Enabled      bool                   `json:"enabled"`
	Root         bool                   `json:"root"`      // whether rebornd runs as root
	Intercept    proxy.InterceptInfo    `json:"intercept"` // how traffic gets into xray
	Caps         map[string]platform.Cap `json:"caps"`     // what this device supports; the panel greys out the rest
	Xray         ProcStatus             `json:"xray"`
	Smartdns     ProcStatus             `json:"smartdns"`
	APIface      string                 `json:"apIface"`
	APAddr       string                 `json:"apAddr"`
	UplinkIface  string                 `json:"uplinkIface"`
	UplinkAddr   string                 `json:"uplinkAddr"`
	ActiveNode   string                 `json:"activeNode"`
	RulesApplied bool                   `json:"rulesApplied"`
	Clients      []netutil.Client       `json:"clients"`
	Ver          CoreVers               `json:"coreVers"`
	SMSUnread    int                    `json:"smsUnread"` // the badge on Network → SMS Messages
}

func procStatus(running bool, pid int, started time.Time, lastErr string) ProcStatus {
	s := ProcStatus{LastErr: lastErr}
	if running {
		s.Running = true
		s.PID = pid
		s.Uptime = int64(time.Since(started).Seconds())
	}
	return s
}

func GetStatus() Status {
	c := config.Get()
	s := Status{Enabled: c.Enabled}
	s.Root = sys.IsRoot()
	s.Intercept = proxy.InterceptStatus(c)
	s.Caps = platform.GetCaps()
	if s.Caps["sms"].OK {
		s.SMSUnread = cellular.Unread()
	}

	snap := proxy.Snapshot()
	s.Xray = procStatus(snap.XrayRunning, snap.XrayPID, snap.XrayStarted, snap.XrayLastErr)
	s.Smartdns = procStatus(snap.SmartdnsRunning, snap.SmartdnsPID, snap.SmartdnsStarted, snap.SmartdnsLastErr)
	ap := netutil.DetectAPInterface(c.APInterface)
	s.APIface = ap
	s.APAddr = netutil.IfaceAddr(ap)
	s.UplinkIface, s.UplinkAddr = netutil.DetectUplink()
	s.RulesApplied = firewall.RulesPresent()
	s.Clients = netutil.APClients(ap)

	if n := proxy.ActiveNode(c); n != nil {
		s.ActiveNode = n.Name
	}
	s.Ver = CoreVers{
		Xray:     netutil.BinVersion(proxy.XrayBin(), "version"),
		Smartdns: netutil.BinVersion(proxy.SmartdnsBin(), "-v"),
	}
	return s
}

func HStatus(w http.ResponseWriter, r *http.Request) {
	httpx.OK(w, GetStatus())
}
