// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).

package firewall

import (
	"encoding/json"
	"fmt"
	"log"
	"net"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/AndroidWrt/core/reborn/internal/config"
	"github.com/AndroidWrt/core/reborn/internal/httpx"
	"github.com/AndroidWrt/core/reborn/internal/netutil"
	"github.com/AndroidWrt/core/reborn/internal/sys"
)

// Firewall ("Network → Firewall"): zones, inbound traffic rules, and SYN-flood protection, matching OpenWrt's defaults.
// Rules live in our own chains (AWRT_*) and are hooked at the top of INPUT; Android's netd chains remain intact downstream.
//
// Zone membership (computed from the live interfaces each time):
//   lan = hotspot (AP), USB tethering
//   wan = interfaces of Android's current default network + Wi-Fi client + Ethernet (Type-C WAN) + PPPoE
// Interfaces in no zone (IMS, ePDG and other non-default cellular networks) are not filtered, so SMS / VoLTE are not broken.

var (
	// EthPortZone is wired by internal/network to classify built-in Ethernet ports ("lan" vs "wan").
	EthPortZone = func(string) string { return "wan" }
	// UPnPActive is wired by internal/services to report whether UPnP/NAT-PMP DNAT chaining is needed.
	UPnPActive = func(*config.Config) bool { return false }
)

// ZoneDevices computes the devices currently in each zone (enabled interfaces only)
func ZoneDevices() (lan, wan []string) {
	def := map[string]bool{}
	for _, n := range netutil.DefaultNetIfaces() {
		def[n] = true
	}
	ifaces, _ := net.Interfaces()
	for _, in := range ifaces {
		if in.Flags&net.FlagUp == 0 || in.Name == "lo" {
			continue
		}
		switch netutil.IfaceType(in.Name) {
		case "ap", "usb":
			lan = append(lan, in.Name)
			continue
		case "wifi":
			if strings.HasPrefix(in.Name, "wlan") {
				wan = append(wan, in.Name)
				continue
			}
		case "ethernet":
			// The built-in port in LAN mode serves its clients (DHCP, DNS, the panel); every other one is an uplink
			if EthPortZone(in.Name) == "lan" {
				lan = append(lan, in.Name)
			} else {
				wan = append(wan, in.Name)
			}
			continue
		}
		if def[in.Name] || strings.HasPrefix(in.Name, "ppp") {
			wan = append(wan, in.Name)
		}
	}
	return
}

// ZoneOf returns the interface's zone: lan / wan / empty
func ZoneOf(name string) string {
	lan, wan := ZoneDevices()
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
func (t *Ipt) fwRule(chain string, r config.FwRule, v6 bool) {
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
				t.Do(args...)
			}
		}
	}
}

func (t *Ipt) fwPolicy(chain, policy string) {
	switch policy {
	case "DROP":
		t.Do("-A", chain, "-j", "DROP")
	case "REJECT":
		t.Do("-A", chain, "-p", "tcp", "-j", "REJECT", "--reject-with", "tcp-reset")
		t.Do("-A", chain, "-j", "REJECT")
	}
	// ACCEPT: add nothing and return to INPUT to continue through Android's own chains
}

