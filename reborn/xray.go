package main

import (
	"encoding/json"
	"fmt"
	"log"
	"net"
	"os"
	"path/filepath"
	"strings"
)

type jmap = map[string]interface{}

// xrayGen generates the Xray config with Passwall semantics
type xrayGen struct {
	c         *Config
	outbounds []jmap
	used      map[string]bool // node IDs whose outbounds have been generated
	rules     []jmap
	errs      []string
	warns     []string
}

func nodeTag(id string) string { return "node:" + id }

// tagFor turns a target (node ID / _direct / _blackhole / _default) into an outbound tag; _close returns empty
func (g *xrayGen) tagFor(target string) string {
	switch target {
	case "", TargetClose:
		return ""
	case TargetDirect:
		return "direct"
	case TargetBlackhole:
		return "block"
	case TargetDefault:
		return g.tagFor(g.c.Shunt.DefaultNode)
	}
	n := findNode(g.c, target)
	if n == nil {
		g.errs = append(g.errs, "node not found: "+target)
		return "direct"
	}
	if !g.used[n.ID] {
		ob, err := nodeToOutbound(n, nodeTag(n.ID))
		if err != nil {
			g.errs = append(g.errs, err.Error())
			return "direct"
		}
		g.outbounds = append(g.outbounds, ob)
		g.used[n.ID] = true
	}
	return nodeTag(n.ID)
}

// tcpTag: outbound for the global TCP node (the shunt default node in shunt mode)
func (g *xrayGen) tcpTag() string {
	if g.c.Proxy.TCPNode == TargetShunt {
		return g.tagFor(g.c.Shunt.DefaultNode)
	}
	if g.c.Proxy.TCPNode == "" {
		return "direct"
	}
	return g.tagFor(g.c.Proxy.TCPNode)
}

func (g *xrayGen) udpTag() string {
	switch g.c.Proxy.UDPNode {
	case "", TargetSameTCP:
		return g.tcpTag()
	case TargetClose:
		return "direct"
	}
	return g.tagFor(g.c.Proxy.UDPNode)
}

func (g *xrayGen) add(r jmap, tag string) {
	if tag == "" {
		return
	}
	// Drop geosite/geoip codes that don't exist in the data files; skip the whole rule if it ends up empty
	for _, k := range []string{"domain", "ip"} {
		l, ok := r[k].([]string)
		if !ok {
			continue
		}
		var keep []string
		for _, v := range l {
			if geoAvailable(v) {
				keep = append(keep, v)
			} else {
				g.warns = append(g.warns, v)
			}
		}
		if len(keep) == 0 {
			return
		}
		r[k] = keep
	}
	r["type"] = "field"
	r["outboundTag"] = tag
	g.rules = append(g.rules, r)
}

// Rule line cleanup: strip comments/blank lines; bare domains match subdomains (in xray a bare string is a substring match)
var domainPrefixes = []string{"domain:", "full:", "regexp:", "keyword:", "geosite:", "ext:", "dotless:"}

func cleanLines(lines []string) []string {
	var out []string
	for _, l := range lines {
		l = strings.TrimSpace(l)
		if l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		out = append(out, l)
	}
	return out
}

func domains(lines []string) []string {
	var out []string
	for _, l := range cleanLines(lines) {
		has := false
		for _, p := range domainPrefixes {
			if strings.HasPrefix(l, p) {
				has = true
				break
			}
		}
		if !has {
			l = "domain:" + strings.TrimPrefix(l, ".")
		}
		out = append(out, l)
	}
	return out
}

// ips cleans an IP list. Drops IPv4-mapped forms like ::ffff:0:0/96: xray treats them as IPv4 prefixes, reports an out-of-range length and refuses to start
func ips(lines []string) []string {
	var out []string
	for _, l := range cleanLines(lines) {
		if strings.Contains(l, ":") && !strings.Contains(l, "geoip:") && !strings.HasPrefix(l, "ext:") {
			if ip, _, err := net.ParseCIDR(l); err == nil && ip.To4() != nil {
				continue
			}
			if ip := net.ParseIP(l); ip != nil && ip.To4() != nil {
				continue
			}
		}
		out = append(out, l)
	}
	return out
}

