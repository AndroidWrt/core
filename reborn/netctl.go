package main

import (
	"encoding/json"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// Type-C / WAN config (the equivalent of OpenWrt's /etc/config/network)
var (
	NetctlPath    = filepath.Join(EtcDir, "network.json")
	oldNetctlPath = filepath.Join(Base, "netctl.json")
)

// WANConfig Type-C / WAN config
type WANConfig struct {
	Role      string `json:"role"`      // auto|wan|lan
	Proto     string `json:"proto"`     // dhcp|static|pppoe
	Iface     string `json:"iface"`     // WAN physical interface (auto detects a USB Ethernet adapter)
	IP        string `json:"ip"`        // static
	Netmask   string `json:"netmask"`   // static
	Gateway   string `json:"gateway"`   // static
	DNS       string `json:"dns"`       // static
	PPPoEUser string `json:"pppoeUser"` // pppoe
	PPPoEPass string `json:"pppoePass"` // pppoe
	LANSubnet string `json:"lanSubnet"` // lan mode subnet, e.g. 192.168.42.1/24
	MTU       int    `json:"mtu"`
}

func defaultWAN() *WANConfig {
	return &WANConfig{
		Role: "auto", Proto: "dhcp", Iface: "auto",
		LANSubnet: "192.168.42.1/24", MTU: 1500,
	}
}

func loadWAN() *WANConfig {
	w := defaultWAN()
	if b, err := os.ReadFile(NetctlPath); err == nil {
		json.Unmarshal(b, w)
	}
	return w
}

func saveWAN(w *WANConfig) error {
	b, _ := json.MarshalIndent(w, "", "  ")
	os.MkdirAll(EtcDir, 0755)
	return writeAtomic(NetctlPath, b, 0600) // contains the PPPoE password
}

// typec sysfs nodes
const typecDataRole = "/sys/class/typec/port0/data_role"

type NetctlState struct {
	WAN          *WANConfig `json:"wan"`
	DataRole     string     `json:"dataRole"`     // current host/device
	USBNetIfaces []string   `json:"usbNetIfaces"` // detected USB Ethernet interfaces
	EthAddr      string     `json:"ethAddr"`      // current address of the WAN interface
	Switchable   bool       `json:"switchable"`   // whether typec is switchable
}

func currentDataRole() string {
	b, err := os.ReadFile(typecDataRole)
	if err != nil {
		return "unknown"
	}
	s := string(b)
	// Of the form "host [device]"; the bracketed value is the current one
	l := strings.Index(s, "[")
	r := strings.Index(s, "]")
	if l >= 0 && r > l {
		return s[l+1 : r]
	}
	return strings.TrimSpace(s)
}

// detectUSBNet returns candidate USB Ethernet interfaces (built-in ones excluded)
func detectUSBNet() []string {
	var out []string
	built := map[string]bool{"lo": true, "wlan0": true, "swlan0": true, "p2p0": true, "dummy0": true}
	ifaces, _ := net.Interfaces()
	for _, in := range ifaces {
		n := in.Name
		if built[n] || strings.HasPrefix(n, "rmnet") || strings.HasPrefix(n, "ccmni") ||
			strings.HasPrefix(n, "ifb") || strings.HasPrefix(n, "sit") || strings.HasPrefix(n, "ip6") ||
			strings.HasPrefix(n, "ip_vti") || strings.HasPrefix(n, "epdg") || strings.HasPrefix(n, "dummy") {
			continue
		}
		if strings.HasPrefix(n, "eth") || strings.HasPrefix(n, "usb") || strings.HasPrefix(n, "ncm") || strings.HasPrefix(n, "rndis") {
			out = append(out, n)
		}
	}
	return out
}

func getNetctlState() NetctlState {
	w := loadWAN()
	st := NetctlState{WAN: w, DataRole: currentDataRole(), USBNetIfaces: detectUSBNet()}
	// Switchable if the typec node exists and port_type is dual
	if _, err := os.Stat(typecDataRole); err == nil {
		if b, err := os.ReadFile("/sys/class/typec/port0/port_type"); err == nil && strings.Contains(string(b), "dual") {
			st.Switchable = true
		}
	}
	iface := w.Iface
	if iface == "auto" {
		if u := detectUSBNet(); len(u) > 0 {
			iface = u[0]
		}
	}
	if iface != "" && iface != "auto" {
		st.EthAddr = ifaceAddr(iface)
	}
	return st
}

// setDataRole tries to switch the USB data role (host/device)
func setDataRole(role string) error {
	// Prefer writing typec data_role
	if err := os.WriteFile(typecDataRole, []byte(role), 0644); err == nil {
		return nil
	}
	// Fallback: OTG enable node (some MTK platforms)
	otg := "/sys/devices/virtual/host_notify/usb_otg/mode"
	val := "HOST"
	if role == "device" {
		val = "PERIPHER"
	}
	return os.WriteFile(otg, []byte(val), 0644)
}

// applyWAN configures WAN from config (dhcp/static/pppoe). With execute=false it only validates / dry-runs.
// Returns a result code and params for the frontend to translate.
func applyWAN(w *WANConfig, execute bool) (string, map[string]interface{}, error) {
	iface := w.Iface
	if iface == "auto" {
		u := detectUSBNet()
		if len(u) == 0 {
			return "", nil, cerr("no_usb_nic", "")
		}
		iface = u[0]
	}
	params := map[string]interface{}{"iface": iface, "proto": w.Proto}
	if !execute {
		return "wan_validated", params, nil
	}

	// Clear the interface's old addresses first
	run("/system/bin/ip", "addr", "flush", "dev", iface)
	run("/system/bin/ip", "link", "set", iface, "up")
	if w.MTU > 0 {
		run("/system/bin/ip", "link", "set", iface, "mtu", itoa(w.MTU))
	}

	switch w.Proto {
	case "static":
		if w.IP == "" {
			return "", nil, cerr("static_ip_required", "")
		}
		cidr := w.IP
		if !strings.Contains(cidr, "/") && w.Netmask != "" {
			cidr = w.IP + "/" + maskToPrefix(w.Netmask)
		}
		if out, err := run("/system/bin/ip", "addr", "add", cidr, "dev", iface); err != nil {
			return "", nil, cerr("set_ip_failed", strings.TrimSpace(err.Error()+" "+out))
		}
		if w.Gateway != "" {
			run("/system/bin/ip", "route", "del", "default")
			run("/system/bin/ip", "route", "add", "default", "via", w.Gateway, "dev", iface)
		}
		return "wan_static_up", params, nil

	case "pppoe":
		if w.PPPoEUser == "" {
			return "", nil, cerr("pppoe_user_required", "")
		}
		if err := startPPPoE(iface, w); err != nil {
			return "", nil, err
		}
		return "wan_pppoe_started", params, nil

	default: // dhcp
		if err := startDHCP(iface); err != nil {
			return "", nil, err
		}
		return "wan_dhcp_ok", params, nil
	}
}

// startDHCP starts DHCP on the interface. Android has no dhclient, so several methods are tried.
func startDHCP(iface string) error {
	// Method 1: Android dhcptool (present on some models)
	if _, err := os.Stat("/system/bin/dhcptool"); err == nil {
		if _, err := run("/system/bin/dhcptool", iface); err == nil {
			return nil
		}
	}
	// Method 2: bundled udhcpc (shipped with the package)
	udhcpc := filepath.Join(BinDir, "udhcpc")
	if _, err := os.Stat(udhcpc); err == nil {
		out, err := run(udhcpc, "-i", iface, "-f", "-q", "-n")
		if err != nil {
			return cerr("dhcp_failed", strings.TrimSpace(err.Error()+" "+out))
		}
		return nil
	}
	return cerr("no_dhcp_client", "")
}

// startPPPoE dials with pppd + the rp-pppoe plugin
func startPPPoE(iface string, w *WANConfig) error {
	args := []string{
		"plugin", "rp-pppoe.so", "nic-" + iface,
		"user", w.PPPoEUser, "password", w.PPPoEPass,
		"noauth", "defaultroute", "persist", "maxfail", "0",
		"lcp-echo-interval", "20", "lcp-echo-failure", "3",
	}
	out, err := run("/system/bin/pppd", args...)
	if err != nil {
		return cerr("pppd_failed", strings.TrimSpace(err.Error()+" "+out))
	}
	return nil
}

func maskToPrefix(mask string) string {
	ip := net.ParseIP(mask).To4()
	if ip == nil {
		return "24"
	}
	ones, _ := net.IPv4Mask(ip[0], ip[1], ip[2], ip[3]).Size()
	return itoa(ones)
}

// ---- HTTP handlers ----

func hNetctl(w http.ResponseWriter, r *http.Request) {
	ok(w, getNetctlState())
}

func hNetctlApply(w http.ResponseWriter, r *http.Request) {
	var in struct {
		WAN     WANConfig `json:"wan"`
		Execute bool      `json:"execute"` // must be explicitly true to actually execute (prevents accidentally cutting off ADB)
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		failCode(w, 400, "bad_request", err.Error())
		return
	}
	saveWAN(&in.WAN)

	// Role switch
	if in.Execute {
		role := map[string]string{"wan": "host", "lan": "device"}[in.WAN.Role]
		if role != "" {
			if err := setDataRole(role); err != nil {
				failCode(w, 500, "role_switch_failed", err.Error())
				return
			}
		}
	}

	code, params, err := applyWAN(&in.WAN, in.Execute)
	if err != nil {
		failErr(w, 500, "apply_failed", err)
		return
	}
	result(w, code, params)
}
