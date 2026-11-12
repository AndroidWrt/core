// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).

package services

import (
	"encoding/json"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/AndroidWrt/core/reborn/internal/config"
	"github.com/AndroidWrt/core/reborn/internal/firewall"
	"github.com/AndroidWrt/core/reborn/internal/httpx"
	"github.com/AndroidWrt/core/reborn/internal/netutil"
	"github.com/AndroidWrt/core/reborn/internal/sys"
)

// UPnP IGD + PCP/NAT-PMP (mirrors miniupnpd / luci-app-upnp, "Services → UPnP IGD & PCP/NAT-PMP").
// Clients on the lan side open ports on the uplink themselves; every map is a DNAT in the nat chain AWRT_UPNP,
// which the firewall's wan dispatch chain (AWRT_PRE) jumps to after the static port forwards. The chain is replaced
// atomically with iptables-restore --noflush, so adding a map never rebuilds the rest of the firewall.
//
//   upnp_igd.go  SSDP discovery + device description + SOAP control (WANIPConnection:1)
//   upnp_pmp.go  NAT-PMP (RFC 6886) and PCP MAP (RFC 6887) on UDP 5351

const (
	upnpMaxMaps    = 256 // hard cap against a misbehaving client
	upnpMaxLeaseNP = 86400
)

// UPnPMap is one active port map
type UPnPMap struct {
	Proto   string `json:"proto"` // tcp | udp
	ExtPort int    `json:"extPort"`
	IntIP   string `json:"intIp"`
	IntPort int    `json:"intPort"`
	Desc    string `json:"desc"`
	Expires int64  `json:"expires"` // unix seconds; 0 = until removed
	By      string `json:"by"`      // upnp | natpmp | pcp
}

func (m UPnPMap) expired(now time.Time) bool { return m.Expires != 0 && now.Unix() >= m.Expires }

// UPnP error codes (UPnP IGD WANIPConnection:1 §2.5); NAT-PMP / PCP translate them to their own result codes
const (
	upnpOK             = 0
	upnpInvalidArgs    = 402
	upnpActionFailed   = 501
	upnpNotAuthorized  = 606
	upnpNoSuchEntry    = 714
	upnpConflict       = 718
	upnpNoPortMapsLeft = 728
)

var upnpErrText = map[int]string{
	401: "Invalid Action", upnpInvalidArgs: "Invalid Args", upnpActionFailed: "Action Failed", upnpNotAuthorized: "Action not authorized",
	713: "SpecifiedArrayIndexInvalid", upnpNoSuchEntry: "NoSuchEntryInArray", 716: "WildCardNotPermittedInExtPort",
	upnpConflict: "ConflictInMappingEntry", 726: "RemoteHostOnlySupportsWildcard", upnpNoPortMapsLeft: "NoPortMapsAvailable",
}

var upnp struct {
	sync.Mutex
	cfg      config.UPnPConfig
	maps     []UPnPMap // insertion order = GetGenericPortMappingEntry index
	epoch    time.Time // NAT-PMP / PCP epoch
	applyErr string
	srv      *upnpServer
	static   func() []config.FwRedirect // static port forwards, checked for conflicts
	restore  func(text string) error
}

func init() {
	upnp.static = func() []config.FwRedirect { return config.Get().Firewall.Redirects }
	upnp.restore = func(text string) error {
		cmd := exec.Command("/system/bin/iptables-restore", "-w", "--noflush")
		cmd.Stdin = strings.NewReader(text)
		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("iptables-restore: %v %s", err, strings.TrimSpace(string(out)))
		}
		return nil
	}
}

func upnpLeasePath() string { return filepath.Join(sys.RunDir, "upnp.leases") }

// ---- Access control ----

// aclRange parses an ACL port spec ("1024-65535", "80", "0-65535"; 0 is allowed as the lower bound)
func aclRange(spec string) (lo, hi int, ok bool) {
	m := firewall.RePortRange.FindStringSubmatch(strings.TrimSpace(spec))
	if m == nil {
		return 0, 0, false
	}
	fmt.Sscanf(m[1], "%d", &lo)
	hi = lo
	if m[2] != "" {
		fmt.Sscanf(m[2], "%d", &hi)
	}
	return lo, hi, lo <= hi && hi <= 65535
}