// listOrGeo uses the geosite category if present; otherwise (e.g. the v2fly geosite has no gfw) falls back to the domain list downloaded by Rule Manage
func (g *xrayGen) listOrGeo(geo, file string) []string {
	if geoAvailable(geo) {
		return []string{geo}
	}
	b, err := os.ReadFile(listFile(file))
	if err != nil {
		return []string{geo} // let add record it as a warning
	}
	var out []string
	for _, l := range strings.Split(string(b), "\n") {
		if l = strings.TrimSpace(l); l != "" && !strings.HasPrefix(l, "#") {
			out = append(out, "domain:"+l)
		}
	}
	return out
}

// addDomainIP writes domain rules and IP rules for the same target separately (fields within one xray rule are ANDed)
func (g *xrayGen) addDomainIP(base jmap, doms, ipl []string, tag string) {
	if len(doms) > 0 {
		r := jmap{}
		for k, v := range base {
			r[k] = v
		}
		r["domain"] = doms
		g.add(r, tag)
	}
	if len(ipl) > 0 {
		r := jmap{}
		for k, v := range base {
			r[k] = v
		}
		r["ip"] = ipl
		g.add(r, tag)
	}
}

func (g *xrayGen) buildRules() {
	c := g.c
	p := c.Proxy

	// Remote DNS servers are reached through the proxy
	if host := p.RemoteDNS; host != "" {
		if h, _, err := net.SplitHostPort(host); err == nil {
			host = h
		}
		if net.ParseIP(host) != nil {
			g.add(jmap{"ip": []string{host}}, g.tcpTag())
		}
	}

	// LAN direct
	g.add(jmap{"ip": append([]string{"geoip:private"}, ips(append(append([]string{}, c.Rules.LanIPv4...), c.Rules.LanIPv6...))...)}, "direct")

	// Block list / ads
	if p.UseBlockList {
		g.addDomainIP(jmap{}, domains(c.Rules.BlockHosts), ips(c.Rules.BlockIPs), "block")
	}
	if c.Rules.Adblock {
		g.add(jmap{"domain": []string{"geosite:category-ads-all"}}, "block")
	}

	// Access control: specific clients use specific nodes (clients in direct mode are already let through at the iptables layer)
	for _, a := range c.ACL {
		if !a.Enabled || a.Mode != "proxy" {
			continue
		}
		var src []string
		for _, s := range a.Sources {
			if net.ParseIP(s) != nil || strings.Contains(s, "/") {
				src = append(src, s)
			}
		}
		if len(src) == 0 {
			continue
		}
		if a.TCPNode != "" {
			g.add(jmap{"source": src, "network": "tcp"}, g.tagFor(a.TCPNode))
		}
		if a.UDPNode != "" {
			t := a.UDPNode
			if t == TargetSameTCP {
				t = a.TCPNode
			}
			if t != "" {
				g.add(jmap{"source": src, "network": "udp"}, g.tagFor(t))
			}
		}
	}

	// Direct / proxy lists
	if p.UseDirectList {
		g.addDomainIP(jmap{}, domains(c.Rules.DirectHosts), ips(c.Rules.DirectIPs), "direct")
	}
	if p.UseProxyList {
		g.addDomainIP(jmap{}, domains(c.Rules.ProxyHosts), ips(c.Rules.ProxyIPs), g.tcpTag())
	}

	// When UDP uses a separate node, hand all UDP to that node
	if p.UDPNode != "" && p.UDPNode != TargetSameTCP && p.UDPNode != TargetClose {
		g.add(jmap{"network": "udp"}, g.udpTag())
	}

	if p.TCPNode == TargetShunt {
		// Shunt master node: match the rules in order, each going to its configured target
		for _, r := range c.ShuntRules {
			tag := g.tagFor(c.Shunt.Targets[r.ID])
			if tag == "" {
				continue
			}
			base := jmap{}
			if r.Network != "" && r.Network != "tcp,udp" {
				base["network"] = r.Network
			}
			if r.Port != "" {
				base["port"] = r.Port
			}
			if len(r.Protocol) > 0 {
				base["protocol"] = r.Protocol
			}
			if src := cleanLines(r.Source); len(src) > 0 {
				base["source"] = src
			}
			doms, ipl := domains(r.DomainList), ips(r.IPList)
			if len(doms) == 0 && len(ipl) == 0 {
				if len(base) > 0 {
					g.add(base, tag)
				}
				continue
			}
			g.addDomainIP(base, doms, ipl, tag)
		}
		g.add(jmap{"network": "tcp,udp"}, g.tagFor(c.Shunt.DefaultNode))
		return
	}

	// Single node: GFW list → China list → default proxy mode
	if p.UseGFWList {
		g.add(jmap{"domain": g.listOrGeo("geosite:gfw", "gfwlist.txt")}, g.tcpTag())
	}
	switch p.ChinaList {
	case "direct":
		g.addDomainIP(jmap{}, g.listOrGeo("geosite:cn", "chnlist.txt"), []string{"geoip:cn"}, "direct")
	case "proxy":
		g.addDomainIP(jmap{}, g.listOrGeo("geosite:cn", "chnlist.txt"), []string{"geoip:cn"}, g.tcpTag())
	}
	tcp := "direct"
	if p.TCPProxyMode == "proxy" {
		tcp = g.tcpTag()
	}
	udp := "direct"
	if p.UDPProxyMode == "proxy" {
		udp = g.udpTag()
	}
	g.add(jmap{"network": "tcp"}, tcp)
	g.add(jmap{"network": "udp"}, udp)
}

