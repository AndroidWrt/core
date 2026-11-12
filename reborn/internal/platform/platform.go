// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).

package platform

import (
	"bufio"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/AndroidWrt/core/reborn/internal/config"
	"github.com/AndroidWrt/core/reborn/internal/httpx"
	"github.com/AndroidWrt/core/reborn/internal/netutil"
	"github.com/AndroidWrt/core/reborn/internal/sys"
)

const (
	LitePkg            = "org.androidwrt.core"
	StarterComponent   = LitePkg + "/.boot.StarterService"
	AlertComponent     = LitePkg + "/.boot.AlertReceiver"
	SmsSenderComponent = LitePkg + "/.sms.SmsSender"
	HelperClass        = LitePkg + ".helper.Helper"
	SmsPatchClass      = "sms.SmsPatch"
)

// Platform is what rebornd needs from Android beyond plain Linux (DEV.md "generic device adaptation layer").
//
//	AndroidRoot  the Lite edition on stock Android, rebornd running as root: sysfs, dumpsys, getprop, and the helper of
//	             the AndroidWrt Lite app (android/lite, run through app_process) for framework APIs such as the hotspot
//	(planned)    the full AOSP edition (separate repository): the same interface backed by its system service
//
// Everything above this layer (pages, firewall, proxy) only talks to Current.
type Platform interface {
	Name() string
	Battery() (*Battery, error)
	Cellular() (*Cellular, error)
	Reboot() error
	Hotspot() (*HotspotConfig, error)
	SetHotspot(h *HotspotConfig) (restarted bool, err error)
	Agent() AgentStatus

	// Cellular management (cellular/cellular.go)
	SIMs() (*config.SIMInfo, error)
	SetDataSIM(subID int) error
	SetMobileData(subID int, on bool) error
	SetDataRoaming(subID int, on bool) error
	APNs(subID int) (*config.APNList, error)
	SaveAPN(subID int, a *config.APN) (int64, error)
	DeleteAPN(subID int, id int64) error
	PreferAPN(subID int, id int64) error
	ResetAPNs(subID int) error
	Notify(kind, sim string, used, limit int64)

	// Short messages (cellular/sms.go)
	SMSCapable() (bool, error)
	AllowSMS(allow bool) error
	InjectSMS(body string, subID int) error
	SendSMS(id, number, body string, subID int) error
}

var Current Platform = &AndroidRoot{Sys: "/sys", AgentPkg: LitePkg}

// Battery mirrors BatteryManager / dumpsys battery
type Battery struct {
	Present    bool    `json:"present"`
	Level      int     `json:"level"`      // percent
	Status     string  `json:"status"`     // Charging | Discharging | Full | Not charging | Unknown
	Health     string  `json:"health"`     // Good | Overheat | Cold | Dead | …
	Plugged    string  `json:"plugged"`    // ac | usb | wireless | ""
	Temp       float64 `json:"temp"`       // °C
	Voltage    int     `json:"voltage"`    // mV
	Current    *int    `json:"current"`    // mA as the driver reports it (sign convention differs between vendors)
	Technology string  `json:"technology"` // Li-ion …
}

// Cellular is the serving cell of the data SIM, read from the telephony registry
type Cellular struct {
	SIM        string    `json:"sim"`        // READY | ABSENT | PIN_REQUIRED … (gsm.sim.state)
	Operator   string    `json:"operator"`   // registered network
	Registered bool      `json:"registered"` // data registration IN_SERVICE
	Roaming    bool      `json:"roaming"`
	Network    string    `json:"network"` // LTE | NR | LTE+NR (NSA) | HSPA+ …
	Bands      []int     `json:"bands"`
	Channel    int       `json:"channel"`    // EARFCN / NR-ARFCN
	Bandwidths []int     `json:"bandwidths"` // kHz per component carrier
	PCI        int       `json:"pci"`
	Level      int       `json:"level"` // 0-4 bars
	LTE        *LteSig   `json:"lte"`
	NR         *NrSig    `json:"nr"`
	Data       DataUsage `json:"data"`
}

type LteSig struct {
	RSSI  *int `json:"rssi"`  // dBm
	RSRP  *int `json:"rsrp"`  // dBm
	RSRQ  *int `json:"rsrq"`  // dB
	RSSNR *int `json:"rssnr"` // dB
}