func inPortRange(spec string, p int) bool {
	lo, hi, ok := aclRange(spec)
	return ok && p >= lo && p <= hi
}

func inSubnet(cidr string, ip net.IP) bool {
	if cidr == "" || cidr == "0.0.0.0/0" {
		return true
	}
	if !strings.Contains(cidr, "/") {
		cidr += "/32"
	}
	_, n, err := net.ParseCIDR(cidr)
	return err == nil && n.Contains(ip)
}

// upnpAllowed walks the ACL top to bottom like miniupnpd's perm rules; no match = deny
func upnpAllowed(rules []config.UPnPRule, ext int, ip net.IP, intPort int) bool {
	for _, r := range rules {
		if inPortRange(r.ExtPorts, ext) && inSubnet(r.IntAddr, ip) && inPortRange(r.IntPorts, intPort) {
			return r.Action == "allow"
		}
	}
	return false
}

// staticConflict reports whether a static port forward already owns proto/port
func staticConflict(rs []config.FwRedirect, proto string, port int) bool {
	for _, r := range rs {
		if !r.Enabled {
			continue
		}
		lo, hi, ok := firewall.PortRange(r.SrcDPort)
		if !ok || port < lo || port > hi {
			continue
		}
		for _, p := range r.Proto {
			if p == proto {
				return true
			}
		}
	}
	return false
}

// ---- Map store (callers hold upnp.Mutex) ----

func findMap(proto string, ext int) int {
	for i, m := range upnp.maps {
		if m.Proto == proto && m.ExtPort == ext {
			return i
		}
	}
	return -1
}

// upnpAddLocked validates and stores a map requested by client. exact: the external port must be the requested one
// (UPnP AddPortMapping); otherwise another free port in the allowed range is chosen (NAT-PMP, PCP, AddAnyPortMapping).
func upnpAddLocked(m UPnPMap, client net.IP, exact bool) (UPnPMap, int) {
	if m.Proto != "tcp" && m.Proto != "udp" || m.IntPort < 1 || m.IntPort > 65535 || m.ExtPort < 0 || m.ExtPort > 65535 {
		return m, upnpInvalidArgs
	}
	ip := net.ParseIP(m.IntIP).To4()
	if ip == nil {
		return m, upnpInvalidArgs
	}
	if upnp.cfg.SecureMode && !ip.Equal(client.To4()) {
		return m, upnpNotAuthorized
	}
	m.IntIP = ip.String()
	usable := func(ext int) int {
		if ext < 1 || !upnpAllowed(upnp.cfg.Rules, ext, ip, m.IntPort) {
			return upnpNotAuthorized
		}
		if staticConflict(upnp.static(), m.Proto, ext) {
			return upnpConflict
		}
		if i := findMap(m.Proto, ext); i >= 0 && upnp.maps[i].IntIP != m.IntIP {
			return upnpConflict // owned by another client
		}
		return upnpOK
	}
	if m.ExtPort == 0 {
		m.ExtPort = m.IntPort
	}
	code := usable(m.ExtPort)
	if code != upnpOK && !exact {
		for p, tries := m.ExtPort, 0; tries < 65535; tries++ {
			if p++; p > 65535 {
				p = 1024
			}
			if usable(p) == upnpOK {
				m.ExtPort, code = p, upnpOK
				break
			}
		}
	}
	if code != upnpOK {
		return m, code
	}
	if i := findMap(m.Proto, m.ExtPort); i >= 0 {
		upnp.maps[i] = m // the same client renews / changes its own map
		return m, upnpOK
	}
	if len(upnp.maps) >= upnpMaxMaps {
		return m, upnpNoPortMapsLeft
	}
	upnp.maps = append(upnp.maps, m)
	return m, upnpOK
}

