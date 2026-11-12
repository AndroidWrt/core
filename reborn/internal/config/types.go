// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).

package config

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"strings"

	"github.com/AndroidWrt/core/reborn/internal/sys"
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

	// DefaultLiteSource is the manifest URL of official Lite releases; empty until the release bucket exists.
	DefaultLiteSource = ""
)

// Node is a proxy node
type Node struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Type     string `json:"type"` // vmess|vless|trojan|shadowsocks|socks
	Address  string `json:"address"`
	Port     int    `json:"port"`
	UUID     string `json:"uuid"`     // vmess/vless
	Password string `json:"password"` // trojan/ss/socks
	Method   string `json:"method"`   // ss cipher
	Flow     string `json:"flow"`     // vless flow (xtls-rprx-vision)
	Network  string `json:"network"`  // tcp|ws|grpc|h2|httpupgrade
	Security string `json:"security"` // none|tls|reality
	SNI      string `json:"sni"`
	Host     string `json:"host"` // ws/h2 host header
	Path     string `json:"path"` // ws/h2 path or grpc serviceName
	FP       string `json:"fp"`   // uTLS fingerprint
	PbK      string `json:"pbk"`  // reality public key
	SID      string `json:"sid"`  // reality shortId
	AlterID  int    `json:"alterId"`
	Remark   string `json:"remark"`
	Group    string `json:"group"` // group (subscription remarks)
	SubID    string `json:"subId"` // source subscription; empty when added manually
}

// DNSConfig holds the smartdns settings
type DNSConfig struct {
	ListenPort       int      `json:"listenPort"`       // smartdns listen port
	ChinaUpstreams   []string `json:"chinaUpstreams"`   // domestic direct upstreams
	OverseaUpstreams []string `json:"overseaUpstreams"` // overseas upstreams
	OverseaViaProxy  bool     `json:"overseaViaProxy"`  // whether overseas upstreams go through the proxy
	CacheSize        int      `json:"cacheSize"`
	SpeedCheck       bool     `json:"speedCheck"`     // speed test to pick the fastest IP
	DualStack        bool     `json:"dualStack"`      // dual-stack preference
	PrefetchDomain   bool     `json:"prefetchDomain"` // prefetch
}

// RoutingConfig shunt routing
type RoutingConfig struct {
	Mode          string   `json:"mode"` // rule|global|direct
	BlockAds      bool     `json:"blockAds"`
	DirectDomains []string `json:"directDomains"`
	ProxyDomains  []string `json:"proxyDomains"`
	BlockDomains  []string `json:"blockDomains"`
	DirectIPs     []string `json:"directIPs"`
}

// SystemConfig System → System (corresponds to LuCI's system.hostname and luci.main.lang)
type SystemConfig struct {
	Hostname string `json:"hostname"`
	Lang     string `json:"lang"` // auto or a LuCI language key, e.g. zh_cn / zh_tw / ja / pt_br
}

// SSHConfig corresponds to an OpenWrt Dropbear instance (/etc/config/dropbear)
type SSHConfig struct {
	Enabled          bool   `json:"enabled"`
	Interface        string `json:"interface"` // empty = all; lan / wan
	Port             int    `json:"port"`
	PasswordAuth     bool   `json:"passwordAuth"`
	RootPasswordAuth bool   `json:"rootPasswordAuth"`
	GatewayPorts     bool   `json:"gatewayPorts"`
}

// AuthConfig panel login auth
type AuthConfig struct {
	Username string `json:"username"`
	PassHash string `json:"passHash"` // sha256(salt+password) hex
	Salt     string `json:"salt"`
}

func hashPass(salt, pass string) string {
	h := sha256.Sum256([]byte(salt + pass))
	return hex.EncodeToString(h[:])
}

func (a *AuthConfig) SetPassword(pass string) {
	a.Salt = sys.RandHex(8)
	a.PassHash = hashPass(a.Salt, pass)
}

func (a *AuthConfig) CheckPass(user, pass string) bool {
	if user != a.Username {
		return false
	}
	want := a.PassHash
	got := hashPass(a.Salt, pass)
	return subtle.ConstantTimeCompare([]byte(want), []byte(got)) == 1
}

