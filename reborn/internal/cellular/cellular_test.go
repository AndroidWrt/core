// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).

package cellular

import (
	"reflect"
	"testing"
	"time"

	"github.com/AndroidWrt/core/reborn/internal/config"
	"github.com/AndroidWrt/core/reborn/internal/platform"
	"github.com/AndroidWrt/core/reborn/internal/sys"
)

func TestCycle(t *testing.T) {
	d := func(s string) time.Time {
		x, err := time.ParseInLocation("2006-01-02", s, time.Local)
		if err != nil {
			t.Fatal(err)
		}
		return x
	}
	for _, c := range []struct {
		now        string
		day        int
		start, end string
	}{
		{"2026-10-23", 1, "2026-10-01", "2026-11-01"},
		{"2026-10-01", 1, "2026-10-01", "2026-11-01"},
		{"2026-10-23", 25, "2026-09-25", "2026-10-25"},
		{"2026-10-25", 25, "2026-10-25", "2026-11-25"},
		{"2026-01-10", 15, "2025-12-15", "2026-01-15"},
		{"2026-03-15", 31, "2026-02-28", "2026-03-31"},
		{"2026-03-31", 31, "2026-03-31", "2026-04-30"},
		{"2028-02-29", 30, "2028-02-29", "2028-03-30"},
		{"2026-02-28", 31, "2026-02-28", "2026-03-31"},
	} {
		s := cycleStart(d(c.now), c.day)
		e := cycleEnd(s, c.day)
		if s.Format("2006-01-02") != c.start || e.Format("2006-01-02") != c.end {
			t.Errorf("%s day %d: %s – %s, want %s – %s", c.now, c.day, s.Format("2006-01-02"), e.Format("2006-01-02"), c.start, c.end)
		}
	}
}

func TestCountDelta(t *testing.T) {
	f := &usageFile{Ifaces: map[string][2]uint64{}}
	if rx, tx := countDelta(f, "boot1", map[string][2]uint64{"rmnet0": {100, 10}}); rx+tx != 0 {
		t.Fatalf("first sample counted %d/%d; it is only the baseline", rx, tx)
	}
	if rx, tx := countDelta(f, "boot1", map[string][2]uint64{"rmnet0": {150, 30}, "rmnet1": {5, 1}}); rx != 55 || tx != 21 {
		t.Fatalf("delta %d/%d, want 55/21 (rmnet1 is new: all of it counts)", rx, tx)
	}
	if rx, tx := countDelta(f, "boot1", map[string][2]uint64{"rmnet0": {20, 2}, "rmnet1": {5, 1}}); rx != 20 || tx != 2 {
		t.Fatalf("recreated interface: %d/%d, want 20/2", rx, tx)
	}
	if rx, tx := countDelta(f, "boot2", map[string][2]uint64{"rmnet0": {7, 3}}); rx != 7 || tx != 3 {
		t.Fatalf("after a reboot: %d/%d, want 7/3", rx, tx)
	}
	if _, stale := f.Ifaces["rmnet1"]; stale {
		t.Fatal("counters of the previous boot kept")
	}
}

func TestUsageIface(t *testing.T) {
	for name, want := range map[string]bool{"rmnet0": true, "rmnet_data0": true, "ccmni0": true, "rmnet_ipa0": false,
		"rmnet_mhi0": false, "epdg0": false, "ccmni-lan": false, "wlan0": false, "swlan0": false} {
		if UsageIface(name) != want {
			t.Errorf("%s: %v", name, !want)
		}
	}
}

func TestPlanEvents(t *testing.T) {
	plan := config.DataPlan{Limit: 1000, Warn: 80, CutOff: true}
	su := &simUsage{}
	step := func(used uint64, p config.DataPlan, want ...string) {
		t.Helper()
		su.Rx, su.Tx = used, 0
		got := planEvents(p, su)
		if len(got) != 0 || len(want) != 0 {
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("used %d: events %v, want %v (state %+v)", used, got, want, *su)
			}
		}
	}
	step(799, plan)
	step(800, plan, "warn")
	step(900, plan)
	step(1000, plan, "limit", "cut")
	step(1200, plan)
	if !su.Cut || !su.Limited {
		t.Fatalf("state %+v", *su)
	}

	su.Cut, su.Resumed = false, true
	step(1500, plan)
	plan.Limit = 2000
	step(1500, plan)
	if su.Resumed || su.Limited {
		t.Fatalf("under the new limit but still %+v", *su)
	}
	step(2100, plan, "limit", "cut")
	plan.Limit = 5000
	step(2100, plan, "restore")

	su = &simUsage{}
	step(3000, config.DataPlan{Limit: 1000, Warn: 50}, "limit")
	if !su.Warned {
		t.Fatal("warning flag not set by the limit")
	}
	su = &simUsage{Cut: true, Limited: true}
	step(3000, config.DataPlan{}, "restore")
}

