// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).

package network

import (
	"encoding/json"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/AndroidWrt/core/reborn/internal/httpx"
	"github.com/AndroidWrt/core/reborn/internal/netutil"
	"github.com/AndroidWrt/core/reborn/internal/sys"
)

// WANConfig configures Type-C / USB Ethernet WAN and LAN modes.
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

func DefaultWAN() *WANConfig {
	return &WANConfig{
		Role: "auto", Proto: "dhcp", Iface: "auto",
		LANSubnet: "192.168.42.1/24", MTU: 1500,
	}
}

func LoadWAN() *WANConfig {
	w := DefaultWAN()
	if b, err := os.ReadFile(sys.NetctlPath); err == nil {
		json.Unmarshal(b, w)
	}
	return w
}

func SaveWAN(w *WANConfig) error {
	b, _ := json.MarshalIndent(w, "", "  ")
	os.MkdirAll(sys.EtcDir, 0755)
	return sys.WriteAtomic(sys.NetctlPath, b, 0600) // contains the PPPoE password
}

const typecDataRole = "/sys/class/typec/port0/data_role"

type NetctlState struct {
	WAN          *WANConfig   `json:"wan"`
	DataRole     string       `json:"dataRole"`     // current host/device
	USBNetIfaces []string     `json:"usbNetIfaces"` // detected USB Ethernet interfaces
	EthAddr      string       `json:"ethAddr"`      // current address of the WAN interface
	Switchable   bool         `json:"switchable"`   // whether typec is switchable
	EthPort      EthPortState `json:"ethPort"`      // built-in Ethernet port
}

func CurrentDataRole() string {
	b, err := os.ReadFile(typecDataRole)
	if err != nil {
		return "unknown"
	}
	s := string(b)
	// Of the form "host [device]"; the bracketed value is the current one.
	l := strings.Index(s, "[")
	r := strings.Index(s, "]")
	if l >= 0 && r > l {
		return s[l+1 : r]
	}
	return strings.TrimSpace(s)
}