// SMSConfig: whether AndroidWrt handles short messages. On a build with SMS turned off (cellular/sms.go) that includes turning
// it on in the phone process after every boot.
type SMSConfig struct {
	Enabled bool `json:"enabled"`
}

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

type FwRedirect struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Enabled  bool     `json:"enabled"`
	Proto    []string `json:"proto"`    // tcp / udp
	SrcIP    []string `json:"srcIp"`    // only from these external addresses / subnets; empty = any
	SrcDPort string   `json:"srcDport"` // external port or range: 8080 / 8000-8100
	DestIP   string   `json:"destIp"`   // internal IPv4 address (the last known one when DestMAC is set)
	DestMAC  string   `json:"destMac"`  // when set, forward to whatever address this client currently has
	DestPort string   `json:"destPort"` // internal port; empty = same as the external port
}

type FirewallConfig struct {
	SynFlood    bool         `json:"synFlood"`
	DropInvalid bool         `json:"dropInvalid"`
	Zones       []FwZone     `json:"zones"`
	Rules       []FwRule     `json:"rules"`
	Redirects   []FwRedirect `json:"redirects"` // port forwards
}

type UPnPRule struct {
	Action   string `json:"action"`   // allow | deny
	ExtPorts string `json:"extPorts"` // 1024-65535
	IntAddr  string `json:"intAddr"`  // client subnet, 0.0.0.0/0 = any
	IntPorts string `json:"intPorts"`
	Comment  string `json:"comment"`
}

type UPnPConfig struct {
	Enabled        bool       `json:"enabled"`
	EnableUPnP     bool       `json:"enableUpnp"`
	EnableNATPMP   bool       `json:"enableNatpmp"`
	AllowPrivate   bool       `json:"allowPrivate"` // keep mapping when the uplink address is private (carrier NAT)
	SecureMode     bool       `json:"secureMode"`   // clients may only map ports to their own address
	NotifyInterval int        `json:"notifyInterval"`
	Port           int        `json:"port"` // SOAP/HTTP
	UUID           string     `json:"uuid"`
	Rules          []UPnPRule `json:"rules"`
}

type DDNSService struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	Enabled       bool   `json:"enabled"`
	Provider      string `json:"provider"` // cloudflare | aliyun | dnspod | duckdns | custom
	Domain        string `json:"domain"`   // host name to update, e.g. home.example.com
	Zone          string `json:"zone"`     // registered domain (example.com); empty = derived from Domain
	Username      string `json:"username"` // AccessKey ID (aliyun) / SecretId (dnspod) / custom [USERNAME]
	Password      string `json:"password"` // API token / secret / DuckDNS token / custom [PASSWORD]
	UpdateURL     string `json:"updateUrl"`
	IPv6          bool   `json:"ipv6"`     // AAAA record
	IPSource      string `json:"ipSource"` // web | interface
	IPURL         string `json:"ipUrl"`    // web: address echo service; empty = built-in list
	Interface     string `json:"interface"`
	CheckInterval int    `json:"checkInterval"` // minutes
	ForceInterval int    `json:"forceInterval"` // hours; 0 = only on change
	ViaProxy      bool   `json:"viaProxy"`      // reach the provider through the local socks proxy
}

type LiteUpdateConfig struct {
	Source   string `json:"source"`   // manifest URL; empty = the official one
	Auto     bool   `json:"auto"`     // install new versions automatically (checked once a day)
	ViaProxy bool   `json:"viaProxy"` // fetch through the local socks proxy
}

// SIMCard is one SIM slot as the telephony framework reports it
type SIMCard struct {
	Slot        int    `json:"slot"`
	State       string `json:"state"` // READY | ABSENT | PIN_REQUIRED | … (TelephonyManager.getSimState)
	SubID       int    `json:"subId"` // -1: no active subscription in this slot
	Name        string `json:"name"`
	Carrier     string `json:"carrier"`
	Numeric     string `json:"numeric"` // mcc+mnc of the SIM
	ICCID       string `json:"iccid"`
	Number      string `json:"number"`
	Embedded    bool   `json:"embedded"`
	Roaming     bool   `json:"roaming"` // data roaming allowed
	DataEnabled bool   `json:"dataEnabled"`
	Default     bool   `json:"default"` // the default data SIM
}

