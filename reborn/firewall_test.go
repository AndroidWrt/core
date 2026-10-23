package main

import (
	"strings"
	"testing"
)

func build(c FirewallConfig, v6 bool) []string {
	t := &ipt{dry: []string{}}
	fwBuild(t, c, "_A", []string{"swlan0"}, []string{"wlan0"}, v6)
	return t.dry
}

func has(rules []string, want string) bool {
	for _, r := range rules {
		if r == want {
			return true
		}
	}
	return false
}

func TestFirewallDefaults(t *testing.T) {
	c := defaultFirewall()
	v4, v6 := build(c, false), build(c, true)
	mustV4 := []string{
		"-A AWRT_INPUT_A -i lo -j RETURN",
		"-A AWRT_INPUT_A -m conntrack --ctstate RELATED,ESTABLISHED -j RETURN",
		"-A AWRT_INPUT_A -i swlan0 -j AWRT_LAN_A",
		"-A AWRT_INPUT_A -i wlan0 -j AWRT_WAN_A",
		"-A AWRT_WAN_A -p tcp --syn -j AWRT_SYN_A",
		"-A AWRT_WAN_A -p udp --dport 68 -j RETURN",
		"-A AWRT_WAN_A -p icmp --icmp-type echo-request -j RETURN",
		"-A AWRT_WAN_A -p 2 -j RETURN",
		"-A AWRT_WAN_A -p tcp -j REJECT --reject-with tcp-reset",
		"-A AWRT_WAN_A -j REJECT",
	}
	for _, w := range mustV4 {
		if !has(v4, w) {
			t.Errorf("v4 missing %q", w)
		}
	}
	mustV6 := []string{
		"-A AWRT_WAN_A -p udp --dport 546 -j RETURN",
		"-A AWRT_WAN_A -s fe80::/10 -p icmpv6 --icmpv6-type 130/0 -j RETURN",
		"-A AWRT_WAN_A -p icmpv6 --icmpv6-type router-advertisement -m limit --limit 1000/sec -j RETURN",
		"-A AWRT_WAN_A -j REJECT",
	}
	for _, w := range mustV6 {
		if !has(v6, w) {
			t.Errorf("v6 missing %q", w)
		}
	}
	// Address families must not mix: no icmpv6 / DHCPv6 in v4, no DHCPv4 / IGMP in v6
	for _, r := range v4 {
		if strings.Contains(r, "icmpv6") || strings.Contains(r, "--dport 546") || strings.Contains(r, "fe80::") {
			t.Errorf("v4 got v6 rule %q", r)
		}
	}
	for _, r := range v6 {
		if strings.Contains(r, "--dport 68 ") || strings.HasSuffix(r, "--dport 68 -j RETURN") || strings.Contains(r, "-p 2 ") {
			t.Errorf("v6 got v4 rule %q", r)
		}
	}
	// The lan zone accepts inbound: there must be no reject / drop
	for _, r := range append(v4, v6...) {
		if strings.HasPrefix(r, "-A AWRT_LAN_A") && (strings.Contains(r, "REJECT") || strings.Contains(r, "-j DROP")) {
			t.Errorf("lan zone should accept, got %q", r)
		}
	}
}

func TestFirewallUserRule(t *testing.T) {
	c := defaultFirewall()
	c.Rules = append(c.Rules, FwRule{Name: "Allow-Panel", Enabled: true, Src: "wan", Proto: []string{"tcp", "udp"}, DestPort: "9000 2000-2010", SrcIP: []string{"10.0.50.0/24", "fd00::/8"}, Target: "ACCEPT"},
		FwRule{Name: "Off", Enabled: false, Src: "wan", Proto: []string{"tcp"}, DestPort: "23", Target: "ACCEPT"})
	v4, v6 := build(c, false), build(c, true)
	for _, w := range []string{
		"-A AWRT_WAN_A -s 10.0.50.0/24 -p tcp --dport 9000 -j RETURN",
		"-A AWRT_WAN_A -s 10.0.50.0/24 -p udp --dport 2000:2010 -j RETURN",
	} {
		if !has(v4, w) {
			t.Errorf("v4 missing %q", w)
		}
	}
	if !has(v6, "-A AWRT_WAN_A -s fd00::/8 -p tcp --dport 9000 -j RETURN") {
		t.Errorf("v6 missing panel rule")
	}
	for _, r := range append(v4, v6...) {
		if strings.Contains(r, "--dport 23") {
			t.Errorf("disabled rule was applied: %q", r)
		}
	}
	// User rules must come before the zone policy (REJECT)
	idxRule, idxPolicy := -1, -1
	for i, r := range v4 {
		if r == "-A AWRT_WAN_A -s 10.0.50.0/24 -p tcp --dport 9000 -j RETURN" {
			idxRule = i
		}
		if r == "-A AWRT_WAN_A -j REJECT" {
			idxPolicy = i
		}
	}
	if idxRule < 0 || idxPolicy < 0 || idxRule > idxPolicy {
		t.Errorf("rule order wrong: rule %d policy %d", idxRule, idxPolicy)
	}
}

func TestValidateFirewall(t *testing.T) {
	ok := defaultFirewall()
	if err := validateFirewall(&ok); err != nil {
		t.Fatalf("defaults rejected: %v", err)
	}
	bad := []FwRule{
		{Name: "x; rm -rf /", Src: "wan", Target: "ACCEPT"},
		{Name: "p", Src: "wan", Proto: []string{"tcp"}, DestPort: "22;reboot", Target: "ACCEPT"},
		{Name: "p", Src: "dmz", Target: "ACCEPT"},
		{Name: "p", Src: "wan", Target: "MASQUERADE"},
		{Name: "p", Src: "wan", SrcIP: []string{"--flush"}, Target: "ACCEPT"},
		{Name: "p", Src: "wan", Proto: []string{"icmp"}, ICMPType: []string{"echo-request -j ACCEPT"}, Target: "ACCEPT"},
		{Name: "p", Src: "wan", Limit: "1/sec --foo", Target: "ACCEPT"},
	}
	for _, r := range bad {
		c := defaultFirewall()
		c.Rules = append(c.Rules, r)
		if validateFirewall(&c) == nil {
			t.Errorf("accepted bad rule %+v", r)
		}
	}
}