type NrSig struct {
	RSRP *int `json:"rsrp"` // ssRsrp, dBm
	RSRQ *int `json:"rsrq"` // ssRsrq, dB
	SINR *int `json:"sinr"` // ssSinr, dB
}

// DataUsage is the traffic of the cellular interfaces since boot
type DataUsage struct {
	Rx uint64 `json:"rx"`
	Tx uint64 `json:"tx"`
}

// HotspotConfig mirrors SoftApConfiguration (API 30)
type HotspotConfig struct {
	Active       bool           `json:"active"`
	SSID         string         `json:"ssid"`
	Passphrase   string         `json:"passphrase"`
	Security     string         `json:"security"`       // open | wpa2 | wpa3 | wpa3-transition
	Band         string         `json:"band"`           // 2g | 5g | 6g | any | dual (2.4 + 5 GHz at once, bridged AP)
	Channel      int            `json:"channel"`        // 0 = automatic
	Channels     map[string]int `json:"channels"`       // dual: channel per band ("2g", "5g"), 0 = automatic
	Caps         *HotspotCaps   `json:"caps,omitempty"` // read only: what the access point can do here
	Hidden       bool           `json:"hidden"`
	MaxClients   int            `json:"maxClients"`   // 0 = no limit
	AutoShutdown bool           `json:"autoShutdown"` // turn off after a while without clients
	Blocked      []string       `json:"blocked"`      // client MAC addresses refused by the access point
}

// HotspotCaps is what the access point can do on this device
type HotspotCaps struct {
	Bands []string `json:"bands"` // 2g | 5g | 6g
	Dual  bool     `json:"dual"`  // 2.4 and 5 GHz at the same time (bridged AP: Android 12+ and driver support)
}

// AgentStatus describes the AndroidWrt Lite app (android/lite)
type AgentStatus struct {
	Helper      bool   `json:"helper"`      // helper classes usable (the installed app, or share/lite.apk)
	Installed   bool   `json:"installed"`   // installed as an app, so it starts rebornd after boot and can be updated
	Version     string `json:"version"`     // versionName reported by the helper
	VersionCode int    `json:"versionCode"` // of the installed package, 0 when not installed
	APK         string `json:"-"`           // installed base.apk
}

// ---- AndroidRoot ----

type AndroidRoot struct {
	Sys      string // sysfs root, replaced in tests
	AgentPkg string

	mu       sync.Mutex
	cellAt   time.Time
	cell     *Cellular
	cellErr  error
	agentAt  time.Time
	agentOne chan struct{} // closed once the first probe has answered
	agent    AgentStatus
	agentApk string // classpath for app_process; "" when the helper is not available
}

func (p *AndroidRoot) Name() string { return "android-root" }

func (p *AndroidRoot) Battery() (*Battery, error) {
	b, err := BatteryFromSysfs(p.Sys)
	if err == nil {
		return b, nil
	}
	if b = ParseDumpsysBattery(sys.Sh("dumpsys battery 2>/dev/null")); b != nil {
		return b, nil
	}
	return nil, sys.Cerr("no_battery", "")
}

// BatteryFromSysfs reads /sys/class/power_supply (the battery node plus whichever supply is online)
func BatteryFromSysfs(sysfs string) (*Battery, error) {
	ps := filepath.Join(sysfs, "class", "power_supply")
	bat := filepath.Join(ps, "battery")
	capStr := sys.ReadTrim(filepath.Join(bat, "capacity"))
	if capStr == "" {
		return nil, os.ErrNotExist
	}
	b := &Battery{Present: sys.ReadTrim(filepath.Join(bat, "present")) != "0"}
	b.Level, _ = strconv.Atoi(capStr)
	b.Status = sys.ReadTrim(filepath.Join(bat, "status"))
	b.Health = sys.ReadTrim(filepath.Join(bat, "health"))
	b.Technology = sys.ReadTrim(filepath.Join(bat, "technology"))
	if v, err := strconv.Atoi(sys.ReadTrim(filepath.Join(bat, "temp"))); err == nil {
		b.Temp = float64(v) / 10 // tenths of a degree
	}
	if v, err := strconv.Atoi(sys.ReadTrim(filepath.Join(bat, "voltage_now"))); err == nil {
		b.Voltage = v / 1000 // µV
	}
	if v, err := strconv.Atoi(sys.ReadTrim(filepath.Join(bat, "current_now"))); err == nil && v != 0 {
		ma := v / 1000 // µA
		b.Current = &ma
	}
	entries, _ := os.ReadDir(ps)
	for _, e := range entries {
		dir := filepath.Join(ps, e.Name())
		if e.Name() == "battery" || sys.ReadTrim(filepath.Join(dir, "online")) != "1" {
			continue
		}
		switch strings.ToLower(sys.ReadTrim(filepath.Join(dir, "type"))) {
		case "mains":
			b.Plugged = "ac"
		case "usb", "usb_dcp", "usb_cdp", "usb_aca", "usb_c", "usb_pd":
			if b.Plugged == "" {
				b.Plugged = "usb"
			}
		case "wireless":
			b.Plugged = "wireless"
		}
	}
	return b, nil
}