type SIMInfo struct {
	Slots     int       `json:"slots"` // active modem count: 1 on a single-SIM device
	DataSubID int       `json:"dataSubId"`
	SIMs      []SIMCard `json:"sims"`
}

// APN is one row of the telephony provider's carriers table
type APN struct {
	ID              int64  `json:"id"` // 0 = new
	Name            string `json:"name"`
	APN             string `json:"apn"`
	User            string `json:"user"`
	Password        string `json:"password"`
	AuthType        int    `json:"authType"` // -1 unset, 0 none, 1 PAP, 2 CHAP, 3 PAP or CHAP
	Type            string `json:"type"`     // default,mms,supl,…
	Protocol        string `json:"protocol"` // IP | IPV6 | IPV4V6
	RoamingProtocol string `json:"roamingProtocol"`
	Proxy           string `json:"proxy"`
	Port            string `json:"port"`
	MMSC            string `json:"mmsc"`
	MMSProxy        string `json:"mmsProxy"`
	MMSPort         string `json:"mmsPort"`
	Server          string `json:"server"`
	MVNOType        string `json:"mvnoType"` // "" | spn | imsi | gid | iccid
	MVNOMatch       string `json:"mvnoMatch"`
}

type APNList struct {
	Numeric   string `json:"numeric"`
	Preferred int64  `json:"preferred"` // -1: none
	APNs      []APN  `json:"apns"`
}

// DataPlan is the allowance of one SIM, keyed by ICCID so it follows the card between slots and devices
type DataPlan struct {
	ICCID    string `json:"iccid"`
	Limit    int64  `json:"limit"`    // bytes per cycle; 0 = no limit
	Warn     int    `json:"warn"`     // percent of the limit that raises a warning; 0 = off
	CycleDay int    `json:"cycleDay"` // day of the month a cycle starts (1-31; past the month's end = its last day)
	CutOff   bool   `json:"cutOff"`   // turn mobile data off when the limit is reached
}

// Config is the top-level config
type Config struct {
	PanelPort    int              `json:"panelPort"`
	ActiveNodeID string           `json:"activeNodeId"`
	Nodes        []Node           `json:"nodes"`
	DNS          DNSConfig        `json:"dns"`
	Routing      RoutingConfig    `json:"routing"`
	APInterface  string           `json:"apInterface"` // auto or a specific interface name
	Intercept    string           `json:"intercept"`   // interception backend: auto | tproxy | vpn (proxy/intercept.go)
	TproxyPort   int              `json:"tproxyPort"`
	SocksPort    int              `json:"socksPort"`
	Enabled      bool             `json:"enabled"` // transparent proxy master switch
	IPv6         bool             `json:"ipv6"`
	LogLevel     string           `json:"logLevel"` // xray loglevel
	Auth         AuthConfig       `json:"auth"`
	System       SystemConfig     `json:"system"`
	SSH          SSHConfig        `json:"ssh"`
	Firewall     FirewallConfig   `json:"firewall"`
	UPnP         UPnPConfig       `json:"upnp"`
	DDNS         []DDNSService    `json:"ddns"`
	LiteUpdate   LiteUpdateConfig `json:"liteUpdate"`
	DataPlans    []DataPlan       `json:"dataPlans"` // per SIM (cellular/cellular.go)
	SMS          SMSConfig        `json:"sms"`       // cellular/sms.go

	// The following mirror luci-app-passwall
	Proxy         ProxyGlobal    `json:"proxy"`
	ShuntRules    []ShuntRule    `json:"shuntRules"`
	Shunt         ShuntConfig    `json:"shunt"`
	Rules         RuleLists      `json:"rules"`
	ACL           []ACLRule      `json:"acl"`
	Forwarding    Forwarding     `json:"forwarding"`
	Subscriptions []Subscription `json:"subscriptions"`
}

func (c *Config) LiteSource() string {
	if s := strings.TrimSpace(c.LiteUpdate.Source); s != "" {
		return s
	}
	return DefaultLiteSource
}
