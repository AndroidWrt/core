// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).

package ops

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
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

// Updates of the AndroidWrt Lite app (System → Software). The update source is a JSON manifest written by
// android/build.sh next to the APK:
//
//   {"versionCode": 3, "versionName": "1.2.0", "url": "androidwrt-lite-1.2.0.apk", "sha256": "…", "size": 52428800}
//
// A newer versionCode is downloaded, checked against size and SHA-256, and installed with `pm install -r` as root.
// Android itself refuses an APK signed with a different key, so a tampered manifest cannot replace the app.
// After the install the app's StarterService swaps in the new rebornd / cores and restarts rebornd (this process).

const liteMaxSize = 300 << 20

// pm reads the APK as the system server, which can always read /data/local/tmp
var liteTmp = "/data/local/tmp/androidwrt-lite-update.apk"

type liteManifest struct {
	VersionCode int    `json:"versionCode"`
	VersionName string `json:"versionName"`
	URL         string `json:"url"`
	SHA256      string `json:"sha256"`
	Size        int64  `json:"size"`
	Notes       string `json:"notes"`
}

var lite struct {
	sync.Mutex
	latest     *liteManifest
	lastCheck  int64
	err        string
	installing bool
	done, size int64 // download progress
}

// Replaced in tests
var (
	pmInstall = func(path string) error {
		out, err := sys.Run("/system/bin/pm", "install", "-r", path)
		if err != nil || !strings.Contains(out, "Success") {
			return sys.Cerr("update_failed", strings.TrimSpace(out))
		}
		return nil
	}
	liteNotify = func() {
		// MY_PACKAGE_REPLACED does the same; this covers an app that never ran since its first install
		sys.Run("/system/bin/am", "start-foreground-service", "-n", platform.StarterComponent, "--es", "reason", "update")
	}
)

var (
	reVersionCode = regexp.MustCompile(`versionCode[=:](\d+)`)
	reSHA256      = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

// installedVersionCode reads the versionCode of an installed package (0 when it is not installed).
// `pm list packages --show-versioncode` exists from Android 9; older builds fall back to dumpsys.
func installedVersionCode(pkg string) int {
	out, _ := sys.Run("/system/bin/pm", "list", "packages", "--show-versioncode", pkg)
	if v := pmListVersion(out, pkg); v > 0 {
		return v
	}
	out, _ = sys.Run("/system/bin/dumpsys", "package", pkg)
	return dumpsysVersion(out, pkg)
}

// pmListVersion parses "package:org.androidwrt.core versionCode:3" (pm also lists packages the name is a prefix of)
func pmListVersion(out, pkg string) int {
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

// dumpsysVersion parses `dumpsys package <pkg>`: "    versionCode=3 minSdk=26 targetSdk=30" under "Package [<pkg>]"
func dumpsysVersion(out, pkg string) int {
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

// parseManifest validates a manifest and resolves its APK URL against the manifest's own URL
func parseManifest(b []byte, source string) (*liteManifest, error) {
	var m liteManifest
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, fmt.Errorf("manifest: %v", err)
	}
	m.SHA256 = strings.ToLower(m.SHA256)
	if m.VersionCode < 1 || m.URL == "" || !reSHA256.MatchString(m.SHA256) || m.Size < 1 || m.Size > liteMaxSize {
		return nil, fmt.Errorf("manifest: versionCode / url / sha256 / size missing or out of range")
	}
	base, err := url.Parse(source)
	if err != nil {
		return nil, err
	}
	ref, err := url.Parse(m.URL)
	if err != nil {
		return nil, err
	}
	abs := base.ResolveReference(ref)
	if abs.Scheme != "https" && abs.Scheme != "http" {
		return nil, fmt.Errorf("manifest: apk url %q", m.URL)
	}
	m.URL = abs.String()
	return &m, nil
}

func liteCheck(c *config.Config) (*liteManifest, error) {
	src := c.LiteSource()
	if src == "" {
		return nil, sys.Cerr("update_source_missing", "")
	}
	cl := netutil.HTTPClientMaybeProxy(c.LiteUpdate.ViaProxy)
	cl.Timeout = 30 * time.Second
	resp, err := cl.Get(src)
	var m *liteManifest
	if err == nil {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		resp.Body.Close()
		if resp.StatusCode != 200 {
			err = fmt.Errorf("HTTP %d", resp.StatusCode)
		} else {
			m, err = parseManifest(b, src)
		}
	}
	lite.Lock()
	lite.lastCheck = time.Now().Unix()
	if err != nil {
		lite.err = err.Error()
	} else {
		lite.err, lite.latest = "", m
	}
	lite.Unlock()
	return m, err
}

type progressWriter struct{ n *int64 }

func (p progressWriter) Write(b []byte) (int, error) {
	lite.Lock()
	*p.n += int64(len(b))
	lite.Unlock()
	return len(b), nil
}

// liteDownload fetches the APK to dst and checks size and SHA-256
func liteDownload(c *config.Config, m *liteManifest, dst string) error {
	cl := netutil.HTTPClientMaybeProxy(c.LiteUpdate.ViaProxy)
	cl.Timeout = 30 * time.Minute
	resp, err := cl.Get(m.URL)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("download: HTTP %d", resp.StatusCode)
	}
	f, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0644)
	if err != nil {
		return err
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, h, progressWriter{&lite.done}), io.LimitReader(resp.Body, m.Size+1))
	f.Close()
	if err != nil {
		return err
	}
	if n != m.Size {
		return fmt.Errorf("download: %d bytes, the manifest says %d", n, m.Size)
	}
	if got := hex.EncodeToString(h.Sum(nil)); got != m.SHA256 {
		return fmt.Errorf("download: SHA-256 %s does not match the manifest", got)
	}
	return nil
}

