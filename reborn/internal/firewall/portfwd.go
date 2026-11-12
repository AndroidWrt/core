// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).

package firewall

import (
	"bytes"
	"fmt"
	"net"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/AndroidWrt/core/reborn/internal/config"
	"github.com/AndroidWrt/core/reborn/internal/netutil"
	"github.com/AndroidWrt/core/reborn/internal/sys"
)

// Port Forwards ("Network → Firewall → Port Forwards"): forward ports of WAN addresses to LAN clients,
// matching OpenWrt firewall3's redirect rules.
//
// The route back to the client already exists: Android puts the tethering subnet in its local_network table.
// Android's DHCP server has no static leases, so a forward can follow a client by MAC address instead of a fixed IP.

type neighEntry struct {
	ip        string
	reachable bool
}

// ParseNeigh parses `ip -4 neigh show dev X`: "192.168.43.10 lladdr aa:bb:cc:dd:ee:ff REACHABLE"
func ParseNeigh(out string) map[string]neighEntry {
	m := map[string]neighEntry{}
	for _, l := range sys.SplitNonEmpty(out) {
		f := strings.Fields(l)
		if len(f) < 3 || net.ParseIP(f[0]).To4() == nil {
			continue
		}
		mac, state := "", f[len(f)-1]
		for i := 0; i+1 < len(f); i++ {
			if f[i] == "lladdr" {
				mac = strings.ToLower(f[i+1])
			}
		}
		if mac == "" || state == "FAILED" || state == "INCOMPLETE" {
			continue
		}
		e := neighEntry{ip: f[0], reachable: state == "REACHABLE" || state == "DELAY" || state == "PROBE" || state == "PERMANENT"}
		if old, ok := m[mac]; !ok || (e.reachable && !old.reachable) {
			m[mac] = e
		}
	}
	return m
}

// LanNeighbors maps client MAC → IPv4 address from the neighbor tables of the lan devices.
// A REACHABLE entry wins over a STALE one when a client has changed its address.
func LanNeighbors(lan []string) map[string]string {
	m := map[string]string{}
	fresh := map[string]bool{}
	for _, dev := range lan {
		out, _ := sys.Run("/system/bin/ip", "-4", "neigh", "show", "dev", dev)
		for mac, n := range ParseNeigh(out) {
			if _, seen := m[mac]; !seen || (n.reachable && !fresh[mac]) {
				m[mac], fresh[mac] = n.ip, n.reachable
			}
		}
	}
	return m
}

func FollowsMAC(rs []config.FwRedirect) bool {
	for _, r := range rs {
		if r.Enabled && r.DestMAC != "" {
			return true
		}
	}
	return false
}

// RedirectTargets resolves the current internal address of every enabled forward (id → IPv4); forwards whose client is not around are left out
func RedirectTargets(rs []config.FwRedirect, neigh map[string]string) map[string]string {
	out := map[string]string{}
	for _, r := range rs {
		if !r.Enabled {
			continue
		}
		ip := r.DestIP
		if r.DestMAC != "" {
			if cur, ok := neigh[strings.ToLower(sys.MacRe.Replace(r.DestMAC))]; ok {
				ip = cur
			}
		}
		if ip != "" {
			out[r.ID] = ip
		}
	}
	return out
}

