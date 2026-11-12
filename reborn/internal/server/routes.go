// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).

package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/AndroidWrt/core/reborn/internal/cellular"
	"github.com/AndroidWrt/core/reborn/internal/config"
	"github.com/AndroidWrt/core/reborn/internal/firewall"
	"github.com/AndroidWrt/core/reborn/internal/httpx"
	"github.com/AndroidWrt/core/reborn/internal/network"
	"github.com/AndroidWrt/core/reborn/internal/ops"
	"github.com/AndroidWrt/core/reborn/internal/platform"
	"github.com/AndroidWrt/core/reborn/internal/proxy"
	"github.com/AndroidWrt/core/reborn/internal/services"
	"github.com/AndroidWrt/core/reborn/internal/sys"
)

func RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("/api/login", httpx.HLogin)
	mux.HandleFunc("/api/logout", httpx.HLogout)
	mux.HandleFunc("/api/auth/check", httpx.HAuthCheck)
	mux.HandleFunc("/api/password", httpx.HPassword)
	mux.HandleFunc("/api/ui", hUI)
	mux.HandleFunc("/api/system", hSystem)
	mux.HandleFunc("/api/status", HStatus)
	mux.HandleFunc("/api/sysinfo", platform.HSysinfo)
	mux.HandleFunc("/api/realtime", platform.HRealtime)
	mux.HandleFunc("/api/realtime/conntrack", platform.HConntrack)
	mux.HandleFunc("/api/platform", platform.HPlatform)
	mux.HandleFunc("/api/reboot", platform.HReboot)
	mux.HandleFunc("/api/wireless", platform.HWireless)
	mux.HandleFunc("/api/cellular", cellular.HCellular)
	mux.HandleFunc("/api/cellular/apn", cellular.HAPN)
	mux.HandleFunc("/api/sms", cellular.HSMS)
	mux.HandleFunc("/api/upnp", services.HUPnP)
	mux.HandleFunc("/api/upnp/delete", services.HUPnPDelete)
	mux.HandleFunc("/api/ddns", services.HDDNS)
	mux.HandleFunc("/api/ddns/update", services.HDDNSUpdate)
	mux.HandleFunc("/api/diag", platform.HDiag)
	mux.HandleFunc("/api/procs", platform.HProcs)
	mux.HandleFunc("/api/procs/signal", platform.HProcSignal)
	mux.HandleFunc("/api/dmesg", platform.HDmesg)
	mux.HandleFunc("/api/firewall/status", platform.HFwStatus)
	mux.HandleFunc("/api/crontab", services.HCrontab)
	mux.HandleFunc("/api/lite", ops.HLite)
	mux.HandleFunc("/api/lite/check", ops.HLiteCheck)
	mux.HandleFunc("/api/lite/install", ops.HLiteInstall)
	mux.HandleFunc("/api/config", hConfig)
	mux.HandleFunc("/api/toggle", hToggle)
	mux.HandleFunc("/api/apply", hApply)
	mux.HandleFunc("/api/nodes", hNodes)
	mux.HandleFunc("/api/nodes/active", hNodeActive)
	mux.HandleFunc("/api/nodes/import", hNodesImport)
	mux.HandleFunc("/api/nodes/delete", hNodeDelete)
	mux.HandleFunc("/api/logs", hLogs)
	mux.HandleFunc("/api/netctl", network.HNetctl)
	mux.HandleFunc("/api/netctl/apply", network.HNetctlApply)
	mux.HandleFunc("/api/netctl/ethport", network.HEthPort)
	mux.HandleFunc("/api/interfaces", network.HInterfaces)
	mux.HandleFunc("/api/routes", network.HRoutes)
	mux.HandleFunc("/api/hotspot", network.HHotspot)
	mux.HandleFunc("/api/update", ops.HUpdate)
	mux.HandleFunc("/api/update/check", ops.HUpdateCheck)
	mux.HandleFunc("/api/nodes/ping", proxy.HNodesPing)
	mux.HandleFunc("/api/subs/update", proxy.HSubsUpdate)
	mux.HandleFunc("/api/subs/delete-nodes", proxy.HSubsDeleteNodes)
	mux.HandleFunc("/api/rules/update", proxy.HRulesUpdate)
	mux.HandleFunc("/api/rules/info", proxy.HRulesInfo)
	mux.HandleFunc("/api/ssh", services.HSSH)
	mux.HandleFunc("/api/firewall", firewall.HFirewall)
	mux.HandleFunc("/api/ssh/keys", services.HSSHKeys)
	mux.HandleFunc("/api/backup", ops.HBackup)
	mux.HandleFunc("/api/backup/check", ops.HRestoreCheck)
	mux.HandleFunc("/api/backup/restore", ops.HRestoreApply)
	mux.HandleFunc("/api/backup/reset", ops.HReset)
}