// DetectUSBNet returns candidate USB Ethernet interfaces (excluding built-in ports).
func DetectUSBNet() []string {
	var out []string
	built := map[string]bool{"lo": true, "wlan0": true, "swlan0": true, "p2p0": true, "dummy0": true}
	if p := EthPort(); p != "" {
		built[p] = true
	}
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

func GetNetctlState() NetctlState {
	w := LoadWAN()
	st := NetctlState{WAN: w, DataRole: CurrentDataRole(), USBNetIfaces: DetectUSBNet(), EthPort: GetEthPortState()}
	if _, err := os.Stat(typecDataRole); err == nil {
		if b, err := os.ReadFile("/sys/class/typec/port0/port_type"); err == nil && strings.Contains(string(b), "dual") {
			st.Switchable = true
		}
	}
	iface := w.Iface
	if iface == "auto" {
		if u := DetectUSBNet(); len(u) > 0 {
			iface = u[0]
		}
	}
	if iface != "" && iface != "auto" {
		st.EthAddr = netutil.IfaceAddr(iface)
	}
	return st
}

// SetDataRole tries to switch the USB data role (host/device).
func SetDataRole(role string) error {
	if err := os.WriteFile(typecDataRole, []byte(role), 0644); err == nil {
		return nil
	}
	otg := "/sys/devices/virtual/host_notify/usb_otg/mode"
	val := "HOST"
	if role == "device" {
		val = "PERIPHER"
	}
	return os.WriteFile(otg, []byte(val), 0644)
}

// ApplyWAN configures WAN from config (dhcp/static/pppoe). With execute=false it only validates / dry-runs.
func ApplyWAN(w *WANConfig, execute bool) (string, map[string]interface{}, error) {
	iface := w.Iface
	if iface == "auto" {
		u := DetectUSBNet()
		if len(u) == 0 {
			return "", nil, sys.Cerr("no_usb_nic", "")
		}
		iface = u[0]
	}
	params := map[string]interface{}{"iface": iface, "proto": w.Proto}
	if !execute {
		return "wan_validated", params, nil
	}

	sys.Run("/system/bin/ip", "addr", "flush", "dev", iface)
	sys.Run("/system/bin/ip", "link", "set", iface, "up")
	if w.MTU > 0 {
		sys.Run("/system/bin/ip", "link", "set", iface, "mtu", sys.Itoa(w.MTU))
	}

	switch w.Proto {
	case "static":
		if w.IP == "" {
			return "", nil, sys.Cerr("static_ip_required", "")
		}
		cidr := w.IP
		if !strings.Contains(cidr, "/") && w.Netmask != "" {
			cidr = w.IP + "/" + maskToPrefix(w.Netmask)
		}
		if out, err := sys.Run("/system/bin/ip", "addr", "add", cidr, "dev", iface); err != nil {
			return "", nil, sys.Cerr("set_ip_failed", strings.TrimSpace(err.Error()+" "+out))
		}
		if w.Gateway != "" {
			sys.Run("/system/bin/ip", "route", "del", "default")
			sys.Run("/system/bin/ip", "route", "add", "default", "via", w.Gateway, "dev", iface)
		}
		return "wan_static_up", params, nil

	case "pppoe":
		if w.PPPoEUser == "" {
			return "", nil, sys.Cerr("pppoe_user_required", "")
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

func startDHCP(iface string) error {
	if _, err := os.Stat("/system/bin/dhcptool"); err == nil {
		if _, err := sys.Run("/system/bin/dhcptool", iface); err == nil {
			return nil
		}
	}
	udhcpc := filepath.Join(sys.BinDir, "udhcpc")
	if _, err := os.Stat(udhcpc); err == nil {
		out, err := sys.Run(udhcpc, "-i", iface, "-f", "-q", "-n")
		if err != nil {
			return sys.Cerr("dhcp_failed", strings.TrimSpace(err.Error()+" "+out))
		}
		return nil
	}
	return sys.Cerr("no_dhcp_client", "")
}

func startPPPoE(iface string, w *WANConfig) error {
	args := []string{
		"plugin", "rp-pppoe.so", "nic-" + iface,
		"user", w.PPPoEUser, "password", w.PPPoEPass,
		"noauth", "defaultroute", "persist", "maxfail", "0",
		"lcp-echo-interval", "20", "lcp-echo-failure", "3",
	}
	out, err := sys.Run("/system/bin/pppd", args...)
	if err != nil {
		return sys.Cerr("pppd_failed", strings.TrimSpace(err.Error()+" "+out))
	}
	return nil
}

func maskToPrefix(mask string) string {
	ip := net.ParseIP(mask).To4()
	if ip == nil {
		return "24"
	}
	ones, _ := net.IPv4Mask(ip[0], ip[1], ip[2], ip[3]).Size()
	return sys.Itoa(ones)
}

func HNetctl(w http.ResponseWriter, r *http.Request) {
	httpx.OK(w, GetNetctlState())
}

func HNetctlApply(w http.ResponseWriter, r *http.Request) {
	var in struct {
		WAN     WANConfig `json:"wan"`
		Execute bool      `json:"execute"` // must be explicitly true to actually execute (prevents accidentally cutting off ADB)
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		httpx.FailCode(w, 400, "bad_request", err.Error())
		return
	}
	SaveWAN(&in.WAN)

	if in.Execute {
		role := map[string]string{"wan": "host", "lan": "device"}[in.WAN.Role]
		if role != "" {
			if err := SetDataRole(role); err != nil {
				httpx.FailCode(w, 500, "role_switch_failed", err.Error())
				return
			}
		}
	}

	code, params, err := ApplyWAN(&in.WAN, in.Execute)
	if err != nil {
		httpx.FailErr(w, 500, "apply_failed", err)
		return
	}
	httpx.Result(w, code, params)
}
