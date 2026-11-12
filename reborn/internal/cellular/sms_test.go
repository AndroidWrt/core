// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).

package cellular

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AndroidWrt/core/reborn/internal/platform"
	"github.com/AndroidWrt/core/reborn/internal/sys"
)

type smsTestPlat struct {
	platform.AndroidRoot
	capable bool
	inject  func(body string)
	allowed []bool
}

func (f *smsTestPlat) Agent() platform.AgentStatus {
	return platform.AgentStatus{Installed: true, Helper: true}
}
func (f *smsTestPlat) SMSCapable() (bool, error)            { return f.capable, nil }
func (f *smsTestPlat) AllowSMS(allow bool) error            { f.allowed = append(f.allowed, allow); return nil }
func (f *smsTestPlat) SendSMS(id, n, b string, s int) error { return nil }
func (f *smsTestPlat) InjectSMS(body string, subID int) error {
	if f.inject != nil {
		f.inject(body)
	}
	return nil
}

func smsReset(t *testing.T) string {
	t.Helper()
	oldDir, oldRun, oldSpool := sys.SMSDir, sys.RunDir, smsSpool
	t.Cleanup(func() {
		sys.SMSDir, sys.RunDir, smsSpool = oldDir, oldRun, oldSpool
		smsClear()
	})
	sys.SMSDir, sys.RunDir, smsSpool = t.TempDir(), t.TempDir(), t.TempDir()
	smsClear()
	return smsSpool
}

func smsClear() {
	sms.Lock()
	sms.loaded, sms.msgs, sms.probe, sms.probeOK = false, nil, "", false
	sms.state, sms.setupOf, sms.patch, sms.patched, sms.tries, sms.retryAt = SMSState{}, "", false, 0, 0, time.Time{}
	sms.Unlock()
}

func spoolWrite(t *testing.T, dir, name string, it spoolItem) {
	t.Helper()
	b, _ := json.Marshal(it)
	if err := os.WriteFile(filepath.Join(dir, name), b, 0600); err != nil {
		t.Fatal(err)
	}
}

func smsGet(id string) SMSMessage {
	sms.Lock()
	defer sms.Unlock()
	if m := smsFind(id); m != nil {
		return *m
	}
	return SMSMessage{}
}

func TestSMSIngest(t *testing.T) {
	dir := smsReset(t)
	sms.Lock()
	sms.loaded = true
	sms.msgs = []SMSMessage{
		{ID: "long", Dir: "out", Status: "sending", Parts: 1, Time: 1},
		{ID: "bad", Dir: "out", Status: "sending", Parts: 1, Time: 1},
		{ID: "app", Dir: "out", Status: "sending", Parts: 1, Time: 1},
	}
	sms.probe = "tok"
	sms.Unlock()

	spoolWrite(t, dir, "in-1.json", spoolItem{Kind: "in", From: "+819012345678", Body: "hello", Time: 100, SubID: 3})
	spoolWrite(t, dir, ".in-2.json", spoolItem{Kind: "in", From: "x", Body: "half written", Time: 101})
	spoolWrite(t, dir, "in-3.json", spoolItem{Kind: "in", From: "AndroidWrt", Body: smsProbeText + "tok", Time: 102})
	spoolWrite(t, dir, "in-4.json", spoolItem{Kind: "in", From: "AndroidWrt", Body: smsProbeText + "stale", Time: 103})
	spoolWrite(t, dir, "status-1.json", spoolItem{Kind: "status", ID: "long", Part: 0, Parts: 3, Result: resultOK, Time: 104})
	spoolWrite(t, dir, "status-2.json", spoolItem{Kind: "status", ID: "bad", Part: 0, Parts: 1, Result: 4, Time: 105})
	spoolWrite(t, dir, "status-3.json", spoolItem{Kind: "status", ID: "app", Part: -1, Result: -1, Detail: "SecurityException", Time: 106})
	spoolWrite(t, dir, "status-4.json", spoolItem{Kind: "status", ID: "nobody", Part: 0, Parts: 1, Result: resultOK, Time: 107})
	smsIngest(dir)

	sms.Lock()
	var in []SMSMessage
	for _, m := range sms.msgs {
		if m.Dir == "in" {
			in = append(in, m)
		}
	}
	probeOK := sms.probeOK
	sms.Unlock()
	if len(in) != 1 || in[0].Number != "+819012345678" || in[0].Body != "hello" || in[0].SubID != 3 || in[0].Read || in[0].Status != "received" {
		t.Errorf("incoming: %+v (probes must not become messages)", in)
	}
	if !probeOK {
		t.Error("the probe with the expected token was not recognized")
	}
	if m := smsGet("long"); m.Status != "sending" || m.Parts != 3 || m.Done != 1 {
		t.Errorf("one part of three sent: %+v", m)
	}
	if m := smsGet("bad"); m.Status != "failed" || m.Error != 4 {
		t.Errorf("no service: %+v", m)
	}
	if m := smsGet("app"); m.Status != "failed" || m.Error != smsErrApp {
		t.Errorf("app could not send: %+v", m)
	}
	left, _ := os.ReadDir(dir)
	if len(left) != 1 || left[0].Name() != ".in-2.json" {
		t.Errorf("spool after reading: %v (only the file being written stays)", left)
	}

	spoolWrite(t, dir, "status-5.json", spoolItem{Kind: "status", ID: "long", Part: 2, Parts: 3, Result: resultOK, Time: 108})
	spoolWrite(t, dir, "status-6.json", spoolItem{Kind: "status", ID: "long", Part: 1, Parts: 3, Result: resultOK, Time: 109})
	spoolWrite(t, dir, "status-7.json", spoolItem{Kind: "status", ID: "bad", Part: 0, Parts: 1, Result: resultOK, Time: 110})
	smsIngest(dir)
	if m := smsGet("long"); m.Status != "sent" || m.Done != 3 {
		t.Errorf("all three parts sent: %+v", m)
	}
	if m := smsGet("bad"); m.Status != "failed" {
		t.Errorf("a late result must not revive a failed message: %+v", m)
	}

	sms.Lock()
	sms.loaded, sms.msgs = false, nil
	smsLoadLocked()
	n := len(sms.msgs)
	sms.Unlock()
	if n != 4 {
		t.Errorf("reloaded %d messages, want 4", n)
	}
}