// buildXrayConfig generates the xray config from the config and writes RunDir/xray.json
func buildXrayConfig(c *Config) (string, error) {
	g := &xrayGen{c: c, used: map[string]bool{}}
	g.outbounds = []jmap{
		{"tag": "direct", "protocol": "freedom", "settings": jmap{}},
		{"tag": "block", "protocol": "blackhole", "settings": jmap{}},
	}
	g.buildRules()

	sniff := jmap{"enabled": true, "destOverride": []string{"http", "tls", "quic"}, "routeOnly": c.Forwarding.RouteOnly}
	if ex := cleanLines(c.Forwarding.SniffExclude); len(ex) > 0 {
		sniff["domainsExcluded"] = ex
	}
	inbounds := []jmap{
		{
			"tag": "tproxy-in", "protocol": "dokodemo-door", "port": c.TproxyPort,
			"settings":       jmap{"network": "tcp,udp", "followRedirect": true},
			"streamSettings": jmap{"sockopt": jmap{"tproxy": "tproxy"}},
			"sniffing":       sniff,
		},
		{
			"tag": "socks-in", "protocol": "socks", "listen": socksListen(c), "port": c.SocksPort,
			"settings": jmap{"udp": true, "auth": "noauth"},
			"sniffing": jmap{"enabled": true, "destOverride": []string{"http", "tls", "quic"}},
		},
	}

	strategy := "IPIfNonMatch"
	if c.Proxy.TCPNode == TargetShunt && c.Shunt.DomainStrategy != "" {
		strategy = c.Shunt.DomainStrategy
	}
	query := "UseIPv4"
	if c.IPv6 || c.Forwarding.IPv6TProxy {
		query = "UseIP"
	}
	logc := jmap{"loglevel": c.Proxy.LogLevel, "error": filepath.Join(LogDir, "xray.log")}
	if c.Proxy.LogNode {
		logc["access"] = filepath.Join(LogDir, "xray-access.log")
	} else {
		logc["access"] = "none"
	}

	conf := jmap{
		"log": logc,
		"dns": jmap{
			"servers":       []interface{}{jmap{"address": "127.0.0.1", "port": c.DNS.ListenPort}},
			"queryStrategy": query,
		},
		"inbounds":  inbounds,
		"outbounds": g.outbounds,
		"routing":   jmap{"domainStrategy": strategy, "rules": g.rules},
	}
	if len(g.warns) > 0 {
		log.Printf("xray: skipped rules missing from geo data files: %s (update them in Rule Manage → Rule status)", strings.Join(g.warns, ", "))
	}
	if len(g.errs) > 0 {
		return "", fmt.Errorf("%s", strings.Join(g.errs, "; "))
	}
	b, err := json.MarshalIndent(conf, "", "  ")
	if err != nil {
		return "", err
	}
	out := filepath.Join(RunDir, "xray.json")
	if err := os.WriteFile(out, b, 0644); err != nil {
		return "", err
	}
	return out, nil
}

