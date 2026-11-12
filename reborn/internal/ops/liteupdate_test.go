// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).

package ops

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AndroidWrt/core/reborn/internal/config"
	"github.com/AndroidWrt/core/reborn/internal/platform"
	"github.com/AndroidWrt/core/reborn/internal/sys"
)

type fakePlat struct {
	platform.AndroidRoot
	agent platform.AgentStatus
}

func (f *fakePlat) Agent() platform.AgentStatus { return f.agent }

func TestParseManifest(t *testing.T) {
	sha := strings.Repeat("ab", 32)
	m, err := parseManifest([]byte(`{"versionCode":3,"versionName":"1.2.0","url":"androidwrt-lite-1.2.0.apk","sha256":"`+strings.ToUpper(sha)+`","size":10}`),
		"https://dl.example.com/lite/androidwrt-lite.json")
	if err != nil {
		t.Fatal(err)
	}
	if m.URL != "https://dl.example.com/lite/androidwrt-lite-1.2.0.apk" || m.SHA256 != sha {
		t.Errorf("relative url / sha: %+v", m)
	}
	m, err = parseManifest([]byte(`{"versionCode":3,"url":"https://cdn.example.net/a.apk","sha256":"`+sha+`","size":10}`), "https://dl.example.com/x.json")
	if err != nil || m.URL != "https://cdn.example.net/a.apk" {
		t.Errorf("absolute url: %+v %v", m, err)
	}
	for name, body := range map[string]string{
		"no version":  `{"url":"a.apk","sha256":"` + sha + `","size":10}`,
		"short sha":   `{"versionCode":3,"url":"a.apk","sha256":"abcd","size":10}`,
		"no size":     `{"versionCode":3,"url":"a.apk","sha256":"` + sha + `"}`,
		"huge":        fmt.Sprintf(`{"versionCode":3,"url":"a.apk","sha256":"%s","size":%d}`, sha, liteMaxSize+1),
		"file scheme": `{"versionCode":3,"url":"file:///sdcard/evil.apk","sha256":"` + sha + `","size":10}`,
		"no url":      `{"versionCode":3,"sha256":"` + sha + `","size":10}`,
		"not json":    `<html>`,
	} {
		if _, err := parseManifest([]byte(body), "https://dl.example.com/x.json"); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestInstalledVersionParsing(t *testing.T) {
	out := "package:org.androidwrt.core.debug versionCode:99\npackage:org.androidwrt.core versionCode:7\n"
	if v := pmListVersion(out, platform.LitePkg); v != 7 {
		t.Errorf("pm list: %d", v)
	}
	if v := pmListVersion("package:org.androidwrt.core.debug versionCode:99\n", platform.LitePkg); v != 0 {
		t.Errorf("prefix package taken: %d", v)
	}
	// Android 8 has no --show-versioncode: dumpsys, where the package section follows other packages' entries
	ds := "Packages:\n  Package [com.android.shell] (1a2b):\n    versionCode=28 minSdk=28 targetSdk=28\n" +
		"  Package [org.androidwrt.core] (3c4d):\n    userId=10123\n    versionCode=5 minSdk=26 targetSdk=30\n"
	if v := dumpsysVersion(ds, platform.LitePkg); v != 5 {
		t.Errorf("dumpsys: %d", v)
	}
	if v := dumpsysVersion("Unable to find package: org.androidwrt.core\n", platform.LitePkg); v != 0 {
		t.Errorf("missing package: %d", v)
	}
}

// liteServer serves a manifest and an APK; the manifest can lie about the APK
func liteServer(t *testing.T, apk []byte, manifest func(sha string, size int) string) *httptest.Server {
	h := sha256.Sum256(apk)
	mux := http.NewServeMux()
	mux.HandleFunc("/r/lite.json", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, manifest(hex.EncodeToString(h[:]), len(apk)))
	})
	mux.HandleFunc("/r/lite-2.apk", func(w http.ResponseWriter, r *http.Request) { w.Write(apk) })
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func withLiteStubs(t *testing.T) (installed *[]byte, notified *int) {
	installed, notified = new([]byte), new(int)
	oldInst, oldNotify, oldTmp := pmInstall, liteNotify, liteTmp
	liteTmp = filepath.Join(t.TempDir(), "update.apk")
	pmInstall = func(p string) error {
		b, err := os.ReadFile(p)
		*installed = b
		return err
	}
	liteNotify = func() { *notified++ }
	t.Cleanup(func() { pmInstall, liteNotify, liteTmp = oldInst, oldNotify, oldTmp })
	return
}

func codeOf(err error) string {
	var ce *sys.CodedErr
	if errors.As(err, &ce) {
		return ce.Code
	}
	return ""
}

func TestLiteUpdate(t *testing.T) {
	apk := []byte("PK\x03\x04 pretend this is an apk")
	ok := func(sha string, size int) string {
		return fmt.Sprintf(`{"versionCode":2,"versionName":"1.1.0","url":"lite-2.apk","sha256":"%s","size":%d}`, sha, size)
	}
	srv := liteServer(t, apk, ok)
	c := &config.Config{LiteUpdate: config.LiteUpdateConfig{Source: srv.URL + "/r/lite.json"}}

	installed, notified := withLiteStubs(t)
	m, err := liteCheck(c)
	if err != nil || m.VersionCode != 2 || m.URL != srv.URL+"/r/lite-2.apk" {
		t.Fatalf("check: %+v %v", m, err)
	}
	if err := liteInstall(c, m, 2); codeOf(err) != "up_to_date" || *installed != nil {
		t.Errorf("same version: %v, installed %d bytes", err, len(*installed))
	}
	if err := liteInstall(c, m, 1); err != nil || string(*installed) != string(apk) || *notified != 1 {
		t.Fatalf("install: %v, installed %q, notified %d", err, *installed, *notified)
	}
	if _, err := os.Stat(liteTmp); !os.IsNotExist(err) {
		t.Errorf("downloaded APK left behind: %v", err)
	}

	// The manifest's checksum or size does not match what is served: nothing is installed
	for name, mf := range map[string]func(string, int) string{
		"sha":    func(_ string, size int) string { return ok(strings.Repeat("0", 64), size) },
		"size":   func(sha string, size int) string { return ok(sha, size-1) },
		"bigger": func(sha string, size int) string { return ok(sha, size+1) },
	} {
		installed, notified := withLiteStubs(t)
		s := liteServer(t, apk, mf)
		cc := &config.Config{LiteUpdate: config.LiteUpdateConfig{Source: s.URL + "/r/lite.json"}}
		m, err := liteCheck(cc)
		if err != nil {
			t.Fatalf("%s: check %v", name, err)
		}
		if err := liteInstall(cc, m, 1); codeOf(err) != "update_failed" || *installed != nil || *notified != 0 {
			t.Errorf("%s: %v, installed %d bytes, notified %d", name, err, len(*installed), *notified)
		}
	}

	// pm refuses (e.g. signed with another key): an error, no restart of the app
	_, notified = withLiteStubs(t)
	pmInstall = func(string) error { return sys.Cerr("update_failed", "INSTALL_FAILED_UPDATE_INCOMPATIBLE") }
	if err := liteInstall(c, m, 1); codeOf(err) != "update_failed" || *notified != 0 {
		t.Errorf("pm failure: %v, notified %d", err, *notified)
	}
}

func TestLiteCheckErrors(t *testing.T) {
	if _, err := liteCheck(&config.Config{}); codeOf(err) != "update_source_missing" {
		t.Errorf("no source: %v", err)
	}
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()
	if _, err := liteCheck(&config.Config{LiteUpdate: config.LiteUpdateConfig{Source: srv.URL + "/lite.json"}}); err == nil {
		t.Error("404 accepted")
	}
	lite.Lock()
	e := lite.err
	lite.Unlock()
	if !strings.Contains(e, "404") {
		t.Errorf("error not recorded: %q", e)
	}
}

// The HTTP side: the update slot is taken before /api/lite/install answers, a second request is refused,
// and a new source drops the manifest of the old one
func TestLiteHandlers(t *testing.T) {
	apk := []byte("PK\x03\x04 apk v2")
	srv := liteServer(t, apk, func(sha string, size int) string {
		return fmt.Sprintf(`{"versionCode":2,"versionName":"1.1.0","url":"lite-2.apk","sha256":"%s","size":%d}`, sha, size)
	})
	oldPlat, oldRoot, oldCfg, oldEtc, oldPath := platform.Current, sys.EuidRoot, config.Get(), sys.EtcDir, sys.CfgPath
	t.Cleanup(func() {
		platform.Current, sys.EuidRoot, sys.EtcDir, sys.CfgPath = oldPlat, oldRoot, oldEtc, oldPath
		config.Set(oldCfg)
		platform.InvalidateCaps()
		lite.Lock()
		lite.latest, lite.err = nil, ""
		lite.Unlock()
	})
	lite.Lock()
	lite.latest, lite.err = nil, "" // left by other tests, pointing at their closed servers
	lite.Unlock()
	sys.EtcDir = t.TempDir()
	sys.CfgPath = filepath.Join(sys.EtcDir, "config.json")
	platform.Current = &fakePlat{AndroidRoot: platform.AndroidRoot{Sys: t.TempDir()}, agent: platform.AgentStatus{Installed: true, VersionCode: 1}}
	sys.EuidRoot = func() bool { return true }
	config.Set(&config.Config{LiteUpdate: config.LiteUpdateConfig{Source: srv.URL + "/r/lite.json"}})
	platform.InvalidateCaps()

	installed, _ := withLiteStubs(t)
	release := make(chan struct{})
	pmInstall = func(p string) error {
		<-release
		b, err := os.ReadFile(p)
		*installed = b
		return err
	}
	call := func(h http.HandlerFunc, method, body string) (int, string) {
		w := httptest.NewRecorder()
		h(w, httptest.NewRequest(method, "/", strings.NewReader(body)))
		return w.Code, w.Body.String()
	}
	if code, _ := call(HLiteInstall, http.MethodGet, ""); code != 405 {
		t.Errorf("GET install: %d", code)
	}
	if code, body := call(HLiteCheck, http.MethodPost, "{}"); code != 200 || !strings.Contains(body, `"versionCode":2`) {
		t.Fatalf("check: %d %s", code, body)
	}
	lite.Lock()
	lite.err = "download: HTTP 503" // an earlier attempt failed; the manifest stays cached
	lite.Unlock()
	code, body := call(HLiteInstall, http.MethodPost, "{}")
	if code != 200 || !strings.Contains(body, `"updating"`) {
		t.Fatalf("install: %d %s", code, body)
	}
	// Answered, so already installing (the download waits on pm)
	if _, body := call(HLite, http.MethodGet, ""); !strings.Contains(body, `"installing":true`) {
		t.Errorf("not installing right after the answer: %s", body)
	}
	if code, body := call(HLiteInstall, http.MethodPost, "{}"); code != 409 || !strings.Contains(body, "update_running") {
		t.Errorf("second install: %d %s", code, body)
	}
	close(release)
	for i := 0; i < 200; i++ {
		lite.Lock()
		busy := lite.installing
		lite.Unlock()
		if !busy {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if string(*installed) != string(apk) {
		t.Fatalf("installed %q", *installed)
	}
	lite.Lock()
	e := lite.err
	lite.Unlock()
	if e != "" {
		t.Errorf("error left after a good update: %q", e)
	}

	// An invalid source is refused and keeps the manifest; a new valid one drops it
	latest := func() *liteManifest {
		lite.Lock()
		defer lite.Unlock()
		return lite.latest
	}
	if code, _ := call(HLite, http.MethodPost, `{"source":"ftp://x/y.json"}`); code != 400 || latest() == nil {
		t.Errorf("bad source: %d, latest %v", code, latest())
	}
	if code, _ := call(HLite, http.MethodPost, `{"source":"https://dl.example.com/lite.json","auto":true}`); code != 200 || latest() != nil {
		t.Errorf("new source: %d, latest %v", code, latest())
	}
	if b, _ := os.ReadFile(sys.CfgPath); !strings.Contains(string(b), "https://dl.example.com/lite.json") {
		t.Error("source not saved")
	}
}