func TestSMSExpire(t *testing.T) {
	smsReset(t)
	now := time.Now()
	sms.Lock()
	sms.loaded = true
	sms.msgs = []SMSMessage{
		{ID: "old", Dir: "out", Status: "sending", Time: now.Add(-smsSendLimit - time.Second).UnixMilli()},
		{ID: "new", Dir: "out", Status: "sending", Time: now.Add(-time.Minute).UnixMilli()},
	}
	sms.Unlock()
	smsExpire(now)
	if m := smsGet("old"); m.Status != "failed" || m.Error != smsErrNoReport {
		t.Errorf("no result in time: %+v", m)
	}
	if m := smsGet("new"); m.Status != "sending" {
		t.Errorf("still within the limit: %+v", m)
	}
}

type smsFakes struct {
	plat     *smsTestPlat
	phone    int
	patched  []int
	patchErr error
	works    bool
	permOK   bool
	granted  []bool
	unlocked bool
	probes   int
}

func newSMSFakes(t *testing.T) *smsFakes {
	t.Helper()
	oldPlat, oldPerm, oldPid, oldPatch, oldWait, oldUnlocked := platform.Current, smsPermission, smsPhonePid, smsPatch, smsProbeWait, smsUnlock
	t.Cleanup(func() {
		platform.Current, smsPermission, smsPhonePid, smsPatch, smsProbeWait, smsUnlock = oldPlat, oldPerm, oldPid, oldPatch, oldWait, oldUnlocked
	})
	smsProbeWait = 300 * time.Millisecond
	f := &smsFakes{plat: &smsTestPlat{}}
	platform.Current = f.plat
	smsPhonePid = func() int { return f.phone }
	smsUnlock = func() bool { return f.unlocked }
	smsPatch = func(pid int) error {
		f.patched = append(f.patched, pid)
		return f.patchErr
	}
	smsPermission = func(grant bool) error {
		f.granted = append(f.granted, grant)
		if !f.permOK {
			return sys.Cerr("sms_permission", "hard restricted")
		}
		return nil
	}
	f.plat.inject = func(body string) {
		f.probes++
		if f.works && (f.plat.capable || len(f.patched) > 0 && f.patchErr == nil) {
			spoolWrite(t, smsSpool, "in-probe.json", spoolItem{Kind: "in", From: "AndroidWrt", Body: body, Time: 1})
		}
	}
	f.reset(t)
	return f
}

func (f *smsFakes) reset(t *testing.T) {
	smsReset(t)
	f.phone, f.patched, f.patchErr, f.works, f.permOK, f.granted, f.unlocked, f.probes = 1361, nil, nil, true, true, nil, true, 0
}

