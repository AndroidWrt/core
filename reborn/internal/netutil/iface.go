// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).

package netutil

import (
	"bufio"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/AndroidWrt/core/reborn/internal/sys"
)

type IfaceInfo struct {
	Name    string   `json:"name"`
	Type    string   `json:"type"` // ethernet|wifi|ap|cellular|usb|loopback|vpn|other
	Up      bool     `json:"up"`
	MAC     string   `json:"mac"`
	IPv4    []string `json:"ipv4"`
	IPv6    []string `json:"ipv6"`
	MTU     int      `json:"mtu"`
	RxBytes uint64   `json:"rxBytes"`
	TxBytes uint64   `json:"txBytes"`
	Speed   string   `json:"speed"`   // negotiated Ethernet speed
	Carrier bool     `json:"carrier"` // whether there is a link
}

type Client struct {
	IP   string `json:"ip"`
	MAC  string `json:"mac"`
	Name string `json:"name"`
}

// Route mirrors the columns of the LuCI "Status → Routing" table
type Route struct {
	Target   string `json:"target"`
	Gateway  string `json:"gateway"`
	Device   string `json:"device"`
	Table    string `json:"table"`
	Protocol string `json:"protocol"`
	Metric   string `json:"metric"`
	Type     string `json:"type"` // unicast/local/broadcast/...
}

type Rule struct {
	Priority string `json:"priority"`
	Rule     string `json:"rule"`
}

type RouteInfo struct {
	V4     []Route `json:"v4"`
	V6     []Route `json:"v6"`
	Rules4 []Rule  `json:"rules4"`
	Rules6 []Rule  `json:"rules6"`
}

type HotspotInfo struct {
	Active  bool   `json:"active"`
	Iface   string `json:"iface"`
	Addr    string `json:"addr"`
	SSID    string `json:"ssid"`
	Clients int    `json:"clients"`
}

func IfaceType(name string) string {
	switch {
	case name == "lo":
		return "loopback"
	case strings.HasPrefix(name, "swlan") || strings.HasPrefix(name, "ap"):
		return "ap"
	case strings.HasPrefix(name, "wlan") || strings.HasPrefix(name, "p2p"):
		return "wifi"
	case strings.HasPrefix(name, "rmnet") || strings.HasPrefix(name, "ccmni") || strings.HasPrefix(name, "epdg"):
		return "cellular"
	case strings.HasPrefix(name, "eth"):
		return "ethernet"
	case strings.HasPrefix(name, "usb") || strings.HasPrefix(name, "ncm") || strings.HasPrefix(name, "rndis"):
		return "usb"
	case strings.HasPrefix(name, "tun") || strings.HasPrefix(name, "ppp") || strings.HasPrefix(name, "vti"):
		return "vpn"
	default:
		return "other"
	}
}