var (
	batteryStatus = map[string]string{"1": "Unknown", "2": "Charging", "3": "Discharging", "4": "Not charging", "5": "Full"}
	batteryHealth = map[string]string{"1": "Unknown", "2": "Good", "3": "Overheat", "4": "Dead", "5": "Over voltage", "6": "Unspecified failure", "7": "Cold"}
)

// ParseDumpsysBattery parses `dumpsys battery` ("  level: 87", "  temperature: 312", …)
func ParseDumpsysBattery(out string) *Battery {
	kv := map[string]string{}
	sc := bufio.NewScanner(strings.NewReader(out))
	for sc.Scan() {
		k, v, ok := strings.Cut(strings.TrimSpace(sc.Text()), ":")
		if ok {
			kv[strings.TrimSpace(k)] = strings.TrimSpace(v)
		}
	}
	if kv["level"] == "" {
		return nil
	}
	b := &Battery{Present: kv["present"] != "false", Status: batteryStatus[kv["status"]], Health: batteryHealth[kv["health"]], Technology: kv["technology"]}
	b.Level, _ = strconv.Atoi(kv["level"])
	if v, err := strconv.Atoi(kv["temperature"]); err == nil {
		b.Temp = float64(v) / 10
	}
	b.Voltage, _ = strconv.Atoi(kv["voltage"])
	switch {
	case kv["AC powered"] == "true":
		b.Plugged = "ac"
	case kv["USB powered"] == "true":
		b.Plugged = "usb"
	case kv["Wireless powered"] == "true":
		b.Plugged = "wireless"
	}
	return b
}

// Cellular is cached for 10 s: dumpsys takes a few hundred milliseconds and the overview polls every 5 s
func (p *AndroidRoot) Cellular() (*Cellular, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if time.Since(p.cellAt) < 10*time.Second {
		return p.cell, p.cellErr
	}
	p.cellAt = time.Now()
	p.cell, p.cellErr = nil, sys.Cerr("no_modem", "")
	sim := sys.Getprop("gsm.sim.state")
	if sim == "" && sys.Getprop("ro.telephony.default_network") == "" {
		return p.cell, p.cellErr // no telephony stack at all
	}
	c := ParseTelephonyRegistry(sys.Sh("dumpsys telephony.registry 2>/dev/null"))
	c.SIM = firstField(sim)
	if c.Operator == "" {
		c.Operator = firstField(sys.Getprop("gsm.operator.alpha"))
	}
	if c.Network == "" {
		c.Network = firstField(sys.Getprop("gsm.network.type"))
	}
	c.Data = cellularUsage()
	p.cell, p.cellErr = c, nil
	return p.cell, nil
}

// firstField takes the first SIM's value of a dual-SIM property ("READY,ABSENT" → READY)
func firstField(s string) string {
	f, _, _ := strings.Cut(s, ",")
	return strings.TrimSpace(f)
}

func cellularUsage() DataUsage {
	var u DataUsage
	b, err := os.ReadFile("/proc/net/dev")
	if err != nil {
		return u
	}
	for name, c := range netutil.ParseNetDev(string(b)) {
		if netutil.IfaceType(name) == "cellular" {
			u.Rx += c[0]
			u.Tx += c[1]
		}
	}
	return u
}