// liteInstall downloads and installs m when it is newer than the installed app
func liteInstall(c *config.Config, m *liteManifest, installed int) error {
	if err := liteBegin(m, installed); err != nil {
		return err
	}
	return liteRun(c, m)
}

// liteBegin claims the one update slot; the panel sees "installing" from the moment the request is answered
func liteBegin(m *liteManifest, installed int) error {
	if m.VersionCode <= installed {
		return sys.Cerr("up_to_date", m.VersionName)
	}
	lite.Lock()
	defer lite.Unlock()
	if lite.installing {
		return sys.Cerr("update_running", "")
	}
	lite.installing, lite.done, lite.size, lite.err = true, 0, m.Size, ""
	return nil
}

// liteRun performs the update claimed by liteBegin
func liteRun(c *config.Config, m *liteManifest) error {
	defer func() {
		os.Remove(liteTmp) // before freeing the slot: the next update downloads to the same file
		lite.Lock()
		lite.installing = false
		lite.Unlock()
	}()
	if err := liteDownload(c, m, liteTmp); err != nil {
		return sys.Cerr("update_failed", err.Error())
	}
	if err := pmInstall(liteTmp); err != nil {
		return err
	}
	log.Printf("lite: installed %s (%d); the app restarts rebornd with the new binaries", m.VersionName, m.VersionCode)
	liteNotify()
	return nil
}

func liteRecordErr(err error) {
	lite.Lock()
	lite.err = err.Error()
	lite.Unlock()
}

// LiteAuto checks once a day (first ten minutes after start) and installs when automatic updates are on
func LiteAuto() {
	time.Sleep(10 * time.Minute)
	for {
		c := config.Get()
		if c.LiteUpdate.Auto && platform.GetCaps()["liteUpdate"].OK {
			if m, err := liteCheck(c); err == nil {
				var ce *sys.CodedErr
				if err := liteInstall(c, m, platform.Current.Agent().VersionCode); err != nil && !(errors.As(err, &ce) && ce.Code == "up_to_date") {
					liteRecordErr(err)
				}
			}
		}
		time.Sleep(24 * time.Hour)
	}
}

// ---- HTTP ----

func HLite(w http.ResponseWriter, r *http.Request) {
	c := config.Get()
	if r.Method == http.MethodPost {
		if !platform.GetCaps()["root"].OK {
			httpx.FailCode(w, 403, "root_required", "")
			return
		}
		var in config.LiteUpdateConfig
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			httpx.FailCode(w, 400, "bad_request", err.Error())
			return
		}
		in.Source = strings.TrimSpace(in.Source)
		if in.Source != "" {
			if u, err := url.Parse(in.Source); err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
				httpx.FailCode(w, 400, "bad_request", "source")
				return
			}
		}
		changed := in.Source != c.LiteUpdate.Source
		c.LiteUpdate = in
		if err := config.Save(c); err != nil {
			httpx.FailCode(w, 500, "save_failed", err.Error())
			return
		}
		if changed {
			lite.Lock()
			lite.latest, lite.err = nil, "" // they belong to the old source
			lite.Unlock()
		}
		platform.InvalidateCaps()
		httpx.Result(w, "saved_applied", nil)
		return
	}
	a := platform.Current.Agent()
	lite.Lock()
	defer lite.Unlock()
	httpx.OK(w, map[string]interface{}{
		"config": c.LiteUpdate, "defaultSource": config.DefaultLiteSource,
		"installed": map[string]interface{}{"versionCode": a.VersionCode, "versionName": a.Version, "present": a.Installed},
		"latest":    lite.latest, "lastCheck": lite.lastCheck, "error": lite.err,
		"installing": lite.installing, "done": lite.done, "size": lite.size,
	})
}

// liteAllowed answers the request itself when it is not a POST or the device cannot update the app
func liteAllowed(w http.ResponseWriter, r *http.Request) bool {
	if r.Method != http.MethodPost {
		httpx.FailCode(w, 405, "bad_request", "method")
		return false
	}
	if cp := platform.GetCaps()["liteUpdate"]; !cp.OK {
		httpx.FailCode(w, 403, cp.Reason, "")
		return false
	}
	return true
}

func HLiteCheck(w http.ResponseWriter, r *http.Request) {
	if !liteAllowed(w, r) {
		return
	}
	m, err := liteCheck(config.Get())
	if err != nil {
		httpx.FailErr(w, 502, "update_failed", err)
		return
	}
	httpx.OK(w, m)
}

// HLiteInstall starts the update in the background: rebornd itself is restarted at the end
func HLiteInstall(w http.ResponseWriter, r *http.Request) {
	if !liteAllowed(w, r) {
		return
	}
	c := config.Get()
	lite.Lock()
	m := lite.latest
	lite.Unlock()
	if m == nil {
		var err error
		if m, err = liteCheck(c); err != nil {
			httpx.FailErr(w, 502, "update_failed", err)
			return
		}
	}
	if err := liteBegin(m, platform.Current.Agent().VersionCode); err != nil {
		httpx.FailErr(w, 409, "update_failed", err)
		return
	}
	go func() {
		if err := liteRun(c, m); err != nil {
			liteRecordErr(err)
			log.Printf("lite: update failed: %v", err)
		}
	}()
	httpx.Result(w, "updating", map[string]interface{}{"version": m.VersionName})
}
