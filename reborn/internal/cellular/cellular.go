// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).

package cellular

import (
	"encoding/json"
	"fmt"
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
	"github.com/AndroidWrt/core/reborn/internal/platform"
	"github.com/AndroidWrt/core/reborn/internal/sys"
)

var (
	reAPNName  = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)
	reAPNTypes = regexp.MustCompile(`^(\*|[a-z0-9]+(,[a-z0-9]+)*)?$`)
	apnProtos  = map[string]bool{"": true, "IP": true, "IPV6": true, "IPV4V6": true}
	mvnoTypes  = map[string]bool{"": true, "spn": true, "imsi": true, "gid": true, "iccid": true}
)

// UsageIface reports whether name is a cellular data interface whose traffic counts toward SIM usage.
func UsageIface(name string) bool {
	if strings.HasPrefix(name, "rmnet_ipa") || strings.HasPrefix(name, "rmnet_mhi") {
		return false
	}
	if strings.HasPrefix(name, "ccmni-lan") {
		return false
	}
	return strings.HasPrefix(name, "rmnet") || strings.HasPrefix(name, "ccmni")
}

// PlanFor returns the configured data plan for iccid, or sensible defaults.
func PlanFor(c *config.Config, iccid string) config.DataPlan {
	for _, p := range c.DataPlans {
		if p.ICCID == iccid {
			return p
		}
	}
	return config.DataPlan{ICCID: iccid, CycleDay: 1, Warn: 80}
}

func ValidateAPN(a *config.APN) error {
	a.Name, a.APN, a.Type = strings.TrimSpace(a.Name), strings.TrimSpace(a.APN), strings.ToLower(strings.ReplaceAll(a.Type, " ", ""))
	switch {
	case a.Name == "" || len(a.Name) > 64:
		return sys.Cerr("bad_request", "name")
	case !reAPNName.MatchString(a.APN):
		return sys.Cerr("bad_request", "apn")
	case !reAPNTypes.MatchString(a.Type):
		return sys.Cerr("bad_request", "type")
	case !apnProtos[a.Protocol] || !apnProtos[a.RoamingProtocol]:
		return sys.Cerr("bad_request", "protocol")
	case a.AuthType < -1 || a.AuthType > 3:
		return sys.Cerr("bad_request", "authType")
	case !mvnoTypes[a.MVNOType]:
		return sys.Cerr("bad_request", "mvnoType")
	}
	for _, v := range []string{a.Name, a.User, a.Password, a.Proxy, a.Port, a.MMSC, a.MMSProxy, a.MMSPort, a.Server, a.MVNOMatch} {
		// the content tool takes one argument per value: no control characters; backslashes would mix with its escaping
		if len(v) > 256 || strings.ContainsAny(v, "\\\r\n\t\x00") {
			return sys.Cerr("bad_request", "value")
		}
	}
	return nil
}

type simUsage struct {
	Cycle   string `json:"cycle"` // start date of the counted cycle, 2006-01-02
	Rx      uint64 `json:"rx"`
	Tx      uint64 `json:"tx"`
	Warned  bool   `json:"warned"`  // the warning was raised in this cycle
	Limited bool   `json:"limited"` // the limit was reached in this cycle
	Cut     bool   `json:"cut"`     // mobile data is off because of the limit (we turned it off)
	Resumed bool   `json:"resumed"` // the user turned it back on: no cut-off until the counter is under the limit again
}

type usageFile struct {
	BootID string               `json:"bootId"`
	Ifaces map[string][2]uint64 `json:"ifaces"` // last rx / tx seen per interface
	SIMs   map[string]*simUsage `json:"sims"`   // by ICCID
}

var usage struct {
	sync.Mutex
	f       usageFile
	loaded  bool
	dirty   bool
	savedAt time.Time
}

func usagePath() string { return filepath.Join(sys.RunDir, "cellular-usage.json") }

