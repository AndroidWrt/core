// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).

package cellular

import (
	"encoding/json"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/AndroidWrt/core/reborn/internal/config"
	"github.com/AndroidWrt/core/reborn/internal/httpx"
	"github.com/AndroidWrt/core/reborn/internal/platform"
	"github.com/AndroidWrt/core/reborn/internal/sys"
)

var smsSpool = "/data/user_de/0/" + platform.LitePkg + "/files/sms"

const (
	smsMax       = 2000            // messages kept; the oldest go first
	smsMaxChars  = 1000            // characters per message sent from the panel
	smsSendLimit = 3 * time.Minute // a message with no result by then failed
	smsProbeText = "AWRT-PROBE:"   // SmsReceiver.PROBE
	smsTestText  = "AndroidWrt test message. Reception works."
	smsPhoneProc = "com.android.phone"
	// errors of our own in SMSMessage.Error; the app's results are SmsManager codes, which are positive
	smsErrApp      = -1 // the app could not hand the message to the telephony service
	smsErrNoReport = -2 // no result within smsSendLimit
)

type SMSMessage struct {
	ID     string `json:"id"`
	Dir    string `json:"dir"` // in | out
	Number string `json:"number"`
	Body   string `json:"body"`
	Time   int64  `json:"time"` // unix ms: received, or handed to the app for sending
	SubID  int    `json:"subId"`
	Read   bool   `json:"read"`
	Status string `json:"status"`          // received | sending | sent | failed
	Error  int    `json:"error,omitempty"` // failed: SmsManager result code, or smsErrApp / smsErrNoReport
	Parts  int    `json:"parts,omitempty"`
	Done   int    `json:"done,omitempty"` // parts reported sent
}

type SMSState struct {
	Send    string `json:"send"`             // ok | off | "" (not checked yet)
	Receive string `json:"receive"`          // ok | off | ""
	Forced  bool   `json:"forced"`           // the build has SMS off; AndroidWrt turned it on in the phone process
	Reason  string `json:"reason,omitempty"` // why it is off
	Detail  string `json:"detail,omitempty"`
	retry   bool
	unlock  bool
}

type spoolItem struct {
	Kind   string `json:"kind"` // in | status
	From   string `json:"from"`
	Body   string `json:"body"`
	Time   int64  `json:"time"`
	SubID  int    `json:"subId"`
	ID     string `json:"id"`
	Part   int    `json:"part"`
	Parts  int    `json:"parts"`
	Result int    `json:"result"` // Activity.RESULT_OK (-1), or an SmsManager error code
	Error  int    `json:"error"`
	Detail string `json:"detail"`
}

const resultOK = -1 // android.app.Activity.RESULT_OK

var sms struct {
	sync.Mutex
	loaded  bool
	msgs    []SMSMessage
	state   SMSState
	setupOf string
	patch   bool
	patched int
	tries   int
	retryAt time.Time
	probe   string
	probeOK bool
}

func smsPath() string { return filepath.Join(sys.SMSDir, "messages.json") }

func smsLoadLocked() {
	if sms.loaded {
		return
	}
	sms.loaded = true
	if b, err := os.ReadFile(smsPath()); err == nil {
		json.Unmarshal(b, &sms.msgs)
	}
}

func smsSaveLocked() {
	if len(sms.msgs) > smsMax {
		sms.msgs = append([]SMSMessage(nil), sms.msgs[len(sms.msgs)-smsMax:]...)
	}
	os.MkdirAll(sys.SMSDir, 0700)
	b, _ := json.Marshal(sms.msgs)
	if err := sys.WriteAtomic(smsPath(), b, 0600); err != nil {
		log.Printf("sms: saving messages: %v", err)
	}
}

func smsFind(id string) *SMSMessage {
	for i := range sms.msgs {
		if sms.msgs[i].ID == id {
			return &sms.msgs[i]
		}
	}
	return nil
}

