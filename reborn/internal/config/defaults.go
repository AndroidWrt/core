// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).

package config

import "strings"

const commonTCPPorts = "22,25,53,80,143,443,465,587,853,873,993,995,5222,8080,8443,9418"

var InterModes = map[string]bool{"auto": true, "tproxy": true, "vpn": true}

func DefaultFirewall() FirewallConfig {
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

func DefaultUPnP() UPnPConfig {
	return UPnPConfig{
		EnableUPnP: true, EnableNATPMP: true, SecureMode: true, NotifyInterval: 30, Port: 5000,
		Rules: []UPnPRule{
			{Action: "allow", ExtPorts: "1024-65535", IntAddr: "0.0.0.0/0", IntPorts: "1024-65535", Comment: "Allow high ports"},
			{Action: "deny", ExtPorts: "0-65535", IntAddr: "0.0.0.0/0", IntPorts: "0-65535", Comment: "Default deny"},
		},
	}
}

func DefaultProxyGlobal() ProxyGlobal {
	return ProxyGlobal{
		TCPNode: "", UDPNode: TargetSameTCP, SocksBindLocal: true,
		UseDirectList: true, UseProxyList: true, UseBlockList: true, UseGFWList: true,
		ChinaList: "direct", TCPProxyMode: "proxy", UDPProxyMode: "proxy",
		ClientProxy: true, LocalhostProxy: false,
		DirectDNS:      []string{"223.5.5.5", "119.29.29.29"},
		RemoteDNSProto: "tcp", RemoteDNS: "1.1.1.1", RemoteDoH: "https://1.1.1.1/dns-query",
		DefaultDNS: "direct", FilterProxyIPv6: true, ForceHTTPSSOA: false, DNSRedirect: true,
		LogNode: true, LogLevel: "warning",
	}
}

func DefaultShuntRules() []ShuntRule {
	return []ShuntRule{
		{ID: "DirectGame", Remarks: "DirectGame", Network: "tcp,udp",
			DomainList: []string{"geosite:category-games@cn"},
			IPList: []string{"45.121.184.0/24", "103.10.124.0/23", "103.28.54.0/24", "146.66.152.0/24", "146.66.155.0/24",
				"153.254.86.0/24", "155.133.224.0/22", "155.133.230.0/24", "155.133.232.0/23", "155.133.234.0/24",
				"155.133.236.0/22", "155.133.240.0/23", "155.133.244.0/23", "155.133.246.0/24", "155.133.248.0/21",
				"162.254.192.0/21", "185.25.182.0/23", "190.217.32.0/22", "192.69.96.0/22", "205.196.6.0/24",
				"208.64.200.0/22", "208.78.164.0/22", "205.185.194.0/24"}},
		{ID: "ProxyGame", Remarks: "ProxyGame", Network: "tcp,udp",
			DomainList: []string{"steamcommunity.com", "store.steampowered.com", "checkout.steampowered.com", "api.steampowered.com",
				"help.steampowered.com", "login.steampowered.com", "domain:steamstatic.com", "domain:akamaihd.net"}},
		{ID: "AIGC", Remarks: "AIGC", Network: "tcp,udp",
			DomainList: []string{"geosite:category-ai-!cn", "geosite:apple-intelligence"}},
		{ID: "Streaming", Remarks: "Streaming", Network: "tcp,udp",
			DomainList: []string{"geosite:netflix", "geosite:disney"}},
		{ID: "Proxy", Remarks: "Proxy", Network: "tcp,udp",
			DomainList: []string{"geosite:geolocation-!cn"},
			IPList: []string{"149.154.160.0/20", "91.108.4.0/22", "91.108.56.0/24", "109.239.140.0/24", "67.198.55.0/24",
				"8.8.4.4", "8.8.8.8", "208.67.222.222", "208.67.220.220", "1.1.1.1", "1.1.1.2", "1.0.0.1",
				"9.9.9.9", "149.112.112.112", "2001:67c:4e8::/48", "2001:b28:f23c::/48", "2001:b28:f23d::/48",
				"2001:b28:f23f::/48", "2001:b28:f242::/48", "2001:4860:4860::8888", "2001:4860:4860::8844",
				"2606:4700:4700::1111", "2606:4700:4700::1001"}},
		{ID: "Direct", Remarks: "Direct", Network: "tcp,udp",
			DomainList: []string{"geosite:cn"},
			IPList: []string{"223.5.5.5/32", "223.6.6.6/32", "119.29.29.29/32", "180.76.76.76/32", "114.114.114.114/32",
				"114.114.115.115/32", "1.12.12.12/32", "120.53.53.53/32", "geoip:cn", "geoip:private"}},
	}
}

func DefaultShuntConfig() ShuntConfig {
	return ShuntConfig{
		DefaultNode: TargetDirect, DomainStrategy: "IPOnDemand",
		Targets: map[string]string{
			"DirectGame": TargetDirect, "ProxyGame": TargetDefault, "AIGC": TargetDefault,
			"Streaming": TargetDefault, "Proxy": TargetDefault, "Direct": TargetDirect,
		},
	}
}

func DefaultRuleLists() RuleLists {
	return RuleLists{
		DirectHosts: []string{"apple.com", "microsoft.com", "dyndns.com", "steamcontent.com", "dl.google.com"},
		DirectIPs:   []string{"114.114.114.114", "223.5.5.5", "119.29.29.29"},
		ProxyHosts:  []string{"google.com", "github.com", "telegram.org"},
		ProxyIPs:    []string{"8.8.8.8", "1.1.1.1"},
		LanIPv4: []string{"0.0.0.0/8", "10.0.0.0/8", "100.64.0.0/10", "127.0.0.0/8", "169.254.0.0/16", "172.16.0.0/12",
			"192.0.0.0/24", "192.0.2.0/24", "192.88.99.0/24", "192.168.0.0/16", "198.18.0.0/15", "198.51.100.0/24",
			"203.0.113.0/24", "224.0.0.0/4", "240.0.0.0/4"},
		LanIPv6: []string{"::/128", "::1/128", "::ffff:0:0/96", "64:ff9b::/96", "100::/64", "2001::/32", "2001:20::/28", "fc00::/7", "fe80::/10", "ff00::/8"},
		Adblock: true,
		// Default sources match Passwall's 0_default_config
		GFWListURLs: []string{"https://cdn.jsdelivr.net/gh/Loyalsoldier/v2ray-rules-dat@release/gfw.txt"},
		ChnListURLs: []string{"https://cdn.jsdelivr.net/gh/felixonmars/dnsmasq-china-list/accelerated-domains.china.conf",
			"https://cdn.jsdelivr.net/gh/felixonmars/dnsmasq-china-list/apple.china.conf"},
		ChnRouteURLs: []string{"https://ispip.clang.cn/all_cn.txt", "https://cdn.jsdelivr.net/gh/gaoyifan/china-operator-ip@ip-lists/china.txt"},
		GeoIPURL:     "https://github.com/Loyalsoldier/geoip/releases/latest/download/geoip.dat",
		GeositeURL:   "https://github.com/Loyalsoldier/v2ray-rules-dat/releases/latest/download/geosite.dat",
		AutoUpdate:   "disable", UpdateHour: 4,
	}
}

func DefaultForwarding() Forwarding {
	return Forwarding{
		TCPRedirPorts: commonTCPPorts, UDPRedirPorts: "1:65535",
		TCPNoRedirPorts: "disable", UDPNoRedirPorts: "disable",
		TCPDropPorts: "disable", UDPDropPorts: "443",
		IPv6TProxy: false, RouteOnly: true, // Passwall does not override the destination address by default
		SniffExclude: []string{"courier.push.apple.com", "rbsxbxp-mim.vivox.com", "rbsxbxp.www.vivox.com", "rbsxbxp-ws.vivox.com", "rbspsxp.www.vivox.com", "rbspsxp-mim.vivox.com", "rbspsxp-ws.vivox.com", "rbswxp.www.vivox.com", "rbswxp-mim.vivox.com", "disp-rbspsp-5-1.vivox.com", "disp-rbsxbp-5-1.vivox.com", "proxy.rbsxbp.vivox.com", "proxy.rbspsp.vivox.com", "proxy.rbswp.vivox.com", "proxy.rbsdevp.vivox.com", "proxy.rbsdevp.vivox.com"},
	}
}

func DefaultConfig() *Config {
	return &Config{
		PanelPort:    9000,
		ActiveNodeID: "",
		Nodes:        []Node{},
		DNS: DNSConfig{
			ListenPort:       5335, // avoids 5353, which Android mDNS occupies
			ChinaUpstreams:   []string{"223.5.5.5", "119.29.29.29"},
			OverseaUpstreams: []string{"https://1.1.1.1/dns-query", "https://8.8.8.8/dns-query"},
			OverseaViaProxy:  true,
			CacheSize:        4096,
			SpeedCheck:       true,
			DualStack:        true,
			PrefetchDomain:   false,
		},
		Routing: RoutingConfig{
			Mode:          "rule",
			BlockAds:      true,
			DirectDomains: []string{},
			ProxyDomains:  []string{},
			BlockDomains:  []string{},
			DirectIPs:     []string{},
		},
		// No WAN firewall, so by default SSH is accepted only on LAN (hotspot / USB tethering)
		SSH:         SSHConfig{Enabled: true, Interface: "lan", Port: 22, PasswordAuth: true, RootPasswordAuth: true},
		Firewall:    DefaultFirewall(),
		UPnP:        DefaultUPnP(),
		LiteUpdate:  LiteUpdateConfig{Auto: true},
		SMS:         SMSConfig{Enabled: true},
		APInterface: "auto",
		Intercept:   "auto",
		TproxyPort:  12345,
		SocksPort:   1080,
		Enabled:     false,
		IPv6:        false,
		LogLevel:    "warning",
	}
}

// MigrateProxy migrates the legacy flat fields to the Passwall model (only when the new fields are empty)
func MigrateProxy(c *Config) {
	if c.Proxy.LogLevel == "" { // new model not yet initialized
		g := DefaultProxyGlobal()
		g.TCPNode = c.ActiveNodeID
		if len(c.DNS.ChinaUpstreams) > 0 {
			g.DirectDNS = c.DNS.ChinaUpstreams
		}
		switch c.Routing.Mode {
		case "global":
			g.ChinaList, g.UseGFWList = "proxy", false
		case "direct":
			g.TCPProxyMode, g.UDPProxyMode = "direct", "direct"
		}
		c.Proxy = g
	}
	if c.ShuntRules == nil {
		c.ShuntRules = DefaultShuntRules()
	}
	if c.Shunt.Targets == nil {
		c.Shunt = DefaultShuntConfig()
	}
	if c.Rules.LanIPv4 == nil {
		r := DefaultRuleLists()
		if len(c.Routing.DirectDomains) > 0 {
			r.DirectHosts = append(r.DirectHosts, c.Routing.DirectDomains...)
		}
		if len(c.Routing.DirectIPs) > 0 {
			r.DirectIPs = append(r.DirectIPs, c.Routing.DirectIPs...)
		}
		if len(c.Routing.ProxyDomains) > 0 {
			r.ProxyHosts = append(r.ProxyHosts, c.Routing.ProxyDomains...)
		}
		if len(c.Routing.BlockDomains) > 0 {
			r.BlockHosts = append(r.BlockHosts, c.Routing.BlockDomains...)
		}
		r.Adblock = c.Routing.BlockAds || r.Adblock
		c.Rules = r
	}
	if c.Forwarding.TCPRedirPorts == "" {
		c.Forwarding = DefaultForwarding()
	}
	if c.ACL == nil {
		c.ACL = []ACLRule{}
	}
	if c.Subscriptions == nil {
		c.Subscriptions = []Subscription{}
	}
	// Fall back to the first node when the current TCP node is gone
	if c.Proxy.TCPNode != TargetShunt && FindNode(c, c.Proxy.TCPNode) == nil && len(c.Nodes) > 0 {
		c.Proxy.TCPNode = c.Nodes[0].ID
	}
}

func FindNode(c *Config, id string) *Node {
	for i := range c.Nodes {
		if c.Nodes[i].ID == id {
			return &c.Nodes[i]
		}
	}
	return nil
}

func FirstNodeID(c *Config) string {
	if len(c.Nodes) > 0 {
		return c.Nodes[0].ID
	}
	return ""
}

// NodeInUse reports whether the node is referenced by the current config (global node, shunt default/rule targets, access control)
func NodeInUse(c *Config, id string) bool {
	if id == "" {
		return false
	}
	if c.Proxy.TCPNode == id || c.Proxy.UDPNode == id || c.Shunt.DefaultNode == id {
		return true
	}
	if c.Proxy.TCPNode == TargetShunt {
		for _, v := range c.Shunt.Targets {
			if v == id {
				return true
			}
		}
	}
	for _, a := range c.ACL {
		if a.Enabled && (a.TCPNode == id || a.UDPNode == id) {
			return true
		}
	}
	return false
}

// DropDangling clears references to deleted nodes (mirrors Passwall: if the node in use is gone, switch to the first node).
// Special values such as "close" and "shunt" are left unchanged.
func DropDangling(c *Config) {
	gone := func(id string) bool { return id != "" && !strings.HasPrefix(id, "_") && FindNode(c, id) == nil }
	if gone(c.Proxy.TCPNode) {
		c.Proxy.TCPNode = FirstNodeID(c)
	}
	if gone(c.Proxy.UDPNode) {
		c.Proxy.UDPNode = TargetSameTCP
	}
	if gone(c.Shunt.DefaultNode) {
		c.Shunt.DefaultNode = TargetDirect
	}
	for k, v := range c.Shunt.Targets {
		if gone(v) {
			c.Shunt.Targets[k] = TargetDefault
		}
	}
	for i := range c.ACL {
		if gone(c.ACL[i].TCPNode) {
			c.ACL[i].TCPNode = ""
		}
		if gone(c.ACL[i].UDPNode) {
			c.ACL[i].UDPNode = ""
		}
	}
}

// ParsePorts normalizes "22,80,1000:2000"; "disable"/empty returns nil, "1:65535" returns ["1:65535"]
func ParsePorts(s string) []string {
	s = strings.TrimSpace(s)
	if s == "" || s == "disable" {
		return nil
	}
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, strings.ReplaceAll(p, "-", ":"))
		}
	}
	return out
}

