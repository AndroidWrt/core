// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).

package platform

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os/exec"
	"regexp"
	"strings"
	"time"

	"github.com/AndroidWrt/core/reborn/internal/config"
	"github.com/AndroidWrt/core/reborn/internal/httpx"
	"github.com/AndroidWrt/core/reborn/internal/netutil"
	"github.com/AndroidWrt/core/reborn/internal/sys"
)

// Network → Diagnostics (mirrors LuCI's ping / traceroute / nslookup). Tools run without a shell, with a fixed
// argument list and the host as the last argument, so a host can never turn into an option or a command.

var reDiagHost = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.:-]{0,252}$`)

// diagCommand returns the program and arguments for a tool; ok is false for an unknown tool or a bad host
func diagCommand(tool, host string) (string, []string, bool) {
	if !reDiagHost.MatchString(host) || strings.Contains(host, "..") {
		return "", nil, false
	}
	switch tool {
	case "ping":
		return "/system/bin/ping", []string{"-c", "5", "-W", "3", host}, true
	case "ping6":
		return "/system/bin/ping6", []string{"-c", "5", "-W", "3", host}, true
	case "traceroute":
		return TracerouteBin(), []string{"-n", "-q", "1", "-w", "2", "-m", "20", host}, TracerouteBin() != ""
	case "traceroute6":
		return TracerouteBin(), []string{"-6", "-n", "-q", "1", "-w", "2", "-m", "20", host}, TracerouteBin() != ""
	}
	return "", nil, false
}

// nslookup answers in the familiar busybox layout, using the same servers as rebornd's own resolver
func nslookup(ctx context.Context, host, server string) string {
	if server == "" {
		servers := netutil.ResolverServers(config.Get(), netutil.SmartdnsRunning())
		server = servers[0]
	}
	r := &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, network, server)
	}}
	var b strings.Builder
	fmt.Fprintf(&b, "Server:\t\t%s\n\n", server)
	if ip := net.ParseIP(host); ip != nil {
		names, err := r.LookupAddr(ctx, host)
		if err != nil {
			fmt.Fprintf(&b, "** server can't find %s: %v\n", host, err)
		}
		for _, n := range names {
			fmt.Fprintf(&b, "%s\tname = %s\n", host, n)
		}
		return b.String()
	}
	addrs, err := r.LookupIPAddr(ctx, host)
	if err != nil {
		fmt.Fprintf(&b, "** server can't find %s: %v\n", host, err)
		return b.String()
	}
	fmt.Fprintf(&b, "Name:\t%s\n", host)
	for _, a := range addrs {
		fmt.Fprintf(&b, "Address: %s\n", a.IP)
	}
	return b.String()
}

func HDiag(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Tool   string `json:"tool"`
		Host   string `json:"host"`
		Server string `json:"server"` // nslookup only
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		httpx.FailCode(w, 400, "bad_request", err.Error())
		return
	}
	in.Host = strings.TrimSpace(in.Host)
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	if in.Tool == "nslookup" {
		if !reDiagHost.MatchString(in.Host) {
			httpx.FailCode(w, 400, "bad_request", "host")
			return
		}
		server := strings.TrimSpace(in.Server)
		if server != "" {
			if net.ParseIP(server) != nil {
				server = net.JoinHostPort(server, "53")
			} else if h, _, err := net.SplitHostPort(server); err != nil || net.ParseIP(h) == nil {
				httpx.FailCode(w, 400, "bad_request", "server")
				return
			}
		}
		httpx.OK(w, map[string]string{"output": nslookup(ctx, in.Host, server)})
		return
	}
	if c := GetCaps()[in.Tool]; c.Reason != "" {
		httpx.FailCode(w, 400, c.Reason, in.Tool)
		return
	}
	bin, args, valid := diagCommand(in.Tool, in.Host)
	if !valid {
		httpx.FailCode(w, 400, "bad_request", "tool / host")
		return
	}
	out, _ := exec.CommandContext(ctx, bin, args...).CombinedOutput()
	httpx.OK(w, map[string]string{"output": sys.Truncate(string(out), 64<<10)})
}