func smsApplyLocked(it spoolItem) bool {
	switch it.Kind {
	case "in":
		if strings.HasPrefix(it.Body, smsProbeText) {
			if sms.probe != "" && it.Body == smsProbeText+sms.probe {
				sms.probeOK = true
			}
			return false
		}
		if it.Time == 0 {
			it.Time = time.Now().UnixMilli()
		}
		sms.msgs = append(sms.msgs, SMSMessage{ID: sys.RandHex(6), Dir: "in", Number: it.From, Body: it.Body, Time: it.Time,
			SubID: it.SubID, Status: "received"})
		log.Printf("sms: message received")
		return true
	case "status":
		m := smsFind(it.ID)
		if m == nil || m.Status != "sending" {
			return false
		}
		switch {
		case it.Part < 0:
			m.Status, m.Error = "failed", smsErrApp
			log.Printf("sms: sending failed in the Lite app: %s", it.Detail)
		case it.Result != resultOK:
			m.Status, m.Error = "failed", it.Result
			log.Printf("sms: sending failed (result %d, modem error %d)", it.Result, it.Error)
		default:
			if it.Parts > 0 {
				m.Parts = it.Parts
			}
			if m.Done++; m.Done >= m.Parts {
				m.Status = "sent"
				log.Printf("sms: message sent")
			}
		}
		return true
	}
	return false
}

func smsIngest(dir string) {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	var items []spoolItem
	var done []string
	for _, e := range ents {
		name := e.Name()
		if strings.HasPrefix(name, ".") || !strings.HasSuffix(name, ".json") {
			continue
		}
		p := filepath.Join(dir, name)
		var it spoolItem
		if b, err := os.ReadFile(p); err == nil && json.Unmarshal(b, &it) == nil {
			items = append(items, it)
		}
		done = append(done, p)
	}
	if len(done) == 0 {
		return
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].Time < items[j].Time })
	sms.Lock()
	smsLoadLocked()
	changed := false
	for _, it := range items {
		if smsApplyLocked(it) {
			changed = true
		}
	}
	if changed {
		smsSaveLocked()
	}
	sms.Unlock()
	for _, p := range done {
		os.Remove(p)
	}
}

func smsExpire(now time.Time) {
	sms.Lock()
	defer sms.Unlock()
	smsLoadLocked()
	changed := false
	for i := range sms.msgs {
		m := &sms.msgs[i]
		if m.Status == "sending" && now.Sub(time.UnixMilli(m.Time)) > smsSendLimit {
			m.Status, m.Error = "failed", smsErrNoReport
			changed = true
		}
	}
	if changed {
		smsSaveLocked()
	}
}

// The Android side and the timing, replaced in tests.
var (
	smsProbeWait  = 30 * time.Second
	smsRetryAfter = 30 * time.Second
	smsPermission = grantSMSPermissions
	smsPhonePid   = func() int { return platform.PidOf(smsPhoneProc) }
	smsUnlock     = platform.UserUnlocked
	smsPatch      = func(pid int) error {
		_, err := platform.InjectPatch(pid, platform.Current.Agent().APK, platform.SmsPatchClass, "com.android.internal.telephony.SMSDispatcher")
		return err
	}
)

const smsTries = 3

var smsPerms = []string{"android.permission.RECEIVE_SMS", "android.permission.SEND_SMS"}

func grantSMSPermissions(grant bool) error {
	verb := map[bool]string{true: "grant", false: "revoke"}[grant]
	var last string
	for attempt := 0; attempt < 2; attempt++ {
		last = ""
		for _, p := range smsPerms {
			if out, err := sys.Run("/system/bin/pm", verb, platform.LitePkg, p); err != nil {
				last = sys.FirstLine(out)
			}
		}
		if last == "" || !grant || attempt > 0 {
			break
		}
		if err := platform.Current.AllowSMS(true); err != nil {
			return err
		}
	}
	if last != "" {
		return sys.Cerr("sms_permission", last)
	}
	return nil
}

