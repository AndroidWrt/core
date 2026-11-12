// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).

package network

import (
	"bytes"
	"encoding/json"
	"log"
	"net"
	"net/http"
	"os"
	"regexp"
	"sort"
	"sync"
	"time"

	"github.com/AndroidWrt/core/reborn/internal/config"
	"github.com/AndroidWrt/core/reborn/internal/firewall"
	"github.com/AndroidWrt/core/reborn/internal/httpx"
	"github.com/AndroidWrt/core/reborn/internal/netutil"
	"github.com/AndroidWrt/core/reborn/internal/sys"
)

// Built-in Ethernet port whose role Android itself manages (HTC 5G Hub). The vendor's ethernet-service reads
// persist.sys.eth_tether whenever the port's link comes up: "true" shares the connection to the port (tethering type 4:
// Android's DHCP server and NAT, so the port is LAN), anything else makes it an Ethernet uplink with Android's DHCP
// client (WAN). rebornd switches by taking the link down, which ends what the old role started, setting the property
// and bringing the link back up. AOSP's own ethernet-service has no such property: elsewhere the port is always WAN.

const ethTetherProp = "persist.sys.eth_tether"

var (
	ethServiceFiles = []string{ // where the vendor's ethernet-service code may be (odexed builds keep it in the vdex)
		"/system/framework/oat/arm64/ethernet-service.vdex",
		"/system/framework/oat/arm/ethernet-service.vdex",
		"/system/framework/ethernet-service.jar",
	}
	ethPortRe   = regexp.MustCompile(`^eth\d+$`) // AOSP's default config_ethernet_iface_regex
	ethLinkWait = time.Second                    // between taking the link down and changing the role
)

// The Android side, replaced in tests.
var (
	ethTetherSupported = sync.OnceValue(func() bool {
		for _, f := range ethServiceFiles {
			if b, err := os.ReadFile(f); err == nil && bytes.Contains(b, []byte(ethTetherProp)) {
				return true
			}
		}
		return false
	})
	ethGetprop = sys.Getprop
	ethSetprop = func(k, v string) error {
		if _, err := sys.Run("/system/bin/setprop", k, v); err == nil && sys.Getprop(k) == v {
			return nil
		}
		for _, rp := range []string{"/sbin/resetprop", "/debug_ramdisk/resetprop", "/data/adb/ksu/bin/resetprop", "/data/adb/ap/bin/resetprop"} {
			if sys.Exists(rp) {
				if _, err := sys.Run(rp, "-p", k, v); err == nil && sys.Getprop(k) == v {
					return nil
				}
			}
		}
		return sys.Cerr("setprop_failed", k)
	}
	ethLink = func(iface string, up bool) error {
		state := "down"
		if up {
			state = "up"
		}
		_, err := sys.Run("/system/bin/ip", "link", "set", iface, state)
		return err
	}
	ethIfaces = func() []string {
		var out []string
		ifaces, _ := net.Interfaces()
		for _, in := range ifaces {
			if ethPortRe.MatchString(in.Name) {
				out = append(out, in.Name)
			}
		}
		sort.Strings(out)
		return out
	}
)

// EthPortState is the built-in port as the panel shows it.
type EthPortState struct {
	Supported bool   `json:"supported"`        // Android can switch this port's role
	Iface     string `json:"iface,omitempty"`  // e.g. eth0
	Mode      string `json:"mode,omitempty"`   // lan | wan
	Carrier   bool   `json:"carrier"`          // a cable with a link partner
	Speed     string `json:"speed,omitempty"`  // negotiated speed, Mb/s
	Addr      string `json:"addr,omitempty"`   // its IPv4 address (the LAN gateway, or the lease from upstream)
	Reason    string `json:"reason,omitempty"` // why it cannot be switched (an error code)
}

var ethPortMu sync.Mutex // one switch at a time

// EthPort is the port's interface: the first eth interface, on a build whose ethernet-service has the role property.
func EthPort() string {
	if !ethTetherSupported() {
		return ""
	}
	if l := ethIfaces(); len(l) > 0 {
		return l[0]
	}
	return ""
}

func ethModeOf(prop string) string {
	if prop == "true" {
		return "lan"
	}
	return "wan"
}

// EthPortZone is the firewall zone of an Ethernet interface: lan for the built-in port in LAN mode, wan otherwise.
func EthPortZone(name string) string {
	if p := EthPort(); p != "" && p == name && ethModeOf(ethGetprop(ethTetherProp)) == "lan" {
		return "lan"
	}
	return "wan"
}

func GetEthPortState() EthPortState {
	st := EthPortState{}
	if !ethTetherSupported() {
		st.Reason = "ethport_unsupported"
		return st
	}
	st.Iface = EthPort()
	if st.Iface == "" {
		st.Reason = "ethport_missing"
		return st
	}
	st.Supported = true
	st.Mode = ethModeOf(ethGetprop(ethTetherProp))
	st.Carrier = netutil.ReadSysNet(st.Iface, "carrier") == "1"
	if st.Carrier {
		st.Speed = netutil.ReadSysNet(st.Iface, "speed")
	}
	st.Addr = netutil.IfaceAddr(st.Iface)
	return st
}

// SetEthPortMode switches the port to lan or wan. Without a cable the new role starts when one is plugged in.
func SetEthPortMode(mode string) error {
	if mode != "lan" && mode != "wan" {
		return sys.Cerr("bad_request", mode)
	}
	ethPortMu.Lock()
	defer ethPortMu.Unlock()
	iface := EthPort()
	if !ethTetherSupported() {
		return sys.Cerr("ethport_unsupported", "")
	}
	if iface == "" {
		return sys.Cerr("ethport_missing", "")
	}
	want := map[string]string{"lan": "true", "wan": "false"}[mode]
	if ethModeOf(ethGetprop(ethTetherProp)) == mode {
		return nil
	}
	// Link down first, under the old value: the service then ends what the old role started.
	if err := ethLink(iface, false); err != nil {
		return sys.Cerr("link_failed", err.Error())
	}
	time.Sleep(ethLinkWait)
	err := ethSetprop(ethTetherProp, want)
	// The link comes back up either way: left down, the port would carry no role at all.
	if lerr := ethLink(iface, true); err == nil && lerr != nil {
		err = sys.Cerr("link_failed", lerr.Error())
	}
	if err != nil {
		return err
	}
	log.Printf("ethport: %s switched to %s", iface, mode)
	return nil
}

// HEthPort handles POST {mode: lan|wan}.
func HEthPort(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		httpx.FailCode(w, 405, "bad_request", "method")
		return
	}
	var in struct {
		Mode string `json:"mode"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		httpx.FailCode(w, 400, "bad_request", err.Error())
		return
	}
	if err := SetEthPortMode(in.Mode); err != nil {
		httpx.FailErr(w, 500, "apply_failed", err)
		return
	}
	go firewall.Apply(config.Get(), false) // the port changes zone with its role
	httpx.OK(w, GetEthPortState())
}