// nodeToOutbound turns a node into an xray outbound
func nodeToOutbound(n *Node, tag string) (jmap, error) {
	ob := jmap{"tag": tag}
	switch n.Type {
	case "vmess":
		ob["protocol"] = "vmess"
		ob["settings"] = jmap{"vnext": []jmap{{
			"address": n.Address, "port": n.Port,
			"users": []jmap{{"id": n.UUID, "alterId": n.AlterID, "security": "auto"}},
		}}}
	case "vless":
		user := jmap{"id": n.UUID, "encryption": "none"}
		if n.Flow != "" {
			user["flow"] = n.Flow
		}
		ob["protocol"] = "vless"
		ob["settings"] = jmap{"vnext": []jmap{{"address": n.Address, "port": n.Port, "users": []jmap{user}}}}
	case "trojan":
		ob["protocol"] = "trojan"
		ob["settings"] = jmap{"servers": []jmap{{"address": n.Address, "port": n.Port, "password": n.Password}}}
	case "shadowsocks":
		ob["protocol"] = "shadowsocks"
		ob["settings"] = jmap{"servers": []jmap{{"address": n.Address, "port": n.Port, "method": n.Method, "password": n.Password}}}
	case "socks":
		ob["protocol"] = "socks"
		srv := jmap{"address": n.Address, "port": n.Port}
		if n.Password != "" {
			srv["users"] = []jmap{{"user": n.UUID, "pass": n.Password}}
		}
		ob["settings"] = jmap{"servers": []jmap{srv}}
	default:
		return nil, fmt.Errorf("unsupported node type: %s", n.Type)
	}
	if n.Type != "socks" && n.Type != "shadowsocks" {
		ob["streamSettings"] = buildStreamSettings(n)
	}
	// Note: Android uses per-network/per-uid routing tables, and the main table usually has no default route.
	// Setting SO_MARK on outbound sockets bypasses Android's normal routing and causes "network unreachable", so no mark is set.
	return ob, nil
}

func buildStreamSettings(n *Node) jmap {
	ss := jmap{}
	netw := n.Network
	if netw == "" {
		netw = "tcp"
	}
	ss["network"] = netw

	switch netw {
	case "ws":
		w := jmap{"path": orDefault(n.Path, "/")}
		if n.Host != "" {
			w["headers"] = jmap{"Host": n.Host}
		}
		ss["wsSettings"] = w
	case "grpc":
		ss["grpcSettings"] = jmap{"serviceName": n.Path}
	case "h2", "http":
		ss["network"] = "http"
		h := jmap{"path": orDefault(n.Path, "/")}
		if n.Host != "" {
			h["host"] = strings.Split(n.Host, ",")
		}
		ss["httpSettings"] = h
	case "httpupgrade":
		h := jmap{"path": orDefault(n.Path, "/")}
		if n.Host != "" {
			h["host"] = n.Host
		}
		ss["httpupgradeSettings"] = h
	}

	switch n.Security {
	case "tls":
		t := jmap{}
		if n.SNI != "" {
			t["serverName"] = n.SNI
		}
		if n.FP != "" {
			t["fingerprint"] = n.FP
		}
		ss["security"] = "tls"
		ss["tlsSettings"] = t
	case "reality":
		ss["security"] = "reality"
		ss["realitySettings"] = jmap{
			"serverName":  n.SNI,
			"fingerprint": orDefault(n.FP, "chrome"),
			"publicKey":   n.PbK,
			"shortId":     n.SID,
		}
	default:
		ss["security"] = "none"
	}
	return ss
}

func socksListen(c *Config) string {
	if c.Proxy.SocksBindLocal {
		return "127.0.0.1"
	}
	return "0.0.0.0"
}

func orDefault(s, d string) string {
	if s == "" {
		return d
	}
	return s
}

// activeNode returns the global TCP node (the shunt default node in shunt mode)
func activeNode(c *Config) *Node {
	id := c.Proxy.TCPNode
	if id == TargetShunt {
		id = c.Shunt.DefaultNode
	}
	return findNode(c, id)
}
