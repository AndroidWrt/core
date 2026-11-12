// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).

package firewall

import (
	"strings"
	"testing"

	"github.com/AndroidWrt/core/reborn/internal/config"
)

func buildDNAT(c config.FirewallConfig, wan []string, targets map[string]string) ([]string, bool) {
	t := &Ipt{Dry: []string{}}
	built := BuildDNAT(t, c, "_A", wan, targets, false)
	return t.Dry, built
}

func TestPortForwardRules(t *testing.T) {
	c := config.DefaultFirewall()
	c.Redirects = []config.FwRedirect{
		{ID: "web", Name: "Web", Enabled: true, Proto: []string{"tcp"}, SrcDPort: "8080", DestIP: "192.168.43.10", DestPort: "80"},
		{ID: "game", Name: "Game", Enabled: true, Proto: []string{"tcp", "udp"}, SrcDPort: "27015-27030", DestIP: "192.168.43.11",
			SrcIP: []string{"203.0.113.0/24"}},
		{ID: "off", Name: "Off", Enabled: false, Proto: []string{"tcp"}, SrcDPort: "2222", DestIP: "192.168.43.12", DestPort: "22"},
	}
	targets := RedirectTargets(c.Redirects, nil)
	rules, built := buildDNAT(c, []string{"wlan0", "rmnet_data0"}, targets)
	if !built {
		t.Fatal("nothing built")
	}
	for _, w := range []string{
		"-t nat -A AWRT_PRE_A -i wlan0 -j AWRT_DNAT_A",
		"-t nat -A AWRT_PRE_A -i rmnet_data0 -j AWRT_DNAT_A",
		"-A AWRT_FWD_A -i wlan0 -m conntrack --ctstate DNAT -j ACCEPT",
		"-t nat -A AWRT_DNAT_A -p tcp --dport 8080 -j DNAT --to-destination 192.168.43.10:80",
		// No internal port: the external port is kept, ranges map one to one
		"-t nat -A AWRT_DNAT_A -s 203.0.113.0/24 -p tcp --dport 27015:27030 -j DNAT --to-destination 192.168.43.11",
		"-t nat -A AWRT_DNAT_A -s 203.0.113.0/24 -p udp --dport 27015:27030 -j DNAT --to-destination 192.168.43.11",
	} {
		if !has(rules, w) {
			t.Errorf("missing %q", w)
		}
	}
	for _, r := range rules {
		if strings.Contains(r, "2222") || strings.Contains(r, "192.168.43.12") {
			t.Errorf("disabled forward was applied: %q", r)
		}
		// Only traffic arriving from wan is forwarded: no DNAT rule may sit directly in the PREROUTING dispatch chain
		if strings.HasPrefix(r, "-t nat -A AWRT_PRE_A") && !strings.Contains(r, "-j AWRT_DNAT_A") {
			t.Errorf("unexpected rule in dispatch chain: %q", r)
		}
	}
}

func TestPortForwardNothingToDo(t *testing.T) {
	c := config.DefaultFirewall()
	c.Redirects = []config.FwRedirect{{ID: "a", Name: "A", Enabled: true, Proto: []string{"tcp"}, SrcDPort: "80", DestMAC: "aa:bb:cc:dd:ee:ff"}}
	// The followed client is not around and there is no last known address: no chains, no hooks
	if rules, built := buildDNAT(c, []string{"wlan0"}, RedirectTargets(c.Redirects, map[string]string{})); built || len(rules) > 0 {
		t.Errorf("built %v for an absent client", rules)
	}
	// No wan device (offline): nothing to forward from
	c.Redirects[0].DestIP = "192.168.43.10"
	if rules, built := buildDNAT(c, nil, RedirectTargets(c.Redirects, nil)); built || len(rules) > 0 {
		t.Errorf("built %v without a wan device", rules)
	}
}

func TestPortForwardFollowsMAC(t *testing.T) {
	rs := []config.FwRedirect{
		{ID: "a", Enabled: true, DestMAC: "AA-BB-CC-DD-EE-FF", DestIP: "192.168.43.10"},
		{ID: "b", Enabled: true, DestMAC: "11:22:33:44:55:66", DestIP: "192.168.43.20"},
		{ID: "c", Enabled: true, DestIP: "192.168.43.30"},
	}
	got := RedirectTargets(rs, map[string]string{"aa:bb:cc:dd:ee:ff": "192.168.43.77"})
	want := map[string]string{"a": "192.168.43.77", "b": "192.168.43.20", "c": "192.168.43.30"}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("target %s = %q, want %q", k, got[k], v)
		}
	}
}

