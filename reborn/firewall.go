package main

import (
	"encoding/json"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"
)

// Firewall (mirrors OpenWrt /etc/config/firewall and LuCI "Network → Firewall").
// Traffic rules only handle traffic "entering the device"; forwarding and NAT stay with Android tethering (tetherctrl),
// except for port forwards (portfwd.go), which add their DNAT and the matching forward accept.
//
// Zones:
//   lan = hotspot (AP), USB tethering
//   wan = interfaces of Android's current default network + Wi-Fi client + Ethernet (Type-C WAN) + PPPoE
// Interfaces in no zone (IMS, ePDG and other non-default cellular networks) are not filtered, so SMS / VoLTE are not broken.

type FwZone struct {
	Name  string `json:"name"`  // lan | wan
	Input string `json:"input"` // ACCEPT | REJECT | DROP
}

type FwRule struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Enabled  bool     `json:"enabled"`
	Src      string   `json:"src"`      // lan | wan
	Family   string   `json:"family"`   // empty = IPv4 and IPv6; ipv4 | ipv6
	Proto    []string `json:"proto"`    // tcp udp icmp igmp esp …; empty = any
	SrcIP    []string `json:"srcIp"`    // source addresses / subnets
	DestPort string   `json:"destPort"` // 22 / 1000-2000, separate multiple with spaces or commas
	ICMPType []string `json:"icmpType"` // icmp only
	Limit    string   `json:"limit"`    // e.g. 1000/sec
	Target   string   `json:"target"`   // ACCEPT | REJECT | DROP
}

type FirewallConfig struct {
	SynFlood    bool         `json:"synFlood"`
	DropInvalid bool         `json:"dropInvalid"`
	Zones       []FwZone     `json:"zones"`
	Rules       []FwRule     `json:"rules"`
	Redirects   []FwRedirect `json:"redirects"` // port forwards
}

// defaultFirewall matches the OpenWrt factory config (keeping only the default rules that apply to inbound traffic)
func defaultFirewall() FirewallConfig {
	return FirewallConfig{
		SynFlood: true,
		Zones:    []FwZone{{Name: "lan", Input: "ACCEPT"}, {Name: "wan", Input: "REJECT"}},
		Rules: []FwRule{
			{ID: "dhcp-renew", Name: "Allow-DHCP-Renew", Enabled: true, Src: "wan", Family: "ipv4", Proto: []string{"udp"}, DestPort: "68", Target: "ACCEPT"},
			{ID: "ping", Name: "Allow-Ping", Enabled: true, Src: "wan", Family: "ipv4", Proto: []string{"icmp"}, ICMPType: []string{"echo-request"}, Target: "ACCEPT"},
			{ID: "igmp", Name: "Allow-IGMP", Enabled: true, Src: "wan", Family: "ipv4", Proto: []string{"igmp"}, Target: "ACCEPT"},
			{ID: "dhcpv6", Name: "Allow-DHCPv6", Enabled: true, Src: "wan", Family: "ipv6", Proto: []string{"udp"}, DestPort: "546", Target: "ACCEPT"},
			{ID: "mld", Name: "Allow-MLD", Enabled: true, Src: "wan", Family: "ipv6", Proto: []string{"icmp"}, SrcIP: []string{"fe80::/10"},
				ICMPType: []string{"130/0", "131/0", "132/0", "143/0"}, Target: "ACCEPT"},
			{ID: "icmpv6-input", Name: "Allow-ICMPv6-Input", Enabled: true, Src: "wan", Family: "ipv6", Proto: []string{"icmp"},
				ICMPType: []string{"echo-request", "echo-reply", "destination-unreachable", "packet-too-big", "time-exceeded", "bad-header",
					"unknown-header-type", "router-solicitation", "neighbour-solicitation", "router-advertisement", "neighbour-advertisement"},
				Limit: "1000/sec", Target: "ACCEPT"},
		},
	}
}

// ---- Zones ----

