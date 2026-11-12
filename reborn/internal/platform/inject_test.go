// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).

package platform

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AndroidWrt/core/reborn/internal/sys"
)

// fakeInjector stands in for frida-inject: it checks the script it is given, prints body, then waits to be ended the
// way rebornd ends it (SIGTERM, which makes the real one detach) and leaves a mark when it is
func fakeInjector(t *testing.T, body string) (mark string) {
	t.Helper()
	dir := t.TempDir()
	mark = filepath.Join(dir, "terminated")
	sh := "#!/system/bin/sh\n" +
		"[ \"$1 $3\" = \"-p -s\" ] && grep -q '\"cls\":\"" + LitePkg + ".sms.SmsPatch\"' \"$4\" && grep -q 'getMethod(.apply.' \"$4\" || { echo \"bad arguments: $*\"; exit 2; }\n" +
		"trap 'echo $2 > " + mark + "; exit 0' TERM\n" +
		body + "\n" +
		"while :; do sleep 0.1; done\n"
	InjectBin = filepath.Join(dir, "frida-inject")
	if err := os.WriteFile(InjectBin, []byte(sh), 0755); err != nil {
		t.Fatal(err)
	}
	return mark
}

// The result of a patch, the patch's own error, the injector failing, a hung injector, no injector; and every time
// the injector is ended (so Frida leaves the target) and the script removed
func TestInjectPatch(t *testing.T) {
	if _, err := os.Stat("/system/bin/sh"); err != nil {
		t.Skip("needs the device's shell")
	}
	oldBin, oldRun, oldTimeout := InjectBin, sys.RunDir, InjectTimeout
	t.Cleanup(func() { InjectBin, sys.RunDir, InjectTimeout = oldBin, oldRun, oldTimeout })
	sys.RunDir = t.TempDir()
	apk := "/data/app/x/base.apk"

	ended := func(mark string) bool {
		for i := 0; i < 20; i++ {
			if b, err := os.ReadFile(mark); err == nil && strings.TrimSpace(string(b)) == "1361" {
				return true
			}
			time.Sleep(50 * time.Millisecond)
		}
		return false
	}
	scriptsLeft := func() int {
		m, _ := filepath.Glob(filepath.Join(sys.RunDir, "inject-*.js"))
		return len(m)
	}

	mark := fakeInjector(t, `echo "Attaching..."; echo 'AWRT-RESULT {"ok":true,"result":{"phones":[{"phone":0}]}}'`)
	start := time.Now()
	res, err := InjectPatch(1361, apk, SmsPatchClass, "x.Anchor")
	if err != nil || string(res) != `{"phones":[{"phone":0}]}` {
		t.Errorf("patch result: %s, %v", res, err)
	}
	if !ended(mark) || time.Since(start) > 5*time.Second {
		t.Errorf("injector not ended by SIGTERM after the result (took %v)", time.Since(start))
	}
	if scriptsLeft() != 0 {
		t.Errorf("script left in %s", sys.RunDir)
	}

	mark = fakeInjector(t, `echo 'AWRT-RESULT {"ok":false,"error":"patch_failed","detail":"NoSuchFieldException: mSmsCapable"}'`)
	if _, err := InjectPatch(1361, apk, SmsPatchClass, "x.Anchor"); sys.ErrCode(err) != "patch_failed" || !strings.Contains(err.Error(), "mSmsCapable") {
		t.Errorf("patch error: %v", err)
	}
	if !ended(mark) {
		t.Errorf("injector not ended after the patch's error")
	}

	fakeInjector(t, `echo "Failed to attach: unable to access process with pid 1361"; exit 1`)
	if _, err := InjectPatch(1361, apk, SmsPatchClass, "x.Anchor"); sys.ErrCode(err) != "inject_failed" || !strings.Contains(err.Error(), "unable to access process") {
		t.Errorf("injector failed: %v", err)
	}

	InjectTimeout = time.Second
	fakeInjector(t, `echo "Attaching..."`)
	start = time.Now()
	if _, err := InjectPatch(1361, apk, SmsPatchClass, "x.Anchor"); sys.ErrCode(err) != "inject_failed" || !strings.Contains(err.Error(), "timeout") || time.Since(start) > 5*time.Second {
		t.Errorf("hung injector: %v after %v", err, time.Since(start))
	}
	InjectTimeout = oldTimeout

	InjectBin = filepath.Join(t.TempDir(), "frida-inject")
	if _, err := InjectPatch(1361, apk, SmsPatchClass, "x.Anchor"); sys.ErrCode(err) != "inject_missing" {
		t.Errorf("no injector: %v", err)
	}
	if _, err := InjectPatch(1361, "", SmsPatchClass, "x.Anchor"); sys.ErrCode(err) != "agent_missing" {
		t.Errorf("no app: %v", err)
	}
	if scriptsLeft() != 0 {
		t.Errorf("script left in %s", sys.RunDir)
	}
}
