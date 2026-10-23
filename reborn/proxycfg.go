package main

import (
	"fmt"
	"strings"
	"time"
)

// Proxy config model; structure and semantics mirror luci-app-passwall (global / shunt_rules / acl_rule / subscribe_list / global_forwarding).
// Special node target values are the same as in Passwall: _default default node, _direct direct, _blackhole blackhole, _close disabled, _tcp same as the TCP node.

const (
	TargetDefault   = "_default"
	TargetDirect    = "_direct"
	TargetBlackhole = "_blackhole"
	TargetClose     = "_close"
	TargetShunt     = "_shunt" // TCP node set to the "shunt master node"
	TargetSameTCP   = "_tcp"
)

// ProxyGlobal corresponds to the Main / DNS / Mode / Log tabs of Passwall "Basic Settings"
type ProxyGlobal struct {
	TCPNode        string `json:"tcpNode"`        // proxy node: node ID, _shunt for shunt, empty = off
	SocksBindLocal bool   `json:"socksBindLocal"` // node Socks reachable from the local host only
	UDPNode        string `json:"udpNode"`        // node ID, _tcp, _close
	// Mode
	UseDirectList  bool   `json:"useDirectList"`
	UseProxyList   bool   `json:"useProxyList"`
	UseBlockList   bool   `json:"useBlockList"`
	UseGFWList     bool   `json:"useGfwList"`
	ChinaList      string `json:"chinaList"`    // direct | proxy | close
	TCPProxyMode   string `json:"tcpProxyMode"` // proxy | direct (when no list matches)
	UDPProxyMode   string `json:"udpProxyMode"`
	ClientProxy    bool   `json:"clientProxy"`
	LocalhostProxy bool   `json:"localhostProxy"`
	// DNS
	DirectDNS       []string `json:"directDns"`
	RemoteDNSProto  string   `json:"remoteDnsProto"` // udp | tcp | doh
	RemoteDNS       string   `json:"remoteDns"`
	RemoteDoH       string   `json:"remoteDoh"`
	RemoteECS       string   `json:"remoteEcs"`
	DefaultDNS      string   `json:"defaultDns"` // remote | direct | smart
	FilterProxyIPv6 bool     `json:"filterProxyIpv6"`
	ForceHTTPSSOA   bool     `json:"forceHttpsSoa"`
	DNSRedirect     bool     `json:"dnsRedirect"`
	// Log
	LogNode  bool   `json:"logNode"`
	LogLevel string `json:"logLevel"`
}

// ShuntRule corresponds to Passwall shunt_rules
type ShuntRule struct {
	ID         string   `json:"id"`
	Remarks    string   `json:"remarks"`
	Network    string   `json:"network"`  // tcp,udp | tcp | udp
	Protocol   []string `json:"protocol"` // http / tls / bittorrent (sniffing result)
	Port       string   `json:"port"`
	Source     []string `json:"source"`
	DomainList []string `json:"domainList"`
	IPList     []string `json:"ipList"`
	Invert     bool     `json:"invert"`
}

// ShuntConfig corresponds to the Passwall shunt master node (protocol = _shunt)
type ShuntConfig struct {
	DefaultNode    string            `json:"defaultNode"`    // node ID or _direct / _blackhole
	DomainStrategy string            `json:"domainStrategy"` // AsIs | IPIfNonMatch | IPOnDemand
	Targets        map[string]string `json:"targets"`        // rule ID → target
}

// RuleLists corresponds to Passwall "Rule Manage"
type RuleLists struct {
	DirectHosts []string `json:"directHosts"`
	DirectIPs   []string `json:"directIps"`
	ProxyHosts  []string `json:"proxyHosts"`
	ProxyIPs    []string `json:"proxyIps"`
	BlockHosts  []string `json:"blockHosts"`
	BlockIPs    []string `json:"blockIps"`
	LanIPv4     []string `json:"lanIpv4"`
	LanIPv6     []string `json:"lanIpv6"`
	Adblock     bool     `json:"adblock"`
	// Like Passwall's DynamicList: multiple sources can be selected, merged and deduplicated after download
	GFWListURLs  []string `json:"gfwlistUrls"`
	ChnListURLs  []string `json:"chnlistUrls"`
	ChnRouteURLs []string `json:"chnrouteUrls"`
	GeoIPURL     string   `json:"geoipUrl"`
	GeositeURL   string   `json:"geositeUrl"`
	AutoUpdate   string   `json:"autoUpdate"` // disable | daily
	UpdateHour   int      `json:"updateHour"`
	LastUpdate   int64    `json:"lastUpdate"`
}

// ACLRule corresponds to Passwall "Access control"
type ACLRule struct {
	ID      string   `json:"id"`
	Enabled bool     `json:"enabled"`
	Remarks string   `json:"remarks"`
	Sources []string `json:"sources"` // IP / CIDR / MAC
	Mode    string   `json:"mode"`    // proxy | direct
	TCPNode string   `json:"tcpNode"` // empty = use global
	UDPNode string   `json:"udpNode"`
}

// Forwarding corresponds to the forwarding ports and transparent proxy options in Passwall "Advanced Settings"
type Forwarding struct {
	TCPRedirPorts   string   `json:"tcpRedirPorts"` // 1:65535 = all
	UDPRedirPorts   string   `json:"udpRedirPorts"`
	TCPNoRedirPorts string   `json:"tcpNoRedirPorts"` // disable = not used
	UDPNoRedirPorts string   `json:"udpNoRedirPorts"`
	TCPDropPorts    string   `json:"tcpDropPorts"`
	UDPDropPorts    string   `json:"udpDropPorts"` // 443 = block QUIC
	IPv6TProxy      bool     `json:"ipv6Tproxy"`
	RouteOnly       bool     `json:"routeOnly"`    // the sniffing result is used only for routing, not to override the destination address
	SniffExclude    []string `json:"sniffExclude"` // domains whose destination address is not overridden
}