// defaultNetIfaces reads Android's default network: the X in "fwmark 0x0/0xffff … lookup X" from ip rule is the default network's routing table (named after the interface)
func defaultNetIfaces() []string {
	out, _ := run("/system/bin/ip", "rule")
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

// fwZoneDevices computes the devices currently in each zone (enabled interfaces only)
func fwZoneDevices() (lan, wan []string) {
	def := map[string]bool{}
	for _, n := range defaultNetIfaces() {
		def[n] = true
	}
	ifaces, _ := net.Interfaces()
	for _, in := range ifaces {
		if in.Flags&net.FlagUp == 0 || in.Name == "lo" {
			continue
		}
		switch ifaceType(in.Name) {
		case "ap", "usb":
			lan = append(lan, in.Name)
			continue
		case "wifi":
			if strings.HasPrefix(in.Name, "wlan") {
				wan = append(wan, in.Name)
				continue
			}
		case "ethernet":
			wan = append(wan, in.Name)
			continue
		}
		if def[in.Name] || strings.HasPrefix(in.Name, "ppp") {
			wan = append(wan, in.Name)
		}
	}
	return
}

// zoneOf returns the interface's zone: lan / wan / empty
func zoneOf(name string) string {
	lan, wan := fwZoneDevices()
	for _, n := range lan {
		if n == name {
			return "lan"
		}
	}
	for _, n := range wan {
		if n == name {
			return "wan"
		}
	}
	return ""
}

// ---- Apply ----

var fw struct {
	sync.Mutex
	sig     string // signature of the applied state (config + zone devices + port forward targets); no rebuild if unchanged
	gen     string // suffix of the currently active chains, _A / _B
	errs    []string
	targets map[string]string // port forward id → internal address it currently points to
}

const fwTop = "AWRT_INPUT"

func fwChain(gen, part string) string { return "AWRT_" + part + gen }

var protoNum = map[string]string{"igmp": "2", "gre": "47", "esp": "50", "ah": "51", "sctp": "132"}

func splitPorts(s string) []string {
	var out []string
	for _, p := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' }) {
		out = append(out, strings.ReplaceAll(p, "-", ":"))
	}
	return out
}

func isV6(s string) bool { return strings.Contains(s, ":") }

// fwRule expands a traffic rule into iptables rules (no multiport; ports are expanded one by one)
func (t *ipt) fwRule(chain string, r FwRule, v6 bool) {
	if (r.Family == "ipv4" && v6) || (r.Family == "ipv6" && !v6) {
		return
	}
	srcs := []string{""}
	if len(r.SrcIP) > 0 {
		srcs = nil
		for _, s := range r.SrcIP {
			if isV6(s) == v6 {
				srcs = append(srcs, s)
			}
		}
		if len(srcs) == 0 {
			return // all source addresses belong to the other address family
		}
	}
	target := []string{"-j", "RETURN"}
	switch r.Target {
	case "DROP":
		target = []string{"-j", "DROP"}
	case "REJECT":
		target = []string{"-j", "REJECT"}
	}
	protos := r.Proto
	if len(protos) == 0 {
		protos = []string{""}
	}
	for _, src := range srcs {
		for _, p := range protos {
			base := []string{"-A", chain}
			if src != "" {
				base = append(base, "-s", src)
			}
			var variants [][]string
			switch p {
			case "", "all", "any":
				variants = [][]string{{}}
			case "tcp", "udp":
				base = append(base, "-p", p)
				ports := splitPorts(r.DestPort)
				if len(ports) == 0 {
					variants = [][]string{{}}
				}
				for _, port := range ports {
					variants = append(variants, []string{"--dport", port})
				}
			case "icmp":
				opt := "--icmp-type"
				if v6 {
					base, opt = append(base, "-p", "icmpv6"), "--icmpv6-type"
				} else {
					base = append(base, "-p", "icmp")
				}
				if len(r.ICMPType) == 0 {
					variants = [][]string{{}}
				}
				for _, ty := range r.ICMPType {
					variants = append(variants, []string{opt, ty})
				}
			default:
				num := protoNum[p]
				if num == "" {
					num = p
				}
				if v6 && p == "igmp" {
					continue
				}
				base = append(base, "-p", num)
				variants = [][]string{{}}
			}
			for _, v := range variants {
				args := append(append([]string{}, base...), v...)
				if r.Limit != "" {
					args = append(args, "-m", "limit", "--limit", r.Limit)
				}
				if r.Target == "REJECT" && p == "tcp" {
					args = append(args, "-j", "REJECT", "--reject-with", "tcp-reset")
				} else {
					args = append(args, target...)
				}
				t.do(args...)
			}
		}
	}
}

func (t *ipt) fwPolicy(chain, policy string) {
	switch policy {
	case "DROP":
		t.do("-A", chain, "-j", "DROP")
	case "REJECT":
		t.do("-A", chain, "-p", "tcp", "-j", "REJECT", "--reject-with", "tcp-reset")
		t.do("-A", chain, "-j", "REJECT")
	}
	// ACCEPT: add nothing and return to INPUT to continue through Android's own chains
}