func usageLoadLocked() {
	if usage.loaded {
		return
	}
	usage.loaded = true
	if b, err := os.ReadFile(usagePath()); err == nil {
		json.Unmarshal(b, &usage.f)
	}
	if usage.f.Ifaces == nil {
		usage.f.Ifaces = map[string][2]uint64{}
	}
	if usage.f.SIMs == nil {
		usage.f.SIMs = map[string]*simUsage{}
	}
}

func usageSaveLocked() {
	b, _ := json.Marshal(usage.f)
	if err := sys.WriteAtomic(usagePath(), b, 0600); err != nil {
		log.Printf("cellular: saving usage: %v", err)
		return
	}
	usage.dirty, usage.savedAt = false, time.Now()
}

func usageOf(iccid string) *simUsage {
	su := usage.f.SIMs[iccid]
	if su == nil {
		su = &simUsage{}
		usage.f.SIMs[iccid] = su
	}
	return su
}

// countDelta returns the traffic since the last sample and remembers the counters.
func countDelta(f *usageFile, bootID string, cur map[string][2]uint64) (rx, tx uint64) {
	first := f.BootID == ""
	rebooted := !first && f.BootID != bootID
	if rebooted {
		f.Ifaces = map[string][2]uint64{}
	}
	if f.Ifaces == nil {
		f.Ifaces = map[string][2]uint64{}
	}
	f.BootID = bootID
	for name, c := range cur {
		last, seen := f.Ifaces[name]
		switch {
		case first:
		case !seen || c[0] < last[0] || c[1] < last[1]:
			rx, tx = rx+c[0], tx+c[1]
		default:
			rx, tx = rx+c[0]-last[0], tx+c[1]-last[1]
		}
		f.Ifaces[name] = c
	}
	return
}

// usageCounters and bootID are replaced in tests.
var (
	usageCounters = readUsageCounters
	bootID        = func() string { return sys.ReadTrim("/proc/sys/kernel/random/boot_id") }
)

func readUsageCounters() map[string][2]uint64 {
	out := map[string][2]uint64{}
	b, err := os.ReadFile("/proc/net/dev")
	if err != nil {
		return out
	}
	for name, c := range netutil.ParseNetDev(string(b)) {
		if UsageIface(name) {
			out[name] = [2]uint64{c[0], c[1]}
		}
	}
	return out
}

func monthDay(y int, m time.Month, day int, loc *time.Location) time.Time {
	if last := time.Date(y, m+1, 0, 0, 0, 0, 0, loc).Day(); day > last {
		day = last
	}
	return time.Date(y, m, day, 0, 0, 0, 0, loc)
}

func cycleStart(now time.Time, day int) time.Time {
	y, m, d := now.Date()
	if s := monthDay(y, m, day, now.Location()); d >= s.Day() {
		return s
	}
	return monthDay(y, m-1, day, now.Location())
}

func cycleEnd(start time.Time, day int) time.Time {
	return monthDay(start.Year(), start.Month()+1, day, start.Location())
}

func planEvents(p config.DataPlan, su *simUsage) []string {
	var ev []string
	used := su.Rx + su.Tx
	over := p.Limit > 0 && used >= uint64(p.Limit)
	warn := p.Limit > 0 && p.Warn > 0 && float64(used) >= float64(p.Limit)*float64(p.Warn)/100
	switch {
	case over && !su.Limited:
		su.Limited, su.Warned = true, true // one alert when a jump passes both thresholds
		ev = append(ev, "limit")
	case !over:
		su.Limited, su.Resumed = false, false // under the limit again: a later overrun cuts off again
	}
	if warn && !su.Warned {
		su.Warned = true
		ev = append(ev, "warn")
	} else if !warn && !over {
		su.Warned = false
	}
	want := over && p.CutOff && !su.Resumed
	if want && !su.Cut {
		su.Cut = true
		ev = append(ev, "cut")
	} else if !want && su.Cut {
		su.Cut = false
		ev = append(ev, "restore")
	}
	return ev
}

type usageAction struct {
	event string
	card  config.SIMCard
	plan  config.DataPlan
	used  uint64
}