func ReadSysNet(iface, key string) string {
	b, err := os.ReadFile(filepath.Join("/sys/class/net", iface, key))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

func CollectInterfaces() []IfaceInfo {
	var out []IfaceInfo
	ifaces, _ := net.Interfaces()
	for _, in := range ifaces {
		ii := IfaceInfo{
			Name: in.Name,
			Type: IfaceType(in.Name),
			Up:   in.Flags&net.FlagUp != 0,
			MAC:  in.HardwareAddr.String(),
			MTU:  in.MTU,
		}
		addrs, _ := in.Addrs()
		for _, a := range addrs {
			ipn, ok := a.(*net.IPNet)
			if !ok {
				continue
			}
			if ipn.IP.To4() != nil {
				ii.IPv4 = append(ii.IPv4, ipn.String())
			} else if !ipn.IP.IsLinkLocalUnicast() {
				ii.IPv6 = append(ii.IPv6, ipn.String())
			}
		}
		// /sys statistics and link
		if v := ReadSysNet(in.Name, "statistics/rx_bytes"); v != "" {
			ii.RxBytes, _ = strconv.ParseUint(v, 10, 64)
		}
		if v := ReadSysNet(in.Name, "statistics/tx_bytes"); v != "" {
			ii.TxBytes, _ = strconv.ParseUint(v, 10, 64)
		}
		ii.Carrier = ReadSysNet(in.Name, "carrier") == "1"
		if sp := ReadSysNet(in.Name, "speed"); sp != "" && sp != "-1" {
			ii.Speed = sp + " Mbps"
		}
		out = append(out, ii)
	}
	return out
}

var routeTypes = map[string]bool{
	"unicast": true, "local": true, "broadcast": true, "multicast": true,
	"throw": true, "unreachable": true, "prohibit": true, "blackhole": true, "nat": true, "anycast": true,
}

// ParseRoutes parses the text output of `ip route show table all` (the device's bundled iproute2 is too old for -j)
func ParseRoutes(out string) []Route {
	var rs []Route
	for _, line := range sys.SplitNonEmpty(out) {
		f := strings.Fields(line)
		if len(f) == 0 {
			continue
		}
		r := Route{Type: "unicast", Table: "main"}
		i := 0
		if routeTypes[f[0]] {
			r.Type = f[0]
			i = 1
		}
		if i < len(f) {
			r.Target = f[i]
			i++
		}
		for ; i < len(f); i++ {
			if i+1 >= len(f) {
				break
			}
			switch f[i] {
			case "via":
				r.Gateway = f[i+1]
				i++
			case "dev":
				r.Device = f[i+1]
				i++
			case "table":
				r.Table = f[i+1]
				i++
			case "proto":
				r.Protocol = f[i+1]
				i++
			case "metric":
				r.Metric = f[i+1]
				i++
			}
		}
		rs = append(rs, r)
	}
	return rs
}

func ParseRules(out string) []Rule {
	var rs []Rule
	for _, line := range sys.SplitNonEmpty(out) {
		pr, rule, found := strings.Cut(line, ":")
		if !found {
			continue
		}
		rs = append(rs, Rule{Priority: strings.TrimSpace(pr), Rule: strings.TrimSpace(rule)})
	}
	return rs
}

func BinVersion(bin string, args ...string) string {
	out, err := exec.Command(bin, args...).CombinedOutput()
	if err != nil {
		return ""
	}
	line := strings.SplitN(strings.TrimSpace(string(out)), "\n", 2)[0]
	return strings.TrimSpace(line)
}

func IfaceAddr(name string) string {
	in, err := net.InterfaceByName(name)
	if err != nil {
		return ""
	}
	addrs, _ := in.Addrs()
	for _, a := range addrs {
		if ipn, ok := a.(*net.IPNet); ok && ipn.IP.To4() != nil {
			return ipn.String()
		}
	}
	return ""
}

// DetectUplink returns the egress interface of the default route
func DetectUplink() (string, string) {
	out, err := exec.Command("/system/bin/ip", "route", "show", "default").CombinedOutput()
	if err == nil {
		fields := strings.Fields(string(out))
		for i, f := range fields {
			if f == "dev" && i+1 < len(fields) {
				iface := fields[i+1]
				return iface, IfaceAddr(iface)
			}
		}
	}
	return "", ""
}

// DetectAPInterface returns the hotspot AP interface name; detects it automatically when auto
func DetectAPInterface(pref string) string {
	candidates := []string{"swlan0", "ap0", "wlan1", "rndis0", "usb0", "ncm0"}
	if pref != "" && pref != "auto" {
		return pref
	}
	ifaces, _ := net.Interfaces()
	byName := map[string]net.Interface{}
	for _, in := range ifaces {
		byName[in.Name] = in
	}
	for _, name := range candidates {
		in, ok := byName[name]
		if !ok || in.Flags&net.FlagUp == 0 {
			continue
		}
		addrs, _ := in.Addrs()
		for _, a := range addrs {
			if ipn, ok := a.(*net.IPNet); ok && ipn.IP.To4() != nil {
				return name
			}
		}
	}
	return "swlan0"
}

// APClients reads the AP interface's neighbor table + dnsmasq lease names
func APClients(ap string) []Client {
	leases := ReadLeases()
	var cs []Client
	out, err := exec.Command("/system/bin/ip", "neigh", "show", "dev", ap).CombinedOutput()
	if err != nil {
		return cs
	}
	sc := bufio.NewScanner(strings.NewReader(string(out)))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) < 1 {
			continue
		}
		ip := f[0]
		mac := ""
		state := ""
		for i := 0; i < len(f); i++ {
			if f[i] == "lladdr" && i+1 < len(f) {
				mac = f[i+1]
			}
		}
		if len(f) > 0 {
			state = f[len(f)-1]
		}
		if state == "FAILED" || mac == "" {
			continue
		}
		cs = append(cs, Client{IP: ip, MAC: mac, Name: leases[strings.ToLower(mac)]})
	}
	return cs
}

func ReadLeases() map[string]string {
	m := map[string]string{}
	for _, path := range []string{"/data/misc/dhcp/dnsmasq.leases", "/data/misc/dhcp/dhcpd.leases"} {
		out, err := exec.Command("/system/bin/cat", path).CombinedOutput()
		if err != nil {
			continue
		}
		sc := bufio.NewScanner(strings.NewReader(string(out)))
		for sc.Scan() {
			f := strings.Fields(sc.Text())
			// Format: <expiry> <mac> <ip> <name> <clientid>
			if len(f) >= 4 {
				m[strings.ToLower(f[1])] = f[3]
			}
		}
	}
	return m
}

// DefaultNetIfaces reads Android's default network: the X in "fwmark 0x0/0xffff … lookup X" from ip rule is the default network's routing table (named after the interface)
func DefaultNetIfaces() []string {
	out, _ := sys.Run("/system/bin/ip", "rule")
	var r []string
	for _, l := range strings.Split(out, "\n") {
		if !strings.Contains(l, "fwmark 0x0/0xffff") {
			continue
		}
		f := strings.Fields(l)
		for i := 0; i+1 < len(f); i++ {
			if f[i] == "lookup" {
				if _, err := net.InterfaceByName(f[i+1]); err == nil {
					r = append(r, f[i+1])
				}
			}
		}
	}
	return r
}