// upnpDeleteLocked removes a map; in secure mode only its owner may
func upnpDeleteLocked(proto string, ext int, client net.IP) int {
	i := findMap(proto, ext)
	if i < 0 {
		return upnpNoSuchEntry
	}
	if client != nil && upnp.cfg.SecureMode && upnp.maps[i].IntIP != client.To4().String() {
		return upnpNotAuthorized
	}
	upnp.maps = append(upnp.maps[:i], upnp.maps[i+1:]...)
	return upnpOK
}

func upnpSweepLocked(now time.Time) bool {
	kept := upnp.maps[:0]
	for _, m := range upnp.maps {
		if !m.expired(now) {
			kept = append(kept, m)
		}
	}
	changed := len(kept) != len(upnp.maps)
	upnp.maps = kept
	return changed
}

// upnpRestoreText is the iptables-restore input that replaces AWRT_UPNP with the current maps
func upnpRestoreText(maps []UPnPMap) string {
	var b strings.Builder
	b.WriteString("*nat\n:" + firewall.ChainUPnP + " - [0:0]\n-F " + firewall.ChainUPnP + "\n")
	for _, m := range maps {
		fmt.Fprintf(&b, "-A %s -p %s --dport %d -j DNAT --to-destination %s:%d\n", firewall.ChainUPnP, m.Proto, m.ExtPort, m.IntIP, m.IntPort)
	}
	b.WriteString("COMMIT\n")
	return b.String()
}

// upnpSyncLocked pushes the maps to iptables and the lease file
func upnpSyncLocked() {
	if sys.EuidRoot() {
		if err := upnp.restore(upnpRestoreText(upnp.maps)); err != nil {
			upnp.applyErr = err.Error()
			log.Printf("upnp: %v", err)
		} else {
			upnp.applyErr = ""
		}
	}
	b, _ := json.Marshal(upnp.maps)
	sys.WriteAtomic(upnpLeasePath(), b, 0600)
}

// upnpExternalIP is the uplink's IPv4 address; private is true behind carrier NAT (100.64/10, RFC 1918)
var upnpExternalIP = func() (net.IP, bool) {
	_, addr := netutil.DetectUplink()
	ip, _, err := net.ParseCIDR(addr)
	if err != nil || ip.To4() == nil {
		return nil, false
	}
	_, cgn, _ := net.ParseCIDR("100.64.0.0/10")
	return ip.To4(), ip.IsPrivate() || cgn.Contains(ip)
}

// upnpReachable says whether new maps make sense (with a private uplink address they cannot be reached from outside)
func upnpReachable() bool {
	ip, private := upnpExternalIP()
	return ip != nil && (!private || upnp.cfg.AllowPrivate)
}

// ---- Lifecycle ----

// UPnPApply starts / stops the services for this config. Turning it off removes every map.
func UPnPApply(c *config.Config) {
	upnp.Lock()
	defer upnp.Unlock()
	if upnp.srv != nil && reflect.DeepEqual(upnp.cfg, c.UPnP) {
		return // unchanged: keep the listeners (saving other settings must not re-announce the gateway)
	}
	upnp.cfg = c.UPnP
	if upnp.srv != nil {
		upnp.srv.close()
		upnp.srv = nil
	}
	if !c.UPnP.Enabled || (!c.UPnP.EnableUPnP && !c.UPnP.EnableNATPMP) {
		if len(upnp.maps) > 0 || sys.Exists(upnpLeasePath()) {
			upnp.maps = nil
			upnpSyncLocked()
			os.Remove(upnpLeasePath())
		}
		return
	}
	if upnp.epoch.IsZero() {
		upnp.epoch = time.Now()
		if b, err := os.ReadFile(upnpLeasePath()); err == nil {
			json.Unmarshal(b, &upnp.maps)
		}
	}
	upnpSweepLocked(time.Now())
	upnpSyncLocked()
	srv, err := startUPnPServer(c.UPnP, c.System.Hostname, c.PanelPort)
	if err != nil {
		upnp.applyErr = err.Error()
		log.Printf("upnp: %v", err)
	}
	upnp.srv = srv
}

// UPnPWatch expires leases every 15 seconds
func UPnPWatch() {
	for range time.Tick(15 * time.Second) {
		upnp.Lock()
		if upnpSweepLocked(time.Now()) {
			upnpSyncLocked()
		}
		upnp.Unlock()
	}
}