func cellularTick(now time.Time) {
	cur := usageCounters()
	boot := bootID()
	sims, _ := platform.CachedSIMs(2 * time.Minute)
	c := config.Get()

	usage.Lock()
	usageLoadLocked()
	rx, tx := countDelta(&usage.f, boot, cur)
	if rx+tx > 0 {
		usage.dirty = true
	}
	var acts []usageAction
	if sims != nil {
		for _, card := range sims.SIMs {
			if card.SubID < 0 || card.ICCID == "" {
				continue
			}
			plan := PlanFor(c, card.ICCID)
			su := usageOf(card.ICCID)
			if cyc := cycleStart(now, plan.CycleDay).Format("2006-01-02"); su.Cycle != cyc {
				*su = simUsage{Cycle: cyc, Cut: su.Cut}
				usage.dirty = true
			}
			if card.Default {
				su.Rx, su.Tx = su.Rx+rx, su.Tx+tx
			}
			if su.Cut && card.DataEnabled {
				su.Cut, su.Resumed = false, true
				usage.dirty = true
			}
			for _, e := range planEvents(plan, su) {
				acts = append(acts, usageAction{e, card, plan, su.Rx + su.Tx})
				usage.dirty = true
			}
		}
	}
	if usage.dirty && (len(acts) > 0 || time.Since(usage.savedAt) > 2*time.Minute) {
		usageSaveLocked()
	}
	usage.Unlock()

	for _, a := range acts {
		runUsageAction(a)
	}
}

func simLabel(c config.SIMCard) string {
	if c.Name != "" {
		return c.Name
	}
	return fmt.Sprintf("SIM %d", c.Slot+1)
}

func runUsageAction(a usageAction) {
	name, used, limit := simLabel(a.card), int64(a.used), a.plan.Limit
	switch a.event {
	case "warn":
		log.Printf("cellular: %s: %s of %s used (warning at %d%%)", name, fmtBytes(a.used), fmtBytes(uint64(limit)), a.plan.Warn)
		platform.Current.Notify("data_warn", name, used, limit)
	case "limit":
		log.Printf("cellular: %s: data limit of %s reached", name, fmtBytes(uint64(limit)))
		if !a.plan.CutOff {
			platform.Current.Notify("data_limit", name, used, limit)
		}
	case "cut":
		if !a.card.DataEnabled {
			setCut(a.card.ICCID, false)
			platform.Current.Notify("data_limit", name, used, limit)
			return
		}
		if err := platform.Current.SetMobileData(a.card.SubID, false); err != nil {
			log.Printf("cellular: %s: turning mobile data off failed: %v", name, err)
			setCut(a.card.ICCID, false)
			return
		}
		platform.DropSIMCache()
		log.Printf("cellular: %s: mobile data turned off (limit reached)", name)
		platform.Current.Notify("data_cut", name, used, limit)
	case "restore":
		if err := platform.Current.SetMobileData(a.card.SubID, true); err != nil {
			log.Printf("cellular: %s: turning mobile data back on failed: %v", name, err)
			setCut(a.card.ICCID, true)
			return
		}
		platform.DropSIMCache()
		log.Printf("cellular: %s: mobile data turned back on", name)
	}
}

func setCut(iccid string, cut bool) {
	usage.Lock()
	if su := usage.f.SIMs[iccid]; su != nil {
		su.Cut = cut
		usageSaveLocked()
	}
	usage.Unlock()
}

func fmtBytes(b uint64) string {
	const unit = 1024
	if b < unit {
		return fmt.Sprintf("%d B", b)
	}
	div, exp := uint64(unit), 0
	for n := b / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.2f %ciB", float64(b)/float64(div), "KMGTPE"[exp])
}

// Watch samples the counters every 30 s; the SIM list is refreshed every 2 min.
func Watch() {
	for range time.Tick(30 * time.Second) {
		if platform.GetCaps()["cellularManage"].OK {
			cellularTick(time.Now())
		}
	}
}