func TestValidateAPN(t *testing.T) {
	ok := config.APN{Name: "EE Internet", APN: "everywhere", Type: "default, supl", Protocol: "IPV4V6", AuthType: -1, MMSC: "http://mms/servlets/mms"}
	if err := ValidateAPN(&ok); err != nil || ok.Type != "default,supl" {
		t.Fatalf("valid APN refused: %v (%q)", err, ok.Type)
	}
	for name, a := range map[string]config.APN{
		"no name":   {APN: "x"},
		"space":     {Name: "n", APN: "every where"},
		"type":      {Name: "n", APN: "x", Type: "default;mms"},
		"protocol":  {Name: "n", APN: "x", Protocol: "IPV5"},
		"auth":      {Name: "n", APN: "x", AuthType: 4},
		"backslash": {Name: "n", APN: "x", Password: `a\:b`},
		"newline":   {Name: "n", APN: "x", User: "a\nb"},
		"mvno":      {Name: "n", APN: "x", MVNOType: "msisdn"},
	} {
		if ValidateAPN(&a) == nil {
			t.Errorf("%s accepted", name)
		}
	}
}

func TestMaskICCID(t *testing.T) {
	if got := MaskICCID("8944303771234566212"); got != "•••• 6212" {
		t.Fatal(got)
	}
}

type cellTestPlat struct {
	platform.AndroidRoot
	sims   config.SIMInfo
	calls  []string
	notify []string
}

func (f *cellTestPlat) SIMs() (*config.SIMInfo, error) {
	s := f.sims
	s.SIMs = append([]config.SIMCard{}, f.sims.SIMs...)
	return &s, nil
}

func (f *cellTestPlat) SetMobileData(subID int, on bool) error {
	f.calls = append(f.calls, map[bool]string{true: "on", false: "off"}[on])
	f.sims.SIMs[0].DataEnabled = on
	return nil
}

func (f *cellTestPlat) Notify(kind, sim string, used, limit int64) { f.notify = append(f.notify, kind) }

func TestCellularTick(t *testing.T) {
	oldPlat, oldCfg, oldRun, oldCnt, oldBoot := platform.Current, config.Get(), sys.RunDir, usageCounters, bootID
	t.Cleanup(func() {
		platform.Current, sys.RunDir, usageCounters, bootID = oldPlat, oldRun, oldCnt, oldBoot
		config.Set(oldCfg)
		usage.Lock()
		usage.f, usage.loaded = usageFile{}, false
		usage.Unlock()
		platform.DropSIMCache()
	})
	sys.RunDir = t.TempDir()
	usage.Lock()
	usage.f, usage.loaded = usageFile{}, false
	usage.Unlock()
	f := &cellTestPlat{sims: config.SIMInfo{Slots: 1, DataSubID: 10, SIMs: []config.SIMCard{
		{Slot: 0, State: "READY", SubID: 10, Name: "Test", ICCID: "8944000000000000001", DataEnabled: true, Default: true}}}}
	platform.Current = f
	platform.DropSIMCache()
	config.Set(&config.Config{DataPlans: []config.DataPlan{{ICCID: "8944000000000000001", Limit: 1000, Warn: 80, CycleDay: 1, CutOff: true}}})
	var rx uint64
	usageCounters = func() map[string][2]uint64 { return map[string][2]uint64{"rmnet0": {rx, 0}} }
	bootID = func() string { return "b1" }

	day := time.Date(2026, 10, 23, 12, 0, 0, 0, time.Local)
	tick := func(r uint64) {
		rx = r
		platform.DropSIMCache()
		cellularTick(day)
	}
	tick(5000)
	tick(5800)
	tick(6000)
	if !reflect.DeepEqual(f.calls, []string{"off"}) || !reflect.DeepEqual(f.notify, []string{"data_warn", "data_cut"}) {
		t.Fatalf("calls %v, notifications %v", f.calls, f.notify)
	}
	usage.Lock()
	su := *usage.f.SIMs["8944000000000000001"]
	usage.Unlock()
	if su.Rx != 1000 || !su.Cut || su.Cycle != "2026-10-01" {
		t.Fatalf("usage %+v", su)
	}
	day = time.Date(2026, 11, 1, 0, 5, 0, 0, time.Local)
	tick(6000)
	if !reflect.DeepEqual(f.calls, []string{"off", "on"}) {
		t.Fatalf("not turned back on in the new cycle: %v", f.calls)
	}
	usage.Lock()
	su = *usage.f.SIMs["8944000000000000001"]
	usage.Unlock()
	if su.Rx != 0 || su.Cut || su.Cycle != "2026-11-01" {
		t.Fatalf("new cycle %+v", su)
	}
}

func TestErrStatus(t *testing.T) {
	for code, want := range map[string]int{"bad_request": 400, "sim_not_ready": 400, "agent_missing": 503, "agent_failed": 503, "apply_failed": 500} {
		if got := errStatus(sys.Cerr(code, "")); got != want {
			t.Errorf("%s: %d, want %d", code, got, want)
		}
	}
}