func smsSetup(enabled bool) SMSState {
	sms.Lock()
	sms.patch, sms.patched = false, 0
	sms.Unlock()
	if !enabled {
		smsPermission(false)
		return SMSState{Send: "off", Receive: "off", Reason: "sms_disabled"}
	}
	if err := smsPermission(true); err != nil {
		st := SMSState{Send: "off", Receive: "off", Reason: "sms_permission"}
		if ce, ok := err.(*sys.CodedErr); ok {
			st.Detail = ce.Detail
		}
		return st
	}
	capable, err := platform.Current.SMSCapable()
	if err != nil {
		return SMSState{Reason: "agent_failed", Detail: err.Error(), retry: true}
	}
	if capable {
		return SMSState{Send: "ok", Receive: "ok"}
	}
	os.Remove(filepath.Join(sys.SMSDir, "override.json"))

	pid := smsPhonePid()
	sms.Lock()
	sms.patch, sms.patched = true, pid
	sms.Unlock()
	off := SMSState{Send: "off", Receive: "off", Reason: "sms_off_by_build"}
	if pid == 0 {
		off.Detail = "no " + smsPhoneProc + " process"
		return off
	}
	if err := smsPatch(pid); err != nil {
		log.Printf("sms: turning SMS on in the phone process failed: %v", err)
		off.Detail, off.retry = err.Error(), true
		return off
	}
	if !smsUnlock() {
		log.Printf("sms: turned SMS on in the phone process; it is checked once the device is unlocked")
		return SMSState{Forced: true, unlock: true}
	}
	switch smsProbeReception() {
	case "ok":
		log.Printf("sms: this Android build has SMS turned off; turned it on in the phone process")
		return SMSState{Send: "ok", Receive: "ok", Forced: true}
	case "blocked":
		log.Printf("sms: the reception probe did not get through after turning SMS on in the phone process")
		off.Detail, off.retry = "reception probe", true
		return off
	}
	return SMSState{Send: "off", Receive: "off", Reason: "agent_failed", Detail: "reception probe", retry: true}
}

func smsProbeReception() string {
	token := sys.RandHex(8)
	sms.Lock()
	sms.probe, sms.probeOK = token, false
	sms.Unlock()
	defer func() {
		sms.Lock()
		sms.probe = ""
		sms.Unlock()
	}()
	if err := platform.Current.InjectSMS(smsProbeText+token, -1); err != nil {
		log.Printf("sms: reception probe: %v", err)
		return ""
	}
	for end := time.Now().Add(smsProbeWait); time.Now().Before(end); {
		time.Sleep(smsProbeWait / 10)
		smsIngest(smsSpool)
		sms.Lock()
		got := sms.probeOK
		sms.Unlock()
		if got {
			return "ok"
		}
	}
	return "blocked"
}

func smsKey(enabled, patch bool, phone int) string {
	k := strconv.FormatBool(enabled) + "/" + strconv.Itoa(platform.Current.Agent().VersionCode)
	if patch {
		k += "/" + strconv.Itoa(phone)
	}
	return k
}

func smsSetupDue(enabled bool, now time.Time) {
	sms.Lock()
	patch, done, tries, retryAt, st := sms.patch, sms.setupOf, sms.tries, sms.retryAt, sms.state
	sms.Unlock()
	phone := 0
	if patch {
		phone = smsPhonePid()
	}
	changed := smsKey(enabled, patch, phone) != done
	unlocked := st.unlock && smsUnlock()
	if !changed && !unlocked && !(st.retry && tries < smsTries && now.After(retryAt)) {
		return
	}
	if changed || unlocked {
		tries = 0
	}
	st = smsSetup(enabled)
	sms.Lock()
	sms.state, sms.tries, sms.retryAt = st, tries+1, now.Add(smsRetryAfter)
	sms.setupOf = smsKey(enabled, sms.patch, sms.patched)
	sms.Unlock()
}

// WatchSMS collects the app's spool every 2 s and runs the setup when it is due.
func WatchSMS() {
	for {
		if c := platform.GetCaps()["sms"]; c.OK || c.Reason == "sms_off_by_build" {
			enabled := config.Get().SMS.Enabled
			smsSetupDue(enabled, time.Now())
			if enabled {
				smsIngest(smsSpool)
				smsExpire(time.Now())
			}
		}
		time.Sleep(2 * time.Second)
	}
}