// Build constructs the full rule set in new chains with suffix gen
func Build(t *Ipt, c config.FirewallConfig, gen string, lan, wan []string, v6 bool) {
	top, syn := fwChain(gen, "INPUT"), fwChain(gen, "SYN")
	zoneDevs := map[string][]string{"lan": lan, "wan": wan}
	for _, ch := range []string{top, syn, fwChain(gen, "LAN"), fwChain(gen, "WAN")} {
		t.Quiet("-N", ch)
		t.Quiet("-F", ch)
	}
	t.Do("-A", syn, "-m", "limit", "--limit", "25/second", "--limit-burst", "50", "-j", "RETURN")
	t.Do("-A", syn, "-j", "DROP")

	t.Do("-A", top, "-i", "lo", "-j", "RETURN")
	t.Do("-A", top, "-m", "conntrack", "--ctstate", "RELATED,ESTABLISHED", "-j", "RETURN")
	for _, z := range c.Zones {
		zc := fwChain(gen, strings.ToUpper(z.Name))
		for _, dev := range zoneDevs[z.Name] {
			t.Do("-A", top, "-i", dev, "-j", zc)
		}
		if c.DropInvalid {
			t.Do("-A", zc, "-m", "conntrack", "--ctstate", "INVALID", "-j", "DROP")
		}
		if c.SynFlood {
			t.Do("-A", zc, "-p", "tcp", "--syn", "-j", syn)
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
	out, _ := sys.Run("/system/bin/iptables", "-w", "-S", "INPUT")
	for _, gen := range []string{"_A", "_B"} {
		if strings.Contains(out, "-j "+fwChain(gen, "INPUT")) {
			return gen
		}
	}
	return ""
}

// fwTeardown unhooks and deletes the chain set gen
func fwTeardown(t *Ipt, gen string, v6 bool) {
	t.Unhook("filter", "INPUT", fwChain(gen, "INPUT"))
	t.Unhook("filter", "FORWARD", fwChain(gen, "FWD"))
	parts := []string{"INPUT", "LAN", "WAN", "SYN", "FWD"}
	for _, part := range parts {
		t.Quiet("-F", fwChain(gen, part))
	}
	for _, part := range parts {
		t.Quiet("-X", fwChain(gen, part))
	}
	if v6 {
		return
	}
	t.Unhook("nat", "PREROUTING", fwChain(gen, "PRE"))
	for _, op := range []string{"-F", "-X"} {
		for _, part := range []string{"PRE", "DNAT"} {
			t.Quiet("-t", "nat", op, fwChain(gen, part))
		}
	}
}

// Apply applies the firewall from config; new rules are built in the other chain set before the entry is switched, so there is never an unprotected gap
func Apply(c *config.Config, force bool) error {
	if !sys.EuidRoot() {
		return nil
	}
	lan, wan := ZoneDevices()
	var neigh map[string]string
	if FollowsMAC(c.Firewall.Redirects) {
		neigh = LanNeighbors(lan)
	}
	targets := RedirectTargets(c.Firewall.Redirects, neigh)
	cb, _ := json.Marshal(c.Firewall)
	tb, _ := json.Marshal(targets)
	upnpOn := UPnPActive(c)
	sig := fmt.Sprintf("%s|%v|%v|%s|%v", cb, lan, wan, tb, upnpOn)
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
		t := &Ipt{Bin: bin}
		Build(t, c.Firewall, gen, lan, wan, v6)
		t.Do("-I", "INPUT", "1", "-j", fwChain(gen, "INPUT"))
		if !v6 && BuildDNAT(t, c.Firewall, gen, wan, targets, upnpOn) {
			t.Do("-I", "FORWARD", "1", "-j", fwChain(gen, "FWD"))
			t.Do("-t", "nat", "-I", "PREROUTING", "1", "-j", fwChain(gen, "PRE"))
		}
		// Tear down the other set (and chains left behind by earlier processes)
		for _, old := range []string{"_A", "_B"} {
			if old != gen {
				fwTeardown(t, old, v6)
			}
		}
		errs = append(errs, t.Errs...)
	}
	fw.gen, fw.sig, fw.errs, fw.targets = gen, sig, errs, targets
	if len(errs) > 0 {
		log.Printf("firewall: %d rule(s) failed: %s", len(errs), strings.Join(errs, "; "))
		return fmt.Errorf("%s", strings.Join(errs, "; "))
	}
	log.Printf("firewall: applied (lan: %s; wan: %s; port forwards: %d)", strings.Join(lan, ","), strings.Join(wan, ","), len(targets))
	return nil
}

// Watch catches up within 5 seconds after the uplink changes (Wi-Fi ↔ cellular, hotspot on/off, Type-C plug/unplug)
// or a client followed by a port forward gets a new address
func Watch() {
	for range time.Tick(5 * time.Second) {
		Apply(config.Get(), false)
	}
}

// ---- Validation ----

var (
	ReFwName  = regexp.MustCompile(`^[\w .()+-]{1,64}$`)
	reFwPorts = regexp.MustCompile(`^\d{1,5}([-:]\d{1,5})?([ ,]+\d{1,5}([-:]\d{1,5})?)*$`)
	reFwICMP  = regexp.MustCompile(`^[a-z-]{1,40}$|^\d{1,3}(/\d{1,3})?$`)
	reFwLimit = regexp.MustCompile(`^\d{1,6}/(sec|second|min|minute|hour|day)$`)
	fwProtos  = map[string]bool{"tcp": true, "udp": true, "icmp": true, "igmp": true, "esp": true, "ah": true, "gre": true, "sctp": true, "all": true}
	fwTargets = map[string]bool{"ACCEPT": true, "REJECT": true, "DROP": true}
)

func Validate(c *config.FirewallConfig) error {
	zones := map[string]bool{}
	for _, z := range c.Zones {
		if (z.Name != "lan" && z.Name != "wan") || !fwTargets[z.Input] || zones[z.Name] {
			return fmt.Errorf("zone %q", z.Name)
		}
		zones[z.Name] = true
	}
	for _, r := range c.Rules {
		if !ReFwName.MatchString(r.Name) || !zones[r.Src] || !fwTargets[r.Target] ||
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
		if err := ValidateRedirect(r); err != nil {
			return err
		}
	}
	return nil
}

// ---- HTTP ----

func HFirewall(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost {
		var in config.FirewallConfig
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			httpx.FailCode(w, 400, "bad_request", err.Error())
			return
		}
		for i := range in.Rules {
			if in.Rules[i].ID == "" {
				in.Rules[i].ID = sys.NewID("r")
			}
		}
		for i := range in.Redirects {
			if in.Redirects[i].ID == "" {
				in.Redirects[i].ID = fmt.Sprintf("%s%d", sys.NewID("f"), i)
			}
		}
		if err := Validate(&in); err != nil {
			httpx.FailErr(w, 400, "bad_request", err)
			return
		}
		c := config.Get()
		c.Firewall = in
		if err := config.Save(c); err != nil {
			httpx.FailCode(w, 500, "save_failed", err.Error())
			return
		}
		if err := Apply(c, true); err != nil {
			httpx.FailErr(w, 500, "apply_failed", err)
			return
		}
		httpx.Result(w, "saved_applied", nil)
		return
	}
	lan, wan := ZoneDevices()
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
	httpx.OK(w, map[string]interface{}{"config": config.Get().Firewall, "devices": map[string][]string{"lan": lan, "wan": wan}, "errors": errs,
		"clients": LanClients(lan), "targets": targets})
}