var (
	reKV      = regexp.MustCompile(`(\w+)\s*=\s*(-?\d+)`)
	reRegData = regexp.MustCompile(`mDataRegState=(\d+)`)
	reRat     = regexp.MustCompile(`getRilDataRadioTechnology=\d+\(([^)]+)\)`)
	reOper    = regexp.MustCompile(`mOperatorAlphaLong=([^,}]*)`)
	reRoam    = regexp.MustCompile(`mDataRoamingType=(\d+)|mIsDataRoamingFromRegistration=(true|false)`)
	reNrState = regexp.MustCompile(`nrState=(\w+)`)
	reChannel = regexp.MustCompile(`mChannelNumber=(-?\d+)`)
	reBands   = regexp.MustCompile(`mBands=\[([\d, ]*)\]`)
	reCellBW  = regexp.MustCompile(`mCellBandwidths=\[([\d, ]*)\]`)
	rePci     = regexp.MustCompile(`mPci=(\d+)`)
)

// unavailable is CellInfo.UNAVAILABLE (Integer.MAX_VALUE)
const unavailable = 2147483647

func sigPtr(m map[string]int, k string) *int {
	if v, ok := m[k]; ok && v != unavailable && v != -unavailable {
		return &v
	}
	return nil
}

func intList(s string) []int {
	out := []int{}
	for _, f := range strings.Split(s, ",") {
		if v, err := strconv.Atoi(strings.TrimSpace(f)); err == nil {
			out = append(out, v)
		}
	}
	return out
}

// section returns the text of "name=" up to the next "  mXxx=" line in the first phone's block
func section(dump, name string) string {
	i := strings.Index(dump, name+"=")
	if i < 0 {
		return ""
	}
	rest := dump[i+len(name)+1:]
	if j := strings.Index(rest, "\n"); j >= 0 {
		rest = rest[:j]
	}
	return rest
}

// ParseTelephonyRegistry reads the first phone of `dumpsys telephony.registry` (ServiceState / SignalStrength toString of Android 11).
// The format is not an API: every field is optional and unknown values stay empty instead of failing.
func ParseTelephonyRegistry(dump string) *Cellular {
	c := &Cellular{Bands: []int{}, Bandwidths: []int{}}
	ss := section(dump, "mServiceState")
	if m := reRegData.FindStringSubmatch(ss); m != nil {
		c.Registered = m[1] == "0" // STATE_IN_SERVICE
	}
	if m := reOper.FindStringSubmatch(ss); m != nil && m[1] != "null" {
		c.Operator = strings.TrimSpace(m[1])
	}
	if m := reRat.FindStringSubmatch(ss); m != nil {
		c.Network = m[1]
	}
	if m := reNrState.FindStringSubmatch(ss); m != nil && (m[1] == "CONNECTED") && c.Network == "LTE" {
		c.Network = "LTE+NR"
	}
	if m := reRoam.FindStringSubmatch(ss); m != nil {
		c.Roaming = (m[1] != "" && m[1] != "0") || m[2] == "true"
	}
	if m := reChannel.FindStringSubmatch(ss); m != nil {
		c.Channel, _ = strconv.Atoi(m[1])
	}
	if m := reBands.FindStringSubmatch(ss); m != nil {
		c.Bands = intList(m[1])
	}
	if m := reCellBW.FindStringSubmatch(ss); m != nil {
		c.Bandwidths = intList(m[1])
	}
	if m := rePci.FindStringSubmatch(ss); m != nil {
		c.PCI, _ = strconv.Atoi(m[1])
	}

	sig := section(dump, "mSignalStrength")
	if i := strings.Index(sig, "mLte="); i >= 0 {
		part := sig[i:]
		if j := strings.Index(part, ",mNr="); j >= 0 {
			part = part[:j]
		}
		m := kvInts(part)
		lte := &LteSig{RSSI: sigPtr(m, "rssi"), RSRP: sigPtr(m, "rsrp"), RSRQ: sigPtr(m, "rsrq"), RSSNR: sigPtr(m, "rssnr")}
		if lte.RSRP != nil {
			c.LTE = lte
			c.Level = m["level"]
		}
	}
	if i := strings.Index(sig, "mNr="); i >= 0 {
		m := kvInts(sig[i:])
		nr := &NrSig{RSRP: sigPtr(m, "ssRsrp"), RSRQ: sigPtr(m, "ssRsrq"), SINR: sigPtr(m, "ssSinr")}
		if nr.RSRP != nil {
			c.NR = nr
			if m["level"] > c.Level {
				c.Level = m["level"]
			}
		}
	}
	return c
}

