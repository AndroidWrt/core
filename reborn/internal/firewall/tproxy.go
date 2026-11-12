// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).

package firewall

import (
	"fmt"
	"log"
	"net"
	"os/exec"
	"strings"

	"github.com/AndroidWrt/core/reborn/internal/config"
	"github.com/AndroidWrt/core/reborn/internal/netutil"
	"github.com/AndroidWrt/core/reborn/internal/sys"
)

const (
	fwmark    = "0x1"
	routeTab  = "233" // Android's rt_tables already names 100 as ippt (IP passthrough), so avoid it
	ChainMain = "REBORN"
	ChainDNS  = "REBORN_DNS"
	ChainUPnP = "AWRT_UPNP"
)

// Ipt is an iptables / ip6tables executor; failures are recorded but don't abort (if a module is missing, apply as many of the remaining rules as possible)
type Ipt struct {
	Bin  string
	Errs []string
	Dry  []string // when non-nil, only record instead of executing (for unit tests)
}

// -w: wait for the xtables lock. Android's netd changes rules often, and without waiting commands simply fail
func (t *Ipt) Do(args ...string) error {
	if t.Dry != nil {
		t.Dry = append(t.Dry, strings.Join(args, " "))
		return nil
	}
	out, err := sys.Run(t.Bin, append([]string{"-w"}, args...)...)
	if err != nil {
		t.Errs = append(t.Errs, fmt.Sprintf("%s %s: %s", t.Bin, strings.Join(args, " "), out))
	}
	return err
}

func (t *Ipt) Quiet(args ...string) {
	if t.Dry == nil {
		sys.Run(t.Bin, append([]string{"-w"}, args...)...)
	}
}

// PortRules applies one rule per port / port range.
// No -m multiport: some Android kernels lack xt_multiport (on the SCR01 iptables reports Couldn't find match `multiport')
func (t *Ipt) PortRules(proto string, ports []string, target ...string) {
	for _, p := range ports {
		t.Do(append([]string{"-t", "mangle", "-A", ChainMain, "-p", proto, "--dport", p}, target...)...)
	}
}

func (t *Ipt) Unhook(table, from, chain string) {
	if t.Dry != nil {
		return
	}
	for i := 0; i < 5; i++ {
		if _, err := sys.Run(t.Bin, "-w", "-t", table, "-D", from, "-j", chain); err != nil {
			return
		}
	}
}

func IsMAC(s string) bool {
	_, err := net.ParseMAC(sys.MacRe.Replace(s))
	return err == nil
}

// BuildChain builds the REBORN chain for one protocol family (ip6tables for v6)
func BuildChain(t *Ipt, c *config.Config, ap string, v6 bool) {
	f := c.Forwarding
	t.Quiet("-t", "mangle", "-N", ChainMain)
	t.Quiet("-t", "mangle", "-F", ChainMain)

	// Replies of connections opened from outside (port forwards to a hotspot client) go back out the way they came in;
	// TPROXY would hand them to xray, which has no socket for them
	t.Do("-t", "mangle", "-A", ChainMain, "-m", "conntrack", "--ctdir", "REPLY", "-j", "RETURN")

	// Let LAN / reserved addresses through
	lan := c.Rules.LanIPv4
	if v6 {
		lan = c.Rules.LanIPv6
	}
	for _, n := range sys.CleanLines(lan) {
		t.Do("-t", "mangle", "-A", ChainMain, "-d", n, "-j", "RETURN")
	}
	if !v6 {
		if sub := netutil.IfaceAddr(ap); sub != "" {
			t.Do("-t", "mangle", "-A", ChainMain, "-d", sub, "-j", "RETURN")
		}
	}
	t.Do("-t", "mangle", "-A", ChainMain, "-m", "mark", "--mark", "255", "-j", "RETURN")

	// Access control: clients that are not proxied
	for _, a := range c.ACL {
		if !a.Enabled || a.Mode != "direct" {
			continue
		}
		for _, s := range a.Sources {
			s = strings.TrimSpace(s)
			switch {
			case IsMAC(s):
				t.Do("-t", "mangle", "-A", ChainMain, "-m", "mac", "--mac-source", sys.MacRe.Replace(s), "-j", "RETURN")
			case v6 == strings.Contains(s, ":"):
				t.Do("-t", "mangle", "-A", ChainMain, "-s", s, "-j", "RETURN")
			}
		}
	}

	// Drop ports (e.g. UDP 443 blocks QUIC so browsers fall back to TCP, which can be proxied)
	t.PortRules("tcp", config.ParsePorts(f.TCPDropPorts), "-j", "DROP")
	if c.Proxy.UDPNode != config.TargetClose {
		t.PortRules("udp", config.ParsePorts(f.UDPDropPorts), "-j", "DROP")
	}
	// Ports not proxied
	t.PortRules("tcp", config.ParsePorts(f.TCPNoRedirPorts), "-j", "RETURN")
	t.PortRules("udp", config.ParsePorts(f.UDPNoRedirPorts), "-j", "RETURN")

	tp := []string{"-j", "TPROXY", "--on-port", sys.Itoa(c.TproxyPort), "--tproxy-mark", fwmark}
	redir := func(proto string, ports []string) {
		if len(ports) == 0 {
			return
		}
		if config.IsAllPorts(ports) {
			t.Do(append([]string{"-t", "mangle", "-A", ChainMain, "-p", proto}, tp...)...)
			return
		}
		t.PortRules(proto, ports, tp...)
	}
	redir("tcp", config.ParsePorts(f.TCPRedirPorts))
	if c.Proxy.UDPNode != config.TargetClose {
		redir("udp", config.ParsePorts(f.UDPRedirPorts))
	}
}