func IsAllPorts(ports []string) bool {
	return len(ports) == 1 && (ports[0] == "1:65535" || ports[0] == "0:65535")
}

// NormalizeLists replaces nil slices with empty ones so the JSON has [] instead of null and the frontend can use them as arrays directly
func NormalizeLists(c *Config) {
	nz := func(p *[]string) {
		if *p == nil {
			*p = []string{}
		}
	}
	if c.Nodes == nil {
		c.Nodes = []Node{}
	}
	if c.ShuntRules == nil {
		c.ShuntRules = []ShuntRule{}
	}
	if c.ACL == nil {
		c.ACL = []ACLRule{}
	}
	if c.Subscriptions == nil {
		c.Subscriptions = []Subscription{}
	}
	if c.DataPlans == nil {
		c.DataPlans = []DataPlan{}
	}
	if c.Shunt.Targets == nil {
		c.Shunt.Targets = map[string]string{}
	}
	for i := range c.ShuntRules {
		r := &c.ShuntRules[i]
		nz(&r.Protocol)
		nz(&r.Source)
		nz(&r.DomainList)
		nz(&r.IPList)
	}
	for i := range c.ACL {
		nz(&c.ACL[i].Sources)
	}
	if len(c.Firewall.Zones) == 0 {
		c.Firewall.Zones = DefaultFirewall().Zones
	}
	if c.Firewall.Rules == nil {
		c.Firewall.Rules = []FwRule{}
	}
	for i := range c.Firewall.Rules {
		r := &c.Firewall.Rules[i]
		nz(&r.Proto)
		nz(&r.SrcIP)
		nz(&r.ICMPType)
	}
	if c.DDNS == nil {
		c.DDNS = []DDNSService{}
	}
	if c.UPnP.Rules == nil {
		c.UPnP.Rules = []UPnPRule{}
	}
	if c.Firewall.Redirects == nil {
		c.Firewall.Redirects = []FwRedirect{}
	}
	for i := range c.Firewall.Redirects {
		r := &c.Firewall.Redirects[i]
		nz(&r.Proto)
		nz(&r.SrcIP)
	}
	for i := range c.Subscriptions {
		nz(&c.Subscriptions[i].Discard)
		nz(&c.Subscriptions[i].Keep)
	}
	r := &c.Rules
	for _, p := range []*[]string{&r.DirectHosts, &r.DirectIPs, &r.ProxyHosts, &r.ProxyIPs, &r.BlockHosts, &r.BlockIPs,
		&r.LanIPv4, &r.LanIPv6, &r.GFWListURLs, &r.ChnListURLs, &r.ChnRouteURLs, &c.Forwarding.SniffExclude, &c.Proxy.DirectDNS} {
		nz(p)
	}
}