func kvInts(s string) map[string]int {
	m := map[string]int{}
	for _, kv := range reKV.FindAllStringSubmatch(s, -1) {
		if _, seen := m[kv[1]]; !seen {
			m[kv[1]], _ = strconv.Atoi(kv[2])
		}
	}
	return m
}

func (p *AndroidRoot) Reboot() error {
	if out, err := sys.Run("/system/bin/svc", "power", "reboot"); err != nil {
		if out2, err2 := sys.Run("/system/bin/setprop", "sys.powerctl", "reboot"); err2 != nil {
			return sys.Cerr("reboot_failed", strings.TrimSpace(out+" "+out2))
		}
	}
	return nil
}

var reVersionCode = regexp.MustCompile(`versionCode[=:](\d+)`)

// InstalledVersionCode reads the versionCode of an installed package (0 when it is not installed).
// `pm list packages --show-versioncode` exists from Android 9; older builds fall back to dumpsys.
func InstalledVersionCode(pkg string) int {
	out, _ := sys.Run("/system/bin/pm", "list", "packages", "--show-versioncode", pkg)
	if v := PmListVersion(out, pkg); v > 0 {
		return v
	}
	out, _ = sys.Run("/system/bin/dumpsys", "package", pkg)
	return DumpsysVersion(out, pkg)
}

// PmListVersion parses "package:org.androidwrt.core versionCode:3" (pm also lists packages the name is a prefix of)
func PmListVersion(out, pkg string) int {
	for _, l := range sys.SplitNonEmpty(out) {
		if strings.HasPrefix(l, "package:"+pkg+" ") {
			if m := reVersionCode.FindStringSubmatch(l); m != nil {
				v, _ := strconv.Atoi(m[1])
				return v
			}
		}
	}
	return 0
}

// DumpsysVersion parses `dumpsys package <pkg>`: "    versionCode=3 minSdk=26 targetSdk=30" under "Package [<pkg>]"
func DumpsysVersion(out, pkg string) int {
	i := strings.Index(out, "Package ["+pkg+"]")
	if i < 0 {
		return 0
	}
	if m := reVersionCode.FindStringSubmatch(out[i:]); m != nil {
		v, _ := strconv.Atoi(m[1])
		return v
	}
	return 0
}

// Agent looks for the helper classes: the installed app first, then share/lite.apk (pushed by deploy.sh).
// The probe runs outside the lock (app_process takes a moment); concurrent callers get the previous answer meanwhile,
// or wait for the first one (right after rebornd starts there is none, and "no app" would be wrong).
func (p *AndroidRoot) Agent() AgentStatus {
	p.mu.Lock()
	if p.agentOne == nil {
		p.agentOne = make(chan struct{})
	}
	first := p.agentOne
	if time.Since(p.agentAt) < 30*time.Second {
		p.mu.Unlock()
		<-first
		p.mu.Lock()
		a := p.agent
		p.mu.Unlock()
		return a
	}
	p.agentAt = time.Now()
	p.mu.Unlock()

	a, apk := AgentStatus{}, ""
	if out, err := sys.Run("/system/bin/pm", "path", p.AgentPkg); err == nil {
		if path := strings.TrimPrefix(strings.TrimSpace(sys.FirstLine(out)), "package:"); path != "" {
			a.Installed, apk, a.APK = true, path, path
			a.VersionCode = InstalledVersionCode(p.AgentPkg)
		}
	}
	if local := filepath.Join(sys.ShareDir, "lite.apk"); apk == "" && sys.Exists(local) {
		apk = local
	}
	if apk != "" {
		if v, err := RunHelper(apk, nil, "version"); err == nil {
			a.Helper = true
			a.Version = strings.Trim(strings.TrimSpace(string(v)), `"`)
		}
	}
	p.mu.Lock()
	p.agent, p.agentApk = a, apk
	select {
	case <-first:
	default:
		close(first)
	}
	p.mu.Unlock()
	return a
}