// UPnPActive tells the firewall whether to hook AWRT_UPNP into its wan dispatch chain
func UPnPActive(c *config.Config) bool {
	return c.UPnP.Enabled && (c.UPnP.EnableUPnP || c.UPnP.EnableNATPMP)
}

// ---- Validation & HTTP ----

func ValidateUPnP(u *config.UPnPConfig) error {
	if u.Port < 1 || u.Port > 65535 || u.NotifyInterval < 10 || u.NotifyInterval > 86400 {
		return fmt.Errorf("port / notify interval")
	}
	for _, r := range u.Rules {
		if r.Action != "allow" && r.Action != "deny" || !firewall.ReFwName.MatchString(r.Comment) && r.Comment != "" {
			return fmt.Errorf("rule %q", r.Comment)
		}
		for _, p := range []string{r.ExtPorts, r.IntPorts} {
			if _, _, ok := aclRange(p); !ok {
				return fmt.Errorf("rule %q: ports %q", r.Comment, p)
			}
		}
		if r.IntAddr != "" && !strings.Contains(r.IntAddr, "/") && net.ParseIP(r.IntAddr) == nil {
			return fmt.Errorf("rule %q: address %q", r.Comment, r.IntAddr)
		}
		if strings.Contains(r.IntAddr, "/") {
			if _, _, err := net.ParseCIDR(r.IntAddr); err != nil {
				return fmt.Errorf("rule %q: address %q", r.Comment, r.IntAddr)
			}
		}
	}
	return nil
}

func HUPnP(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost {
		var in config.UPnPConfig
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			httpx.FailCode(w, 400, "bad_request", err.Error())
			return
		}
		if err := ValidateUPnP(&in); err != nil {
			httpx.FailErr(w, 400, "bad_request", err)
			return
		}
		c := config.Get()
		if in.UUID == "" {
			in.UUID = c.UPnP.UUID
		}
		c.UPnP = in
		if err := config.Save(c); err != nil {
			httpx.FailCode(w, 500, "save_failed", err.Error())
			return
		}
		UPnPApply(c)
		if err := firewall.Apply(c, true); err != nil {
			httpx.FailErr(w, 500, "apply_failed", err)
			return
		}
		httpx.Result(w, "saved_applied", nil)
		return
	}
	c := config.Get()
	ext, private := upnpExternalIP()
	names := netutil.ReadLeases()
	upnp.Lock()
	maps := append([]UPnPMap(nil), upnp.maps...)
	applyErr, running := upnp.applyErr, upnp.srv != nil
	upnp.Unlock()
	sort.SliceStable(maps, func(i, j int) bool { return maps[i].ExtPort < maps[j].ExtPort })
	type row struct {
		UPnPMap
		Host string `json:"host"`
	}
	rows := []row{}
	macOf := map[string]string{}
	for _, cl := range firewall.LanClients(lanDevices()) {
		macOf[cl.IP] = cl.MAC
	}
	for _, m := range maps {
		rows = append(rows, row{m, names[strings.ToLower(macOf[m.IntIP])]})
	}
	extStr := ""
	if ext != nil {
		extStr = ext.String()
	}
	httpx.OK(w, map[string]interface{}{"config": c.UPnP, "maps": rows, "externalIp": extStr, "private": private,
		"running": running, "error": applyErr})
}

func lanDevices() []string {
	lan, _ := firewall.ZoneDevices()
	return lan
}

// HUPnPDelete removes maps from the panel: one (proto + extPort) or all
func HUPnPDelete(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Proto   string `json:"proto"`
		ExtPort int    `json:"extPort"`
		All     bool   `json:"all"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		httpx.FailCode(w, 400, "bad_request", err.Error())
		return
	}
	upnp.Lock()
	if in.All {
		upnp.maps = nil
	} else if upnpDeleteLocked(in.Proto, in.ExtPort, nil) != upnpOK {
		upnp.Unlock()
		httpx.FailCode(w, 404, "bad_request", "no such map")
		return
	}
	upnpSyncLocked()
	upnp.Unlock()
	httpx.Result(w, "applied", nil)
}