// fwBuild builds the full rule set in new chains with suffix gen
func fwBuild(t *ipt, c FirewallConfig, gen string, lan, wan []string, v6 bool) {
	top, syn := fwChain(gen, "INPUT"), fwChain(gen, "SYN")
	zoneDevs := map[string][]string{"lan": lan, "wan": wan}
	for _, ch := range []string{top, syn, fwChain(gen, "LAN"), fwChain(gen, "WAN")} {
		t.quiet("-N", ch)
		t.quiet("-F", ch)
	}
	t.do("-A", syn, "-m", "limit", "--limit", "25/second", "--limit-burst", "50", "-j", "RETURN")
	t.do("-A", syn, "-j", "DROP")

	t.do("-A", top, "-i", "lo", "-j", "RETURN")
	t.do("-A", top, "-m", "conntrack", "--ctstate", "RELATED,ESTABLISHED", "-j", "RETURN")
	for _, z := range c.Zones {
		zc := fwChain(gen, strings.ToUpper(z.Name))
		for _, dev := range zoneDevs[z.Name] {
			t.do("-A", top, "-i", dev, "-j", zc)
		}
		if c.DropInvalid {
			t.do("-A", zc, "-m", "conntrack", "--ctstate", "INVALID", "-j", "DROP")
		}
		if c.SynFlood {
			t.do("-A", zc, "-p", "tcp", "--syn", "-j", syn)
		}
		for _, r := range c.Rules {
			if r.Enabled && r.Src == z.Name {
				t.fwRule(zc, r, v6)
			}
		}
		t.fwPolicy(zc, z.Input)
	}
}

// fwActiveGen finds the chain set hooked into INPUT, including one left behind by a previous rebornd,
// so the first apply after a restart builds the other set instead of flushing the live one
func fwActiveGen() string {
	out, _ := run("/system/bin/iptables", "-w", "-S", "INPUT")
	for _, gen := range []string{"_A", "_B"} {
		if strings.Contains(out, "-j "+fwChain(gen, "INPUT")) {
			return gen
		}
	}
	return ""
}

// unhook removes every jump from a built-in chain to chain (the same jump may have been added more than once)
func (t *ipt) unhook(table, from, chain string) {
	if t.dry != nil {
		return
	}
	for i := 0; i < 5; i++ {
		if _, err := run(t.bin, "-w", "-t", table, "-D", from, "-j", chain); err != nil {
			return
		}
	}
}

// fwTeardown unhooks and deletes the chain set gen
func fwTeardown(t *ipt, gen string, v6 bool) {
	t.unhook("filter", "INPUT", fwChain(gen, "INPUT"))
	t.unhook("filter", "FORWARD", fwChain(gen, "FWD"))
	parts := []string{"INPUT", "LAN", "WAN", "SYN", "FWD"}
	for _, part := range parts {
		t.quiet("-F", fwChain(gen, part))
	}
	for _, part := range parts {
		t.quiet("-X", fwChain(gen, part))
	}
	if v6 {
		return
	}
	t.unhook("nat", "PREROUTING", fwChain(gen, "PRE"))
	for _, op := range []string{"-F", "-X"} {
		for _, part := range []string{"PRE", "DNAT"} {
			t.quiet("-t", "nat", op, fwChain(gen, part))
		}
	}
}

// fwApply applies the firewall from config; new rules are built in the other chain set before the entry is switched, so there is never an unprotected gap
func fwApply(c *Config, force bool) error {
	if os.Geteuid() != 0 {
		return nil
	}
	lan, wan := fwZoneDevices()
	var neigh map[string]string
	if followsMAC(c.Firewall.Redirects) {
		neigh = lanNeighbors(lan)
	}
	targets := redirectTargets(c.Firewall.Redirects, neigh)
	cb, _ := json.Marshal(c.Firewall)
	tb, _ := json.Marshal(targets)
	sig := fmt.Sprintf("%s|%v|%v|%s", cb, lan, wan, tb)
	fw.Lock()
	defer fw.Unlock()
	if sig == fw.sig && !force {
		return nil
	}
	if fw.gen == "" {
		fw.gen = fwActiveGen()
	}
	gen := "_A"
	if fw.gen == "_A" {
		gen = "_B"
	}
	var errs []string
	for _, v6 := range []bool{false, true} {
		bin := "/system/bin/iptables"
		if v6 {
			bin = "/system/bin/ip6tables"
		}
		t := &ipt{bin: bin}
		fwBuild(t, c.Firewall, gen, lan, wan, v6)
		t.do("-I", "INPUT", "1", "-j", fwChain(gen, "INPUT"))
		if !v6 && fwBuildDNAT(t, c.Firewall, gen, wan, targets) {
			t.do("-I", "FORWARD", "1", "-j", fwChain(gen, "FWD"))
			t.do("-t", "nat", "-I", "PREROUTING", "1", "-j", fwChain(gen, "PRE"))
		}
		// Tear down the other set (and chains left behind by earlier processes)
		for _, old := range []string{"_A", "_B"} {
			if old != gen {
				fwTeardown(t, old, v6)
			}
		}
		errs = append(errs, t.errs...)
	}
	fw.gen, fw.sig, fw.errs, fw.targets = gen, sig, errs, targets
	if len(errs) > 0 {
		log.Printf("firewall: %d rule(s) failed: %s", len(errs), strings.Join(errs, "; "))
		return fmt.Errorf("%s", strings.Join(errs, "; "))
	}
	log.Printf("firewall: applied (lan: %s; wan: %s; port forwards: %d)", strings.Join(lan, ","), strings.Join(wan, ","), len(targets))
	return nil
}