// ApplyTproxy applies the transparent proxy rules and returns the AP interface
func ApplyTproxy(c *config.Config) (string, error) {
	ap := netutil.DetectAPInterface(c.APInterface)
	ClearTproxy(ap)
	sys.Run("/system/bin/sysctl", "-w", "net.ipv4.ip_forward=1")

	// Policy routing: packets marked by TPROXY are routed back to the local host
	sys.Run("/system/bin/ip", "rule", "del", "fwmark", fwmark, "table", routeTab)
	if out, err := sys.Run("/system/bin/ip", "rule", "add", "fwmark", fwmark, "table", routeTab); err != nil {
		return ap, fmt.Errorf("ip rule add: %v %s", err, out)
	}
	sys.Run("/system/bin/ip", "route", "del", "local", "default", "dev", "lo", "table", routeTab)
	if out, err := sys.Run("/system/bin/ip", "route", "add", "local", "default", "dev", "lo", "table", routeTab); err != nil {
		return ap, fmt.Errorf("ip route add: %v %s", err, out)
	}

	if !c.Proxy.ClientProxy {
		return ap, nil // client proxy is off: don't intercept hotspot traffic
	}

	v4 := &Ipt{Bin: "/system/bin/iptables"}
	BuildChain(v4, c, ap, false)
	if err := v4.Do("-t", "mangle", "-A", "PREROUTING", "-i", ap, "-j", ChainMain); err != nil {
		return ap, fmt.Errorf("iptables PREROUTING hook: %s", strings.Join(v4.Errs, "; "))
	}

	if c.Forwarding.IPv6TProxy {
		sys.Run("/system/bin/ip", "-6", "rule", "del", "fwmark", fwmark, "table", routeTab)
		sys.Run("/system/bin/ip", "-6", "rule", "add", "fwmark", fwmark, "table", routeTab)
		sys.Run("/system/bin/ip", "-6", "route", "add", "local", "::/0", "dev", "lo", "table", routeTab)
		v6 := &Ipt{Bin: "/system/bin/ip6tables"}
		BuildChain(v6, c, ap, true)
		v6.Do("-t", "mangle", "-A", "PREROUTING", "-i", ap, "-j", ChainMain)
		v4.Errs = append(v4.Errs, v6.Errs...)
	}

	// DNS redirect: port 53 of hotspot clients → smartdns
	if c.Proxy.DNSRedirect {
		v4.Quiet("-t", "nat", "-N", ChainDNS)
		v4.Quiet("-t", "nat", "-F", ChainDNS)
		v4.Do("-t", "nat", "-A", ChainDNS, "-p", "udp", "--dport", "53", "-j", "REDIRECT", "--to-ports", sys.Itoa(c.DNS.ListenPort))
		v4.Do("-t", "nat", "-A", ChainDNS, "-p", "tcp", "--dport", "53", "-j", "REDIRECT", "--to-ports", sys.Itoa(c.DNS.ListenPort))
		v4.Do("-t", "nat", "-A", "PREROUTING", "-i", ap, "-j", ChainDNS)
	}
	for _, e := range v4.Errs {
		log.Printf("netrules: %s", e)
	}
	return ap, nil
}

// ClearTproxy clears the rules (tries all known hotspot interfaces when ap is empty)
func ClearTproxy(ap string) {
	ifaces := []string{ap}
	if ap == "" {
		ifaces = []string{"swlan0", "ap0", "wlan1", "rndis0", "usb0", "ncm0"}
	}
	for _, bin := range []string{"/system/bin/iptables", "/system/bin/ip6tables"} {
		t := &Ipt{Bin: bin}
		for _, i := range ifaces {
			if i == "" {
				continue
			}
			t.Quiet("-t", "mangle", "-D", "PREROUTING", "-i", i, "-j", ChainMain)
			t.Quiet("-t", "nat", "-D", "PREROUTING", "-i", i, "-j", ChainDNS)
		}
		t.Quiet("-t", "mangle", "-F", ChainMain)
		t.Quiet("-t", "mangle", "-X", ChainMain)
		t.Quiet("-t", "nat", "-F", ChainDNS)
		t.Quiet("-t", "nat", "-X", ChainDNS)
	}
}

// TeardownRouting removes the policy routing
func TeardownRouting() {
	// Older versions used table 100: delete only the rules and routes we added, don't flush the whole table
	sys.Run("/system/bin/ip", "rule", "del", "fwmark", fwmark, "table", "100")
	sys.Run("/system/bin/ip", "route", "del", "local", "default", "dev", "lo", "table", "100")
	sys.Run("/system/bin/ip", "rule", "del", "fwmark", fwmark, "table", routeTab)
	sys.Run("/system/bin/ip", "route", "flush", "table", routeTab)
	sys.Run("/system/bin/ip", "-6", "rule", "del", "fwmark", fwmark, "table", routeTab)
	sys.Run("/system/bin/ip", "-6", "route", "flush", "table", routeTab)
}

// RulesPresent checks whether the main mangle chain is hooked in
func RulesPresent() bool {
	out, err := exec.Command("/system/bin/iptables", "-t", "mangle", "-S", "PREROUTING").CombinedOutput()
	if err != nil {
		return false
	}
	return strings.Contains(string(out), ChainMain)
}