type usageView struct {
	Rx         uint64 `json:"rx"`
	Tx         uint64 `json:"tx"`
	Used       uint64 `json:"used"`
	CycleStart int64  `json:"cycleStart"`
	CycleEnd   int64  `json:"cycleEnd"`
	Warned     bool   `json:"warned"`
	Limited    bool   `json:"limited"`
	Cut        bool   `json:"cut"`
	Resumed    bool   `json:"resumed"`
}

type simView struct {
	config.SIMCard
	Plan  config.DataPlan `json:"plan"`
	Usage usageView       `json:"usage"`
}

func MaskICCID(s string) string {
	if len(s) <= 4 {
		return s
	}
	return "•••• " + s[len(s)-4:]
}

func cellularView(s *config.SIMInfo, now time.Time) map[string]interface{} {
	c := config.Get()
	views := []simView{}
	usage.Lock()
	usageLoadLocked()
	for _, card := range s.SIMs {
		v := simView{SIMCard: card}
		if card.ICCID != "" {
			v.Plan = PlanFor(c, card.ICCID)
			start := cycleStart(now, v.Plan.CycleDay)
			v.Usage = usageView{CycleStart: start.Unix(), CycleEnd: cycleEnd(start, v.Plan.CycleDay).Unix()}
			if su := usage.f.SIMs[card.ICCID]; su != nil && su.Cycle == start.Format("2006-01-02") {
				v.Usage.Rx, v.Usage.Tx, v.Usage.Used = su.Rx, su.Tx, su.Rx+su.Tx
				v.Usage.Warned, v.Usage.Limited, v.Usage.Cut, v.Usage.Resumed = su.Warned, su.Limited, su.Cut, su.Resumed
			}
		}
		v.ICCID, v.Plan.ICCID = MaskICCID(card.ICCID), ""
		views = append(views, v)
	}
	usage.Unlock()
	return map[string]interface{}{"slots": s.Slots, "dataSubId": s.DataSubID, "sims": views}
}

func cellularCard(subID int) (*config.SIMCard, error) {
	s, err := platform.CachedSIMs(0)
	if err != nil {
		return nil, err
	}
	for _, c := range s.SIMs {
		if c.SubID == subID && subID >= 0 && c.ICCID != "" {
			return &c, nil
		}
	}
	return nil, sys.Cerr("bad_request", "no SIM with this subscription")
}

func errStatus(err error) int {
	if ce, ok := err.(*sys.CodedErr); ok {
		switch ce.Code {
		case "bad_request", "sim_not_ready":
			return 400
		case "agent_missing", "agent_failed":
			return 503
		}
	}
	return 500
}

func cellularGate(w http.ResponseWriter) bool {
	if c := platform.GetCaps()["cellularManage"]; !c.OK {
		httpx.FailCode(w, 403, c.Reason, "")
		return false
	}
	return true
}