// fwWatch catches up within 5 seconds after the uplink changes (Wi-Fi ↔ cellular, hotspot on/off, Type-C plug/unplug)
// or a client followed by a port forward gets a new address
func fwWatch() {
	for range time.Tick(5 * time.Second) {
		fwApply(getConfig(), false)
	}
}

// ---- Validation ----

var (
	reFwName  = regexp.MustCompile(`^[\w .()+-]{1,64}$`)
	reFwPorts = regexp.MustCompile(`^\d{1,5}([-:]\d{1,5})?([ ,]+\d{1,5}([-:]\d{1,5})?)*$`)
	reFwICMP  = regexp.MustCompile(`^[a-z-]{1,40}$|^\d{1,3}(/\d{1,3})?$`)
	reFwLimit = regexp.MustCompile(`^\d{1,6}/(sec|second|min|minute|hour|day)$`)
	fwProtos  = map[string]bool{"tcp": true, "udp": true, "icmp": true, "igmp": true, "esp": true, "ah": true, "gre": true, "sctp": true, "all": true}
	fwTargets = map[string]bool{"ACCEPT": true, "REJECT": true, "DROP": true}
)

func validateFirewall(c *FirewallConfig) error {
	zones := map[string]bool{}
	for _, z := range c.Zones {
		if (z.Name != "lan" && z.Name != "wan") || !fwTargets[z.Input] || zones[z.Name] {
			return fmt.Errorf("zone %q", z.Name)
		}
		zones[z.Name] = true
	}
	for _, r := range c.Rules {
		if !reFwName.MatchString(r.Name) || !zones[r.Src] || !fwTargets[r.Target] ||
			(r.Family != "" && r.Family != "ipv4" && r.Family != "ipv6") {
			return fmt.Errorf("rule %q", r.Name)
		}
		for _, p := range r.Proto {
			if !fwProtos[p] {
				return fmt.Errorf("rule %q: protocol %q", r.Name, p)
			}
		}
		if r.DestPort != "" && !reFwPorts.MatchString(r.DestPort) {
			return fmt.Errorf("rule %q: port %q", r.Name, r.DestPort)
		}
		for _, s := range r.SrcIP {
			if net.ParseIP(s) == nil {
				if _, _, err := net.ParseCIDR(s); err != nil {
					return fmt.Errorf("rule %q: address %q", r.Name, s)
				}
			}
		}
		for _, ty := range r.ICMPType {
			if !reFwICMP.MatchString(ty) {
				return fmt.Errorf("rule %q: icmp type %q", r.Name, ty)
			}
		}
		if r.Limit != "" && !reFwLimit.MatchString(r.Limit) {
			return fmt.Errorf("rule %q: limit %q", r.Name, r.Limit)
		}
	}
	if len(c.Redirects) > 0 && !zones["wan"] {
		return fmt.Errorf("port forwards need the wan zone")
	}
	for _, r := range c.Redirects {
		if err := validateRedirect(r); err != nil {
			return err
		}
	}
	return nil
}

// ---- HTTP ----

func hFirewall(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost {
		var in FirewallConfig
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			failCode(w, 400, "bad_request", err.Error())
			return
		}
		for i := range in.Rules {
			if in.Rules[i].ID == "" {
				in.Rules[i].ID = newID("r")
			}
		}
		for i := range in.Redirects {
			if in.Redirects[i].ID == "" {
				in.Redirects[i].ID = fmt.Sprintf("%s%d", newID("f"), i)
			}
		}
		if err := validateFirewall(&in); err != nil {
			failErr(w, 400, "bad_request", err)
			return
		}
		c := getConfig()
		c.Firewall = in
		if err := saveConfig(c); err != nil {
			failCode(w, 500, "save_failed", err.Error())
			return
		}
		if err := fwApply(c, true); err != nil {
			failErr(w, 500, "apply_failed", err)
			return
		}
		result(w, "saved_applied", nil)
		return
	}
	lan, wan := fwZoneDevices()
	fw.Lock()
	errs, targets := fw.errs, fw.targets
	fw.Unlock()
	if lan == nil {
		lan = []string{}
	}
	if wan == nil {
		wan = []string{}
	}
	if targets == nil {
		targets = map[string]string{}
	}
	ok(w, map[string]interface{}{"config": getConfig().Firewall, "devices": map[string][]string{"lan": lan, "wan": wan}, "errors": errs,
		"clients": lanClients(lan), "targets": targets})
}
