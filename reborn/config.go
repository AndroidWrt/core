package main

import (
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// Install root directory (on the device)
const Base = "/data/androidwrt"

var (
	BinDir   = filepath.Join(Base, "bin")
	ShareDir = filepath.Join(Base, "share")
	RunDir   = filepath.Join(Base, "run")
	LogDir   = filepath.Join(Base, "log")
	// User config lives under etc/ (the equivalent of OpenWrt's /etc/config) and can be read and written directly over SSH / SFTP
	EtcDir     = filepath.Join(Base, "etc")
	CfgPath    = filepath.Join(EtcDir, "config.json")
	oldCfgPath = filepath.Join(Base, "config.json") // legacy location, migrated on startup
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

// Config is the top-level config
type Config struct {
	PanelPort    int            `json:"panelPort"`
	ActiveNodeID string         `json:"activeNodeId"`
	Nodes        []Node         `json:"nodes"`
	DNS          DNSConfig      `json:"dns"`
	Routing      RoutingConfig  `json:"routing"`
	APInterface  string         `json:"apInterface"` // auto or a specific interface name
	Intercept    string         `json:"intercept"`   // interception backend: auto | tproxy | vpn (intercept.go)
	TproxyPort   int            `json:"tproxyPort"`
	SocksPort    int            `json:"socksPort"`
	Enabled      bool           `json:"enabled"` // transparent proxy master switch
	IPv6         bool           `json:"ipv6"`
	LogLevel     string         `json:"logLevel"` // xray loglevel
	Auth         AuthConfig     `json:"auth"`
	System       SystemConfig   `json:"system"`
	SSH          SSHConfig      `json:"ssh"`
	Firewall     FirewallConfig `json:"firewall"`

	// The following mirror luci-app-passwall
	Proxy         ProxyGlobal    `json:"proxy"`
	ShuntRules    []ShuntRule    `json:"shuntRules"`
	Shunt         ShuntConfig    `json:"shunt"`
	Rules         RuleLists      `json:"rules"`
	ACL           []ACLRule      `json:"acl"`
	Forwarding    Forwarding     `json:"forwarding"`
	Subscriptions []Subscription `json:"subscriptions"`
}

var (
	cfgMu sync.RWMutex
	cfg   *Config
)

func defaultConfig() *Config {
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
		Firewall:    defaultFirewall(),
		APInterface: "auto",
		Intercept:   "auto",
		TproxyPort:  12345,
		SocksPort:   1080,
		Enabled:     false,
		IPv6:        false,
		LogLevel:    "warning",
	}
}

// cfgStamp records the config file state at this process's last read/write, used to detect external edits
var cfgStamp struct {
	mod  time.Time
	size int64
}

func stampLocked() {
	if st, err := os.Stat(CfgPath); err == nil {
		cfgStamp.mod, cfgStamp.size = st.ModTime(), st.Size()
	}
}

func loadConfig() *Config {
	cfgMu.Lock()
	defer cfgMu.Unlock()
	os.MkdirAll(EtcDir, 0755)
	for _, m := range [][2]string{{oldCfgPath, CfgPath}, {oldNetctlPath, NetctlPath}} {
		if _, err := os.Stat(m[1]); os.IsNotExist(err) && os.Rename(m[0], m[1]) == nil {
			os.Chmod(m[1], 0600)
			log.Printf("config: moved %s to %s", m[0], m[1])
		}
	}
	c := defaultConfig()
	b, err := os.ReadFile(CfgPath)
	if err == nil {
		_ = json.Unmarshal(b, c)
	}
	stampLocked()
	// Fill in missing defaults
	if c.PanelPort == 0 {
		c.PanelPort = 9000
	}
	if c.TproxyPort == 0 {
		c.TproxyPort = 12345
	}
	if c.SocksPort == 0 {
		c.SocksPort = 1080
	}
	if c.DNS.ListenPort == 0 {
		c.DNS.ListenPort = 5335
	}
	if c.LogLevel == "" {
		c.LogLevel = "warning"
	}
	if c.System.Hostname == "" {
		c.System.Hostname = "AndroidWrt"
	}
	if c.System.Lang == "" {
		c.System.Lang = "auto"
	}
	if c.SSH.Port == 0 {
		c.SSH.Port = 22
	}
	if !interModes[c.Intercept] {
		c.Intercept = "auto"
	}
	migrateProxy(c)
	normalizeLists(c)
	// Default auth admin/admin
	if c.Auth.Username == "" || c.Auth.PassHash == "" {
		c.Auth.Username = "admin"
		setPassword(&c.Auth, "admin")
	}
	cfg = c
	return c
}

func getConfig() *Config {
	cfgMu.RLock()
	defer cfgMu.RUnlock()
	return cfg
}

func saveConfig(c *Config) error {
	cfgMu.Lock()
	defer cfgMu.Unlock()
	normalizeLists(c)
	cfg = c
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	os.MkdirAll(EtcDir, 0755)
	tmp := CfgPath + ".tmp"
	// Contains the password hash and node credentials; readable by root only
	if err := os.WriteFile(tmp, b, 0600); err != nil {
		return err
	}
	if err := os.Rename(tmp, CfgPath); err != nil {
		return err
	}
	stampLocked()
	return nil
}

// applyConfig makes a freshly loaded config take effect as a whole (after a manual edit, backup restore or reset)
func applyConfig(c *Config) {
	sshApply(c)
	fwApply(c, true)
	if err := reconcile(c); err != nil {
		log.Printf("config: apply failed: %v", err)
	}
}

// watchConfig reloads etc/config.json after it is edited by hand (SSH / SFTP), the equivalent of OpenWrt's reload_config.
// If the file is not valid JSON, the running config is kept until the next edit.
func watchConfig() {
	for range time.Tick(2 * time.Second) {
		st, err := os.Stat(CfgPath)
		if err != nil {
			continue
		}
		cfgMu.Lock()
		same := st.ModTime().Equal(cfgStamp.mod) && st.Size() == cfgStamp.size
		if !same {
			cfgStamp.mod, cfgStamp.size = st.ModTime(), st.Size()
		}
		cfgMu.Unlock()
		if same {
			continue
		}
		b, err := os.ReadFile(CfgPath)
		var probe map[string]json.RawMessage
		if err == nil {
			err = json.Unmarshal(b, &probe)
		}
		if err != nil {
			log.Printf("config: %s changed but cannot be parsed, keeping the running configuration: %v", CfgPath, err)
			continue
		}
		log.Printf("config: %s changed on disk, reloading", CfgPath)
		applyConfig(loadConfig())
	}
}