func TestParseNeigh(t *testing.T) {
	out := `192.168.43.5 lladdr aa:bb:cc:dd:ee:01 STALE
192.168.43.6 lladdr AA:BB:CC:DD:EE:01 REACHABLE
192.168.43.7 lladdr aa:bb:cc:dd:ee:02 FAILED
192.168.43.8 INCOMPLETE
fe80::1 lladdr aa:bb:cc:dd:ee:03 REACHABLE`
	m := ParseNeigh(out)
	if e := m["aa:bb:cc:dd:ee:01"]; e.ip != "192.168.43.6" || !e.reachable {
		t.Errorf("client that moved: got %+v, want the reachable address", e)
	}
	if _, ok := m["aa:bb:cc:dd:ee:02"]; ok {
		t.Error("FAILED neighbor was kept")
	}
	if _, ok := m["aa:bb:cc:dd:ee:03"]; ok {
		t.Error("IPv6 neighbor was kept")
	}
}

func TestValidateRedirect(t *testing.T) {
	good := config.FwRedirect{Name: "Web", Proto: []string{"tcp", "udp"}, SrcDPort: "8000-8100", DestIP: "192.168.43.10", DestPort: "8000-8100"}
	if err := ValidateRedirect(good); err != nil {
		t.Fatalf("rejected good forward: %v", err)
	}
	for _, r := range []config.FwRedirect{
		{Name: "x; reboot", Proto: []string{"tcp"}, SrcDPort: "80", DestIP: "192.168.43.10"},
		{Name: "p", Proto: []string{"icmp"}, SrcDPort: "80", DestIP: "192.168.43.10"},
		{Name: "p", Proto: []string{}, SrcDPort: "80", DestIP: "192.168.43.10"},
		{Name: "p", Proto: []string{"tcp"}, SrcDPort: "", DestIP: "192.168.43.10"},
		{Name: "p", Proto: []string{"tcp"}, SrcDPort: "70000", DestIP: "192.168.43.10"},
		{Name: "p", Proto: []string{"tcp"}, SrcDPort: "90-80", DestIP: "192.168.43.10"},
		{Name: "p", Proto: []string{"tcp"}, SrcDPort: "80 -j ACCEPT", DestIP: "192.168.43.10"},
		{Name: "p", Proto: []string{"tcp"}, SrcDPort: "8000-8100", DestIP: "192.168.43.10", DestPort: "9000-9100"},
		{Name: "p", Proto: []string{"tcp"}, SrcDPort: "80", DestIP: "192.168.43.10 --to-destination 1.2.3.4"},
		{Name: "p", Proto: []string{"tcp"}, SrcDPort: "80", DestIP: "fd00::10"},
		{Name: "p", Proto: []string{"tcp"}, SrcDPort: "80", DestIP: "192.168.43.0/24"},
		{Name: "p", Proto: []string{"tcp"}, SrcDPort: "80"},
		{Name: "p", Proto: []string{"tcp"}, SrcDPort: "80", DestMAC: "aa:bb:cc:dd:ee"},
		{Name: "p", Proto: []string{"tcp"}, SrcDPort: "80", DestIP: "192.168.43.10", SrcIP: []string{"--flush"}},
		{Name: "p", Proto: []string{"tcp"}, SrcDPort: "80", DestIP: "192.168.43.10", SrcIP: []string{"2001:db8::/32"}},
	} {
		if ValidateRedirect(r) == nil {
			t.Errorf("accepted bad forward %+v", r)
		}
	}
	// A single internal port for an external range is fine (everything goes to one port)
	if err := ValidateRedirect(config.FwRedirect{Name: "p", Proto: []string{"udp"}, SrcDPort: "5000-5010", DestMAC: "aa:bb:cc:dd:ee:ff", DestPort: "5000"}); err != nil {
		t.Errorf("rejected range to single port: %v", err)
	}
	c := config.DefaultFirewall()
	c.Redirects = []config.FwRedirect{good}
	if err := Validate(&c); err != nil {
		t.Errorf("Validate: %v", err)
	}
}

// With transparent proxy on, the replies of a forwarded connection must not be pulled into xray
func TestTproxySkipsReplies(t *testing.T) {
	c := config.DefaultConfig()
	config.MigrateProxy(c)
	tp := &Ipt{Dry: []string{}}
	BuildChain(tp, c, "swlan0", false)
	first := ""
	for _, r := range tp.Dry {
		if strings.Contains(r, " -A ") {
			first = r
			break
		}
	}
	if first != "-t mangle -A REBORN -m conntrack --ctdir REPLY -j RETURN" {
		t.Errorf("first REBORN rule = %q", first)
	}
}