func TestSMSSetup(t *testing.T) {
	f := newSMSFakes(t)
	forced := SMSState{Send: "ok", Receive: "ok", Forced: true}

	f.plat.capable = true
	if st := smsSetup(true); st != (SMSState{Send: "ok", Receive: "ok"}) || len(f.patched) != 0 || sms.patch {
		t.Errorf("SMS on in the build: %+v, patched %v (want no patch)", st, f.patched)
	}

	f.reset(t)
	f.plat.capable = false
	if st := smsSetup(true); st != forced || len(f.patched) != 1 || f.patched[0] != 1361 || !sms.patch || sms.patched != 1361 {
		t.Errorf("SMS off in the build, patched: %+v, patched %v", st, f.patched)
	}

	f.reset(t)
	f.works = false
	if st := smsSetup(true); st.Reason != "sms_off_by_build" || st.Detail != "reception probe" || !st.retry || len(f.patched) != 1 {
		t.Errorf("patched, but the build still drops messages: %+v, patched %v", st, f.patched)
	}

	f.reset(t)
	f.unlocked = false
	if st := smsSetup(true); st != (SMSState{Forced: true, unlock: true}) || len(f.patched) != 1 || f.probes != 0 {
		t.Errorf("before the first unlock: %+v, patched %v, %d probes (want patched, no probe)", st, f.patched, f.probes)
	}

	f.reset(t)
	f.patchErr = sys.Cerr("inject_missing", "")
	if st := smsSetup(true); st.Reason != "sms_off_by_build" || !strings.Contains(st.Detail, "inject_missing") || !st.retry {
		t.Errorf("patch failed: %+v", st)
	}

	f.reset(t)
	f.phone = 0
	if st := smsSetup(true); st.Reason != "sms_off_by_build" || len(f.patched) != 0 {
		t.Errorf("no phone process: %+v, patched %v", st, f.patched)
	}

	f.reset(t)
	f.permOK = false
	if st := smsSetup(true); st.Reason != "sms_permission" || st.Detail != "hard restricted" || len(f.patched) != 0 {
		t.Errorf("permissions refused: %+v, patched %v", st, f.patched)
	}

	f.reset(t)
	if st := smsSetup(false); st.Reason != "sms_disabled" || len(f.patched) != 0 || len(f.granted) != 1 || f.granted[0] {
		t.Errorf("turned off in the settings: %+v, patched %v, grants %v (want one revoke)", st, f.patched, f.granted)
	}
}

func TestSMSSetupDue(t *testing.T) {
	f := newSMSFakes(t)
	t0 := time.Unix(1000, 0)
	setups := func() int { return len(f.granted) }

	f.plat.capable = true
	smsSetupDue(true, t0)
	f.phone = 2000
	smsSetupDue(true, t0.Add(time.Second))
	if setups() != 1 || len(f.patched) != 0 {
		t.Errorf("SMS on in the build: %d setups, patched %v (want 1, none)", setups(), f.patched)
	}

	f.reset(t)
	f.plat.capable = false
	smsSetupDue(true, t0)
	smsSetupDue(true, t0.Add(time.Second))
	f.phone = 2000
	smsSetupDue(true, t0.Add(2*time.Second))
	smsSetupDue(true, t0.Add(3*time.Second))
	if len(f.patched) != 2 || f.patched[1] != 2000 || !sms.state.Forced {
		t.Errorf("new phone process: patched %v, state %+v (want 1361 then 2000)", f.patched, sms.state)
	}

	f.reset(t)
	f.patchErr = sys.Cerr("inject_failed", "busy")
	for i, at := range []time.Duration{0, 10 * time.Second, 31 * time.Second, 62 * time.Second, 93 * time.Second, 200 * time.Second} {
		smsSetupDue(true, t0.Add(at))
		if want := []int{1, 1, 2, 3, 3, 3}[i]; len(f.patched) != want {
			t.Errorf("failed patch, check %d: %d tries, want %d", i, len(f.patched), want)
		}
	}
	f.phone = 2000
	smsSetupDue(true, t0.Add(201*time.Second))
	if len(f.patched) != 4 {
		t.Errorf("failed patch, new phone process: %d tries, want 4", len(f.patched))
	}

	f.reset(t)
	f.unlocked = false
	smsSetupDue(true, t0)
	smsSetupDue(true, t0.Add(40*time.Second))
	if f.probes != 0 || sms.state.Send != "" {
		t.Errorf("locked: %d probes, state %+v (want none, not checked)", f.probes, sms.state)
	}
	f.unlocked = true
	smsSetupDue(true, t0.Add(41*time.Second))
	smsSetupDue(true, t0.Add(42*time.Second))
	if f.probes != 1 || !sms.state.Forced || sms.state.Send != "ok" {
		t.Errorf("unlocked: %d probes, state %+v (want one probe, SMS on)", f.probes, sms.state)
	}

	f.reset(t)
	smsSetupDue(true, t0)
	smsSetupDue(false, t0.Add(time.Second))
	if len(f.granted) != 2 || f.granted[1] || sms.state.Reason != "sms_disabled" {
		t.Errorf("turned off: grants %v, state %+v", f.granted, sms.state)
	}
}

func TestSMSNumber(t *testing.T) {
	for in, want := range map[string]string{"+81 90-1234-5678": "+819012345678", "(03) 1234.5678": "0312345678", "*141#": "*141#"} {
		if got, ok := smsNumber(in); !ok || got != want {
			t.Errorf("%q: %q %v, want %q", in, got, ok, want)
		}
	}
	for _, bad := range []string{"", "+", "abc", "12345678901234567890123", "+81 90 1234 x", "1+2"} {
		if got, ok := smsNumber(bad); ok {
			t.Errorf("%q accepted as %q", bad, got)
		}
	}
}
