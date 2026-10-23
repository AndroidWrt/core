package main

import (
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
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

func ifaceType(name string) string {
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

func readSysNet(iface, key string) string {
	b, err := os.ReadFile(filepath.Join("/sys/class/net", iface, key))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

func collectInterfaces() []IfaceInfo {
	var out []IfaceInfo
	ifaces, _ := net.Interfaces()
	for _, in := range ifaces {
		ii := IfaceInfo{
			Name: in.Name,
			Type: ifaceType(in.Name),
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
		if v := readSysNet(in.Name, "statistics/rx_bytes"); v != "" {
			ii.RxBytes, _ = strconv.ParseUint(v, 10, 64)
		}
		if v := readSysNet(in.Name, "statistics/tx_bytes"); v != "" {
			ii.TxBytes, _ = strconv.ParseUint(v, 10, 64)
		}
		ii.Carrier = readSysNet(in.Name, "carrier") == "1"
		if sp := readSysNet(in.Name, "speed"); sp != "" && sp != "-1" {
			ii.Speed = sp + " Mbps"
		}
		out = append(out, ii)
	}
	return out
}

func hInterfaces(w http.ResponseWriter, r *http.Request) {
	ok(w, collectInterfaces())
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

var routeTypes = map[string]bool{
	"unicast": true, "local": true, "broadcast": true, "multicast": true,
	"throw": true, "unreachable": true, "prohibit": true, "blackhole": true, "nat": true, "anycast": true,
}

// parseRoutes parses the text output of `ip route show table all` (the device's bundled iproute2 is too old for -j)
func parseRoutes(out string) []Route {
	var rs []Route
	for _, line := range splitNonEmpty(out) {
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

func parseRules(out string) []Rule {
	var rs []Rule
	for _, line := range splitNonEmpty(out) {
		pr, rule, found := strings.Cut(line, ":")
		if !found {
			continue
		}
		rs = append(rs, Rule{Priority: strings.TrimSpace(pr), Rule: strings.TrimSpace(rule)})
	}
	return rs
}

func hRoutes(w http.ResponseWriter, r *http.Request) {
	ok(w, RouteInfo{
		V4:     parseRoutes(sh("ip -4 route show table all")),
		V6:     parseRoutes(sh("ip -6 route show table all")),
		Rules4: parseRules(sh("ip -4 rule show")),
		Rules6: parseRules(sh("ip -6 rule show")),
	})
}

func splitNonEmpty(s string) []string {
	var out []string
	for _, l := range strings.Split(s, "\n") {
		if t := strings.TrimSpace(l); t != "" {
			out = append(out, t)
		}
	}
	return out
}

// HotspotInfo current hotspot (SoftAP) info
type HotspotInfo struct {
	Active  bool   `json:"active"`
	Iface   string `json:"iface"`
	Addr    string `json:"addr"`
	SSID    string `json:"ssid"`
	Clients int    `json:"clients"`
}

func hHotspot(w http.ResponseWriter, r *http.Request) {
	ap := detectAPInterface("auto")
	hi := HotspotInfo{Iface: ap, Addr: ifaceAddr(ap)}
	hi.Active = hi.Addr != ""
	// Best-effort extraction of the SSID from dumpsys wifi
	dump := sh("dumpsys wifi 2>/dev/null | grep -iE 'SoftAp|ApConfiguration|mSSID' | head -20")
	for _, line := range strings.Split(dump, "\n") {
		if strings.Contains(strings.ToLower(line), "ssid") && hi.SSID == "" {
			if idx := strings.Index(line, "="); idx >= 0 {
				hi.SSID = strings.TrimSpace(strings.Trim(line[idx+1:], " \"',"))
			}
		}
	}
	hi.Clients = len(apClients(ap))
	ok(w, hi)
}