// ---- HTTP ----

// HPlatform feeds the overview's Battery / Cellular cards and Network → Cellular
func HPlatform(w http.ResponseWriter, r *http.Request) {
	out := map[string]interface{}{"name": Current.Name(), "agent": Current.Agent()}
	if b, err := Current.Battery(); err == nil {
		out["battery"] = b
	}
	if c, err := Current.Cellular(); err == nil {
		out["cellular"] = c
	}
	httpx.OK(w, out)
}

// HReboot answers first and reboots a second later, so the panel gets the reply before the connection drops
func HReboot(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		httpx.FailCode(w, 405, "bad_request", "method")
		return
	}
	if c := GetCaps()["reboot"]; !c.OK {
		httpx.FailCode(w, 403, c.Reason, "")
		return
	}
	log.Printf("system: reboot requested from the panel")
	go func() {
		time.Sleep(time.Second)
		if err := Current.Reboot(); err != nil {
			log.Printf("system: reboot failed: %v", err)
		}
	}()
	httpx.Result(w, "rebooting", nil)
}

var (
	reMAC6       = regexp.MustCompile(`^([0-9a-fA-F]{2}[:-]){5}[0-9a-fA-F]{2}$`)
	hotspotSec   = map[string]bool{"open": true, "wpa2": true, "wpa3": true, "wpa3-transition": true}
	hotspotBands = map[string]bool{"2g": true, "5g": true, "6g": true, "any": true, "dual": true}
)

func ValidateHotspot(h *HotspotConfig) error {
	if n := len(h.SSID); n < 1 || n > 32 {
		return sys.Cerr("bad_request", "ssid")
	}
	if !hotspotSec[h.Security] || !hotspotBands[h.Band] {
		return sys.Cerr("bad_request", "security / band")
	}
	if h.Security != "open" {
		if n := len(h.Passphrase); n < 8 || n > 63 {
			return sys.Cerr("bad_passphrase", "")
		}
	}
	if h.Channel < 0 || h.Channel > 233 || h.MaxClients < 0 || h.MaxClients > 255 {
		return sys.Cerr("bad_request", "channel / max clients")
	}
	if h.Band != "dual" {
		h.Channels = map[string]int{} // per-band channels belong to the dual-band mode only
	} else {
		h.Channel = 0
		for band, ch := range h.Channels {
			if (band != "2g" && band != "5g") || ch < 0 || ch > 233 {
				return sys.Cerr("bad_request", "channels")
			}
		}
	}
	h.Caps = nil
	for i, m := range h.Blocked {
		if !reMAC6.MatchString(m) {
			return sys.Cerr("bad_request", "mac "+m)
		}
		h.Blocked[i] = strings.ToLower(sys.MacRe.Replace(m))
	}
	return nil
}

// HWireless reads / changes the hotspot configuration through the agent helper
func HWireless(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost {
		if c := GetCaps()["hotspotSet"]; !c.OK {
			httpx.FailCode(w, 403, c.Reason, "")
			return
		}
		var in HotspotConfig
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			httpx.FailCode(w, 400, "bad_request", err.Error())
			return
		}
		if in.Blocked == nil {
			in.Blocked = []string{}
		}
		if err := ValidateHotspot(&in); err != nil {
			httpx.FailErr(w, 400, "bad_request", err)
			return
		}
		restarted, err := Current.SetHotspot(&in)
		var ce *sys.CodedErr
		if errors.As(err, &ce) && ce.Code == "hotspot_restart_needed" {
			httpx.Result(w, "hotspot_restart_needed", nil) // stored; the access point keeps its old settings until toggled
			return
		}
		if err != nil {
			httpx.FailErr(w, 500, "apply_failed", err)
			return
		}
		if restarted {
			httpx.Result(w, "hotspot_restarted", nil)
		} else {
			httpx.Result(w, "saved_applied", nil)
		}
		return
	}
	h, err := Current.Hotspot()
	if err != nil {
		httpx.FailErr(w, 503, "agent_failed", err)
		return
	}
	httpx.OK(w, h)
}
