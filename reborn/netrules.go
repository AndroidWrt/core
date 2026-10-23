package main

import (
	"fmt"
	"log"
	"net"
	"os/exec"
	"strings"
)

const (
	fwmark    = "0x1"
	routeTab  = "233" // Android's rt_tables already names 100 as ippt (IP passthrough), so avoid it
	chainMain = "REBORN"
	chainDNS  = "REBORN_DNS"
)

func run(name string, args ...string) (string, error) {
	out, err := exec.Command(name, args...).CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

// iptables / ip6tables executor; failures are recorded but don't abort (if a module is missing, apply as many of the remaining rules as possible)
type ipt struct {
	bin  string
	errs []string
	dry  []string // when non-nil, only record instead of executing (for unit tests)
}

// -w: wait for the xtables lock. Android's netd changes rules often, and without waiting commands simply fail
func (t *ipt) do(args ...string) error {
	if t.dry != nil {
		t.dry = append(t.dry, strings.Join(args, " "))
		return nil
	}
	out, err := run(t.bin, append([]string{"-w"}, args...)...)
	if err != nil {
		t.errs = append(t.errs, fmt.Sprintf("%s %s: %s", t.bin, strings.Join(args, " "), out))
	}
	return err
}

func (t *ipt) quiet(args ...string) {
	if t.dry == nil {
		run(t.bin, append([]string{"-w"}, args...)...)
	}
}

// detectAPInterface returns the hotspot AP interface name; detects it automatically when auto
func detectAPInterface(pref string) string {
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

func apSubnet(iface string) string {
	in, err := net.InterfaceByName(iface)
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

// portRules applies one rule per port / port range.
// No -m multiport: some Android kernels lack xt_multiport (on the SCR01 iptables reports Couldn't find match `multiport')
func (t *ipt) portRules(proto string, ports []string, target ...string) {
	for _, p := range ports {
		t.do(append([]string{"-t", "mangle", "-A", chainMain, "-p", proto, "--dport", p}, target...)...)
	}
}

var macRe = strings.NewReplacer("-", ":")

func isMAC(s string) bool {
	_, err := net.ParseMAC(macRe.Replace(s))
	return err == nil
}

// buildChain builds the REBORN chain for one protocol family (ip6tables for v6)
func buildChain(t *ipt, c *Config, ap string, v6 bool) {
	f := c.Forwarding
	t.quiet("-t", "mangle", "-N", chainMain)
	t.quiet("-t", "mangle", "-F", chainMain)

	// Replies of connections opened from outside (port forwards to a hotspot client) go back out the way they came in;
	// TPROXY would hand them to xray, which has no socket for them
	t.do("-t", "mangle", "-A", chainMain, "-m", "conntrack", "--ctdir", "REPLY", "-j", "RETURN")

	// Let LAN / reserved addresses through
	lan := c.Rules.LanIPv4
	if v6 {
		lan = c.Rules.LanIPv6
	}
	for _, n := range cleanLines(lan) {
		t.do("-t", "mangle", "-A", chainMain, "-d", n, "-j", "RETURN")
	}
	if !v6 {
		if sub := apSubnet(ap); sub != "" {
			t.do("-t", "mangle", "-A", chainMain, "-d", sub, "-j", "RETURN")
		}
	}
	t.do("-t", "mangle", "-A", chainMain, "-m", "mark", "--mark", "255", "-j", "RETURN")

	// Access control: clients that are not proxied
	for _, a := range c.ACL {
		if !a.Enabled || a.Mode != "direct" {
			continue
		}
		for _, s := range a.Sources {
			s = strings.TrimSpace(s)
			switch {
			case isMAC(s):
				t.do("-t", "mangle", "-A", chainMain, "-m", "mac", "--mac-source", macRe.Replace(s), "-j", "RETURN")
			case v6 == strings.Contains(s, ":"):
				t.do("-t", "mangle", "-A", chainMain, "-s", s, "-j", "RETURN")
			}
		}
	}

	// Drop ports (e.g. UDP 443 blocks QUIC so browsers fall back to TCP, which can be proxied)
	t.portRules("tcp", parsePorts(f.TCPDropPorts), "-j", "DROP")
	if c.Proxy.UDPNode != TargetClose {
		t.portRules("udp", parsePorts(f.UDPDropPorts), "-j", "DROP")
	}
	// Ports not proxied
	t.portRules("tcp", parsePorts(f.TCPNoRedirPorts), "-j", "RETURN")
	t.portRules("udp", parsePorts(f.UDPNoRedirPorts), "-j", "RETURN")

	tp := []string{"-j", "TPROXY", "--on-port", itoa(c.TproxyPort), "--tproxy-mark", fwmark}
	redir := func(proto string, ports []string) {
		if len(ports) == 0 {
			return
		}
		if isAllPorts(ports) {
			t.do(append([]string{"-t", "mangle", "-A", chainMain, "-p", proto}, tp...)...)
			return
		}
		t.portRules(proto, ports, tp...)
	}
	redir("tcp", parsePorts(f.TCPRedirPorts))
	if c.Proxy.UDPNode != TargetClose {
		redir("udp", parsePorts(f.UDPRedirPorts))
	}
}

// applyTproxy applies the transparent proxy rules and returns the AP interface
func applyTproxy(c *Config) (string, error) {
	ap := detectAPInterface(c.APInterface)
	clearTproxy(ap)
	run("/system/bin/sysctl", "-w", "net.ipv4.ip_forward=1")

	// Policy routing: packets marked by TPROXY are routed back to the local host
	run("/system/bin/ip", "rule", "del", "fwmark", fwmark, "table", routeTab)
	if out, err := run("/system/bin/ip", "rule", "add", "fwmark", fwmark, "table", routeTab); err != nil {
		return ap, fmt.Errorf("ip rule add: %v %s", err, out)
	}
	run("/system/bin/ip", "route", "del", "local", "default", "dev", "lo", "table", routeTab)
	if out, err := run("/system/bin/ip", "route", "add", "local", "default", "dev", "lo", "table", routeTab); err != nil {
		return ap, fmt.Errorf("ip route add: %v %s", err, out)
	}

	if !c.Proxy.ClientProxy {
		return ap, nil // client proxy is off: don't intercept hotspot traffic
	}

	v4 := &ipt{bin: "/system/bin/iptables"}
	buildChain(v4, c, ap, false)
	if err := v4.do("-t", "mangle", "-A", "PREROUTING", "-i", ap, "-j", chainMain); err != nil {
		return ap, fmt.Errorf("iptables PREROUTING hook: %s", strings.Join(v4.errs, "; "))
	}

	if c.Forwarding.IPv6TProxy {
		run("/system/bin/ip", "-6", "rule", "del", "fwmark", fwmark, "table", routeTab)
		run("/system/bin/ip", "-6", "rule", "add", "fwmark", fwmark, "table", routeTab)
		run("/system/bin/ip", "-6", "route", "add", "local", "::/0", "dev", "lo", "table", routeTab)
		v6 := &ipt{bin: "/system/bin/ip6tables"}
		buildChain(v6, c, ap, true)
		v6.do("-t", "mangle", "-A", "PREROUTING", "-i", ap, "-j", chainMain)
		v4.errs = append(v4.errs, v6.errs...)
	}

	// DNS redirect: port 53 of hotspot clients → smartdns
	if c.Proxy.DNSRedirect {
		v4.quiet("-t", "nat", "-N", chainDNS)
		v4.quiet("-t", "nat", "-F", chainDNS)
		v4.do("-t", "nat", "-A", chainDNS, "-p", "udp", "--dport", "53", "-j", "REDIRECT", "--to-ports", itoa(c.DNS.ListenPort))
		v4.do("-t", "nat", "-A", chainDNS, "-p", "tcp", "--dport", "53", "-j", "REDIRECT", "--to-ports", itoa(c.DNS.ListenPort))
		v4.do("-t", "nat", "-A", "PREROUTING", "-i", ap, "-j", chainDNS)
	}
	for _, e := range v4.errs {
		log.Printf("netrules: %s", e)
	}
	return ap, nil
}

// clearTproxy clears the rules (tries all known hotspot interfaces when ap is empty)
func clearTproxy(ap string) {
	ifaces := []string{ap}
	if ap == "" {
		ifaces = []string{"swlan0", "ap0", "wlan1", "rndis0", "usb0", "ncm0"}
	}
	for _, bin := range []string{"/system/bin/iptables", "/system/bin/ip6tables"} {
		t := &ipt{bin: bin}
		for _, i := range ifaces {
			if i == "" {
				continue
			}
			t.quiet("-t", "mangle", "-D", "PREROUTING", "-i", i, "-j", chainMain)
			t.quiet("-t", "nat", "-D", "PREROUTING", "-i", i, "-j", chainDNS)
		}
		t.quiet("-t", "mangle", "-F", chainMain)
		t.quiet("-t", "mangle", "-X", chainMain)
		t.quiet("-t", "nat", "-F", chainDNS)
		t.quiet("-t", "nat", "-X", chainDNS)
	}
}

// teardownRouting removes the policy routing
func teardownRouting() {
	// Older versions used table 100: delete only the rules and routes we added, don't flush the whole table
	run("/system/bin/ip", "rule", "del", "fwmark", fwmark, "table", "100")
	run("/system/bin/ip", "route", "del", "local", "default", "dev", "lo", "table", "100")
	run("/system/bin/ip", "rule", "del", "fwmark", fwmark, "table", routeTab)
	run("/system/bin/ip", "route", "flush", "table", routeTab)
	run("/system/bin/ip", "-6", "rule", "del", "fwmark", fwmark, "table", routeTab)
	run("/system/bin/ip", "-6", "route", "flush", "table", routeTab)
}

func itoa(i int) string { return fmt.Sprintf("%d", i) }