// BuildDNAT builds the port forward chains of generation gen; returns false (and builds nothing) when no forward applies
// and UPnP is off. With UPnP on, the wan dispatch also jumps to AWRT_UPNP (maintained by services/upnp.go) after the static forwards.
func BuildDNAT(t *Ipt, c config.FirewallConfig, gen string, wan []string, targets map[string]string, upnpOn bool) bool {
	pre, dnat, fwd := fwChain(gen, "PRE"), fwChain(gen, "DNAT"), fwChain(gen, "FWD")
	var rules [][]string
	for _, r := range c.Redirects {
		ip, ok := targets[r.ID]
		if !r.Enabled || !ok {
			continue
		}
		to := ip
		if r.DestPort != "" {
			to += ":" + strings.ReplaceAll(r.DestPort, ":", "-")
		}
		srcs := r.SrcIP
		if len(srcs) == 0 {
			srcs = []string{""}
		}
		for _, src := range srcs {
			for _, p := range r.Proto {
				args := []string{"-t", "nat", "-A", dnat}
				if src != "" {
					args = append(args, "-s", src)
				}
				args = append(args, "-p", p, "--dport", strings.ReplaceAll(r.SrcDPort, "-", ":"), "-j", "DNAT", "--to-destination", to)
				rules = append(rules, args)
			}
		}
	}
	if (len(rules) == 0 && !upnpOn) || len(wan) == 0 {
		return false
	}
	if upnpOn {
		t.Quiet("-t", "nat", "-N", ChainUPnP)
	}
	for _, ch := range []string{pre, dnat} {
		t.Quiet("-t", "nat", "-N", ch)
		t.Quiet("-t", "nat", "-F", ch)
	}
	t.Quiet("-N", fwd)
	t.Quiet("-F", fwd)
	for _, dev := range wan {
		t.Do("-t", "nat", "-A", pre, "-i", dev, "-j", dnat)
		if upnpOn {
			t.Do("-t", "nat", "-A", pre, "-i", dev, "-j", ChainUPnP)
		}
		t.Do("-A", fwd, "-i", dev, "-m", "conntrack", "--ctstate", "DNAT", "-j", "ACCEPT")
	}
	for _, args := range rules {
		t.Do(args...)
	}
	return true
}

// ---- Validation ----

var RePortRange = regexp.MustCompile(`^(\d{1,5})(?:[-:](\d{1,5}))?$`)

// PortRange parses "80" / "8000-8100" into its bounds; ok is false for anything else
func PortRange(s string) (lo, hi int, ok bool) {
	m := RePortRange.FindStringSubmatch(s)
	if m == nil {
		return 0, 0, false
	}
	lo, _ = strconv.Atoi(m[1])
	hi = lo
	if m[2] != "" {
		hi, _ = strconv.Atoi(m[2])
	}
	return lo, hi, lo >= 1 && hi <= 65535 && lo <= hi
}

func ValidateRedirect(r config.FwRedirect) error {
	if !ReFwName.MatchString(r.Name) {
		return fmt.Errorf("port forward %q", r.Name)
	}
	if len(r.Proto) == 0 {
		return fmt.Errorf("port forward %q: protocol", r.Name)
	}
	for _, p := range r.Proto {
		if p != "tcp" && p != "udp" {
			return fmt.Errorf("port forward %q: protocol %q", r.Name, p)
		}
	}
	slo, shi, ok := PortRange(r.SrcDPort)
	if !ok {
		return fmt.Errorf("port forward %q: external port %q", r.Name, r.SrcDPort)
	}
	if r.DestPort != "" {
		dlo, dhi, ok := PortRange(r.DestPort)
		// A range only maps one to one onto the same range, so the internal port is either a single port or that same range
		if !ok || (dlo != dhi && (dlo != slo || dhi != shi)) {
			return fmt.Errorf("port forward %q: internal port %q", r.Name, r.DestPort)
		}
	}
	if r.DestMAC != "" {
		if hw, err := net.ParseMAC(sys.MacRe.Replace(r.DestMAC)); err != nil || len(hw) != 6 {
			return fmt.Errorf("port forward %q: MAC %q", r.Name, r.DestMAC)
		}
	}
	if r.DestIP == "" && r.DestMAC == "" {
		return fmt.Errorf("port forward %q: internal IP address", r.Name)
	}
	if r.DestIP != "" && net.ParseIP(r.DestIP).To4() == nil {
		return fmt.Errorf("port forward %q: internal IP address %q", r.Name, r.DestIP)
	}
	for _, s := range r.SrcIP {
		if ip := net.ParseIP(s); ip != nil {
			if ip.To4() == nil {
				return fmt.Errorf("port forward %q: address %q", r.Name, s)
			}
			continue
		}
		if ip, _, err := net.ParseCIDR(s); err != nil || ip.To4() == nil {
			return fmt.Errorf("port forward %q: address %q", r.Name, s)
		}
	}
	return nil
}

// LanClients lists the clients currently seen on the lan devices (destination picker for port forwards)
func LanClients(lan []string) []netutil.Client {
	cs := []netutil.Client{}
	for _, dev := range lan {
		cs = append(cs, netutil.APClients(dev)...)
	}
	sort.Slice(cs, func(i, j int) bool {
		return bytes.Compare(net.ParseIP(cs[i].IP).To16(), net.ParseIP(cs[j].IP).To16()) < 0
	})
	return cs
}