// hUI is a public endpoint: the UI language is needed before login.
func hUI(w http.ResponseWriter, r *http.Request) {
	c := config.Get()
	httpx.OK(w, map[string]string{"lang": c.System.Lang, "hostname": c.System.Hostname})
}

// hSystem reads/saves System → System settings (hostname, language).
func hSystem(w http.ResponseWriter, r *http.Request) {
	c := config.Get()
	if r.Method == http.MethodGet {
		httpx.OK(w, c.System)
		return
	}
	var in config.SystemConfig
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		httpx.FailCode(w, 400, "bad_request", err.Error())
		return
	}
	if strings.TrimSpace(in.Hostname) == "" {
		in.Hostname = c.System.Hostname
	}
	if in.Lang == "" {
		in.Lang = "auto"
	}
	c.System = in
	if err := config.Save(c); err != nil {
		httpx.FailCode(w, 500, "save_failed", err.Error())
		return
	}
	httpx.OK(w, c.System)
}

func hConfig(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		c := *config.Get()
		c.Auth = config.AuthConfig{Username: c.Auth.Username} // do not send the password hash
		httpx.OK(w, &c)
		return
	}
	if r.Method != http.MethodPost {
		httpx.FailCode(w, 405, "bad_request", "method")
		return
	}
	var in config.Config
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		httpx.FailCode(w, 400, "bad_request", err.Error())
		return
	}
	in.Auth = config.Get().Auth // keep auth; it must not be overwritten via config
	if !config.InterModes[in.Intercept] {
		in.Intercept = "auto"
	}
	if err := firewall.Validate(&in.Firewall); err != nil {
		httpx.FailErr(w, 400, "bad_request", err)
		return
	}
	if in.UPnP.UUID == "" {
		in.UPnP.UUID = config.Get().UPnP.UUID
	}
	if err := services.ValidateUPnP(&in.UPnP); err != nil {
		httpx.FailErr(w, 400, "bad_request", err)
		return
	}
	if err := services.ValidateDDNS(in.DDNS); err != nil {
		httpx.FailErr(w, 400, "bad_request", err)
		return
	}
	if err := config.Save(&in); err != nil {
		httpx.FailCode(w, 500, "save_failed", err.Error())
		return
	}
	services.SSHApply(&in)
	services.UPnPApply(&in)
	if err := firewall.Apply(&in, false); err != nil {
		httpx.FailErr(w, 500, "apply_failed", err)
		return
	}
	if err := proxy.Reconcile(&in); err != nil {
		httpx.FailErr(w, 500, "apply_failed", err)
		return
	}
	httpx.Result(w, "saved_applied", nil)
}

func hToggle(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Enabled bool `json:"enabled"`
	}
	json.NewDecoder(r.Body).Decode(&in)
	c := config.Get()
	c.Enabled = in.Enabled
	config.Save(c)
	if err := proxy.Reconcile(c); err != nil {
		httpx.FailErr(w, 500, "apply_failed", err)
		return
	}
	httpx.OK(w, map[string]bool{"enabled": c.Enabled})
}

func hApply(w http.ResponseWriter, r *http.Request) {
	c := config.Get()
	if err := proxy.Reconcile(c); err != nil {
		httpx.FailErr(w, 500, "apply_failed", err)
		return
	}
	httpx.Result(w, "applied", nil)
}