// Subscription corresponds to Passwall subscribe_list
type Subscription struct {
	ID         string   `json:"id"`
	Remarks    string   `json:"remarks"`
	URL        string   `json:"url"`
	FilterMode string   `json:"filterMode"` // close | discard | keep | discard_keep | keep_discard
	Discard    []string `json:"discard"`
	Keep       []string `json:"keep"`
	UserAgent  string   `json:"userAgent"`
	ViaProxy   bool     `json:"viaProxy"`
	AutoUpdate string   `json:"autoUpdate"` // disable | interval | daily
	Interval   int      `json:"interval"`   // hours
	UpdateHour int      `json:"updateHour"`
	LastUpdate int64    `json:"lastUpdate"`
	NodeCount  int      `json:"nodeCount"`
	LastError  string   `json:"lastError"`
}

const commonTCPPorts = "22,25,53,80,143,443,465,587,853,873,993,995,5222,8080,8443,9418"

func defaultProxyGlobal() ProxyGlobal {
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

// Default shunt rules from Passwall's 0_default_config
func defaultShuntRules() []ShuntRule {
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

func defaultShuntConfig() ShuntConfig {
	return ShuntConfig{
		DefaultNode: TargetDirect, DomainStrategy: "IPOnDemand",
		Targets: map[string]string{
			"DirectGame": TargetDirect, "ProxyGame": TargetDefault, "AIGC": TargetDefault,
			"Streaming": TargetDefault, "Proxy": TargetDefault, "Direct": TargetDirect,
		},
	}
}

func defaultRuleLists() RuleLists {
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

func defaultForwarding() Forwarding {
	return Forwarding{
		TCPRedirPorts: commonTCPPorts, UDPRedirPorts: "1:65535",
		TCPNoRedirPorts: "disable", UDPNoRedirPorts: "disable",
		TCPDropPorts: "disable", UDPDropPorts: "443",
		IPv6TProxy: false, RouteOnly: true, // Passwall does not override the destination address by default
		SniffExclude: []string{"courier.push.apple.com", "rbsxbxp-mim.vivox.com", "rbsxbxp.www.vivox.com", "rbsxbxp-ws.vivox.com", "rbspsxp.www.vivox.com", "rbspsxp-mim.vivox.com", "rbspsxp-ws.vivox.com", "rbswxp.www.vivox.com", "rbswxp-mim.vivox.com", "disp-rbspsp-5-1.vivox.com", "disp-rbsxbp-5-1.vivox.com", "proxy.rbsxbp.vivox.com", "proxy.rbspsp.vivox.com", "proxy.rbswp.vivox.com", "proxy.rbsdevp.vivox.com", "proxy.rbsdevp.vivox.com"},
	}
}

// migrateProxy migrates the legacy flat fields to the Passwall model (only when the new fields are empty)
func migrateProxy(c *Config) {
	if c.Proxy.LogLevel == "" { // new model not yet initialized
		g := defaultProxyGlobal()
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
		c.ShuntRules = defaultShuntRules()
	}
	if c.Shunt.Targets == nil {
		c.Shunt = defaultShuntConfig()
	}
	if c.Rules.LanIPv4 == nil {
		r := defaultRuleLists()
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
		c.Forwarding = defaultForwarding()
	}
	if c.ACL == nil {
		c.ACL = []ACLRule{}
	}
	if c.Subscriptions == nil {
		c.Subscriptions = []Subscription{}
	}
	// Fall back to the first node when the current TCP node is gone
	if c.Proxy.TCPNode != TargetShunt && findNode(c, c.Proxy.TCPNode) == nil && len(c.Nodes) > 0 {
		c.Proxy.TCPNode = c.Nodes[0].ID
	}
}

func findNode(c *Config, id string) *Node {
	for i := range c.Nodes {
		if c.Nodes[i].ID == id {
			return &c.Nodes[i]
		}
	}
	return nil
}

// nodeInUse reports whether the node is referenced by the current config (global node, shunt default/rule targets, access control)
func nodeInUse(c *Config, id string) bool {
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

// dropDangling clears references to deleted nodes (mirrors Passwall: if the node in use is gone, switch to the first node).
// Special values such as "close" and "shunt" are left unchanged.
func dropDangling(c *Config) {
	gone := func(id string) bool { return id != "" && !strings.HasPrefix(id, "_") && findNode(c, id) == nil }
	if gone(c.Proxy.TCPNode) {
		c.Proxy.TCPNode = firstNodeID(c)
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

func newID(prefix string) string { return fmt.Sprintf("%s%d", prefix, time.Now().UnixNano()) }

// parsePorts normalizes "22,80,1000:2000"; "disable"/empty returns nil, "1:65535" returns ["1:65535"]
func parsePorts(s string) []string {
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

func isAllPorts(ports []string) bool {
	return len(ports) == 1 && (ports[0] == "1:65535" || ports[0] == "0:65535")
}

// normalizeLists replaces nil slices with empty ones so the JSON has [] instead of null and the frontend can use them as arrays directly
func normalizeLists(c *Config) {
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
		c.Firewall.Zones = defaultFirewall().Zones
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