func HCellular(w http.ResponseWriter, r *http.Request) {
	if !cellularGate(w) {
		return
	}
	if r.Method != http.MethodPost {
		s, err := platform.CachedSIMs(5 * time.Second)
		if err != nil {
			httpx.FailErr(w, 503, "agent_failed", err)
			return
		}
		httpx.OK(w, cellularView(s, time.Now()))
		return
	}
	var in struct {
		Action   string `json:"action"` // dataSim | data | roaming | plan | usage
		SubID    int    `json:"subId"`
		Enabled  bool   `json:"enabled"`
		Limit    int64  `json:"limit"`
		Warn     int    `json:"warn"`
		CycleDay int    `json:"cycleDay"`
		CutOff   bool   `json:"cutOff"`
		Used     int64  `json:"used"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		httpx.FailCode(w, 400, "bad_request", err.Error())
		return
	}
	card, err := cellularCard(in.SubID)
	if err != nil {
		httpx.FailErr(w, errStatus(err), "bad_request", err)
		return
	}
	switch in.Action {
	case "dataSim":
		err = platform.Current.SetDataSIM(card.SubID)
	case "data":
		if err = platform.Current.SetMobileData(card.SubID, in.Enabled); err == nil && in.Enabled {
			usage.Lock()
			usageLoadLocked()
			if su := usage.f.SIMs[card.ICCID]; su != nil && su.Cut {
				su.Cut, su.Resumed = false, true
				usageSaveLocked()
			}
			usage.Unlock()
		}
	case "roaming":
		err = platform.Current.SetDataRoaming(card.SubID, in.Enabled)
	case "plan":
		if in.Limit < 0 || in.Warn < 0 || in.Warn > 100 || in.CycleDay < 1 || in.CycleDay > 31 {
			httpx.FailCode(w, 400, "bad_request", "plan")
			return
		}
		err = savePlan(config.DataPlan{ICCID: card.ICCID, Limit: in.Limit, Warn: in.Warn, CycleDay: in.CycleDay, CutOff: in.CutOff})
	case "usage":
		if in.Used < 0 {
			httpx.FailCode(w, 400, "bad_request", "used")
			return
		}
		usage.Lock()
		usageLoadLocked()
		su := usageOf(card.ICCID)
		su.Rx, su.Tx = uint64(in.Used), 0
		usageSaveLocked()
		usage.Unlock()
	default:
		httpx.FailCode(w, 400, "bad_request", "action")
		return
	}
	if err != nil {
		httpx.FailErr(w, errStatus(err), "apply_failed", err)
		return
	}
	platform.DropSIMCache()
	cellularTick(time.Now())
	s, err := platform.CachedSIMs(0)
	if err != nil {
		httpx.FailErr(w, 503, "agent_failed", err)
		return
	}
	httpx.OK(w, cellularView(s, time.Now()))
}

func savePlan(p config.DataPlan) error {
	c := config.Get()
	old := PlanFor(c, p.ICCID)
	plans := []config.DataPlan{}
	for _, x := range c.DataPlans {
		if x.ICCID != p.ICCID {
			plans = append(plans, x)
		}
	}
	c.DataPlans = append(plans, p)
	if err := config.Save(c); err != nil {
		return sys.Cerr("save_failed", err.Error())
	}
	if old.CycleDay != p.CycleDay {
		usage.Lock()
		usageLoadLocked()
		if su := usage.f.SIMs[p.ICCID]; su != nil {
			su.Cycle = cycleStart(time.Now(), p.CycleDay).Format("2006-01-02")
			usageSaveLocked()
		}
		usage.Unlock()
	}
	return nil
}

func HAPN(w http.ResponseWriter, r *http.Request) {
	if !cellularGate(w) {
		return
	}
	if r.Method != http.MethodPost {
		id, err := strconv.Atoi(r.URL.Query().Get("subId"))
		if err != nil {
			httpx.FailCode(w, 400, "bad_request", "subId")
			return
		}
		l, err := platform.Current.APNs(id)
		if err != nil {
			httpx.FailErr(w, errStatus(err), "apply_failed", err)
			return
		}
		httpx.OK(w, l)
		return
	}
	var in struct {
		Action string     `json:"action"`
		SubID  int        `json:"subId"`
		ID     int64      `json:"id"`
		APN    config.APN `json:"apn"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		httpx.FailCode(w, 400, "bad_request", err.Error())
		return
	}
	var err error
	switch in.Action {
	case "save":
		if err = ValidateAPN(&in.APN); err != nil {
			httpx.FailErr(w, 400, "bad_request", err)
			return
		}
		_, err = platform.Current.SaveAPN(in.SubID, &in.APN)
	case "delete":
		err = platform.Current.DeleteAPN(in.SubID, in.ID)
	case "prefer":
		err = platform.Current.PreferAPN(in.SubID, in.ID)
	case "reset":
		err = platform.Current.ResetAPNs(in.SubID)
	default:
		httpx.FailCode(w, 400, "bad_request", "action")
		return
	}
	if err != nil {
		httpx.FailErr(w, errStatus(err), "apply_failed", err)
		return
	}
	l, err := platform.Current.APNs(in.SubID)
	if err != nil {
		httpx.FailErr(w, errStatus(err), "apply_failed", err)
		return
	}
	httpx.OK(w, l)
}