func hNodes(w http.ResponseWriter, r *http.Request) {
	c := config.Get()
	if r.Method == http.MethodGet {
		httpx.OK(w, c.Nodes)
		return
	}
	if r.Method != http.MethodPost {
		httpx.FailCode(w, 405, "bad_request", "method")
		return
	}
	var n config.Node
	if err := json.NewDecoder(r.Body).Decode(&n); err != nil {
		httpx.FailCode(w, 400, "bad_request", err.Error())
		return
	}
	if n.ID == "" {
		n.ID = fmt.Sprintf("n%d", time.Now().UnixNano())
		c.Nodes = append(c.Nodes, n)
	} else {
		found := false
		for i := range c.Nodes {
			if c.Nodes[i].ID == n.ID {
				c.Nodes[i] = n
				found = true
				break
			}
		}
		if !found {
			c.Nodes = append(c.Nodes, n)
		}
	}
	config.Save(c)
	// The node being edited is in use: regenerate the config, otherwise the running xray keeps the old parameters.
	if c.Enabled && config.NodeInUse(c, n.ID) {
		if err := proxy.Reconcile(c); err != nil {
			httpx.FailErr(w, 500, "apply_failed", err)
			return
		}
	}
	httpx.OK(w, n)
}

func hNodeActive(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ID string `json:"id"`
	}
	json.NewDecoder(r.Body).Decode(&in)
	c := config.Get()
	c.Proxy.TCPNode = in.ID
	config.Save(c)
	if c.Enabled {
		if err := proxy.Reconcile(c); err != nil {
			httpx.FailErr(w, 500, "apply_failed", err)
			return
		}
	}
	httpx.OK(w, map[string]string{"active": in.ID})
}

func hNodeDelete(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ID string `json:"id"`
	}
	json.NewDecoder(r.Body).Decode(&in)
	c := config.Get()
	inUse := config.NodeInUse(c, in.ID)
	var out []config.Node
	for _, n := range c.Nodes {
		if n.ID != in.ID {
			out = append(out, n)
		}
	}
	c.Nodes = out
	config.DropDangling(c)
	config.Save(c)
	if c.Enabled && inUse {
		if err := proxy.Reconcile(c); err != nil {
			httpx.FailErr(w, 500, "apply_failed", err)
			return
		}
	}
	httpx.OK(w, map[string]int{"count": len(out)})
}

func hNodesImport(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Text string `json:"text"` // multi-line share links or subscription content
		URL  string `json:"url"`  // subscription URL
	}
	json.NewDecoder(r.Body).Decode(&in)
	text := in.Text
	if in.URL != "" {
		body, err := proxy.FetchSubscription(in.URL)
		if err != nil {
			httpx.FailCode(w, 400, "sub_fetch_failed", err.Error())
			return
		}
		text = body
	}
	nodes, errs := proxy.ParseLinks(text)
	if len(nodes) == 0 {
		httpx.FailCode(w, 400, "no_nodes_parsed", strings.Join(errs, "; "))
		return
	}
	c := config.Get()
	c.Nodes = append(c.Nodes, nodes...)
	if c.Proxy.TCPNode == "" && len(c.Nodes) > 0 {
		c.Proxy.TCPNode = c.Nodes[0].ID
	}
	config.Save(c)
	httpx.OK(w, map[string]interface{}{"imported": len(nodes), "errors": errs})
}

func hLogs(w http.ResponseWriter, r *http.Request) {
	name := r.URL.Query().Get("name")
	allow := map[string]string{
		"xray":        "xray.log",
		"xray-access": "xray-access.log",
		"smartdns":    "smartdns.log",
		"reborn":      "reborn.log",
		"cron":        "cron.log",
	}
	fn, known := allow[name]
	if !known {
		httpx.FailCode(w, 400, "unknown_log", name)
		return
	}
	b, _ := sys.TailFile(filepath.Join(sys.LogDir, fn), 400)
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Write(b)
}