func OffByBuild() bool {
	sms.Lock()
	defer sms.Unlock()
	return sms.state.Reason == "sms_off_by_build"
}

func Unread() int {
	sms.Lock()
	defer sms.Unlock()
	smsLoadLocked()
	n := 0
	for _, m := range sms.msgs {
		if m.Dir == "in" && !m.Read {
			n++
		}
	}
	return n
}

var (
	reSMSNumber  = regexp.MustCompile(`^\+?[0-9*#]{1,20}$`)
	smsNumStrip  = strings.NewReplacer(" ", "", "-", "", "(", "", ")", "", ".", "")
)

func smsNumber(s string) (string, bool) {
	n := smsNumStrip.Replace(strings.TrimSpace(s))
	return n, reSMSNumber.MatchString(n)
}

func smsView() map[string]interface{} {
	sms.Lock()
	defer sms.Unlock()
	smsLoadLocked()
	msgs := append([]SMSMessage{}, sms.msgs...)
	sort.SliceStable(msgs, func(i, j int) bool { return msgs[i].Time < msgs[j].Time })
	return map[string]interface{}{"state": sms.state, "enabled": config.Get().SMS.Enabled, "messages": msgs}
}

func HSMS(w http.ResponseWriter, r *http.Request) {
	if c := platform.GetCaps()["sms"]; !c.OK {
		httpx.FailCode(w, 403, c.Reason, "")
		return
	}
	if r.Method != http.MethodPost {
		httpx.OK(w, smsView())
		return
	}
	var in struct {
		Action  string   `json:"action"`
		Number  string   `json:"number"`
		Body    string   `json:"body"`
		SubID   int      `json:"subId"`
		IDs     []string `json:"ids"`
		Enabled bool     `json:"enabled"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		httpx.FailCode(w, 400, "bad_request", err.Error())
		return
	}
	switch in.Action {
	case "settings":
		c := config.Get()
		c.SMS.Enabled = in.Enabled
		if err := config.Save(c); err != nil {
			httpx.FailCode(w, 500, "save_failed", err.Error())
			return
		}
	case "test":
		if err := platform.Current.InjectSMS(smsTestText, in.SubID); err != nil {
			httpx.FailErr(w, errStatus(err), "agent_failed", err)
			return
		}
	case "send":
		if !config.Get().SMS.Enabled {
			httpx.FailCode(w, 400, "sms_disabled", "")
			return
		}
		num, valid := smsNumber(in.Number)
		body := strings.TrimSpace(in.Body)
		if !valid || body == "" || utf8.RuneCountInString(body) > smsMaxChars {
			httpx.FailCode(w, 400, "bad_request", "number or text")
			return
		}
		m := SMSMessage{ID: sys.RandHex(6), Dir: "out", Number: num, Body: body, Time: time.Now().UnixMilli(), SubID: in.SubID,
			Read: true, Status: "sending", Parts: 1}
		sms.Lock()
		smsLoadLocked()
		sms.msgs = append(sms.msgs, m)
		smsSaveLocked()
		sms.Unlock()
		if err := platform.Current.SendSMS(m.ID, num, body, in.SubID); err != nil {
			sms.Lock()
			if x := smsFind(m.ID); x != nil {
				x.Status, x.Error = "failed", smsErrApp
			}
			smsSaveLocked()
			sms.Unlock()
			log.Printf("sms: handing the message to the Lite app failed: %v", err)
		}
	case "read", "delete", "deleteThread":
		ids := map[string]bool{}
		for _, id := range in.IDs {
			ids[id] = true
		}
		sms.Lock()
		smsLoadLocked()
		kept := sms.msgs[:0]
		for _, m := range sms.msgs {
			switch {
			case in.Action == "read" && m.Number == in.Number:
				m.Read = true
			case in.Action == "delete" && ids[m.ID], in.Action == "deleteThread" && m.Number == in.Number:
				continue
			}
			kept = append(kept, m)
		}
		sms.msgs = kept
		smsSaveLocked()
		sms.Unlock()
	default:
		httpx.FailCode(w, 400, "bad_request", "action")
		return
	}
	httpx.OK(w, smsView())
}
