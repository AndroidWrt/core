// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).

package platform

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/AndroidWrt/core/reborn/internal/sys"
)

// In-process patches. Some fixes need code inside a system process (com.android.phone), and on a stock build with a
// locked bootloader only a debugger-style injector can put it there. rebornd runs frida-inject (Frida's injector,
// cores/MANIFEST.md) with a short script that opens the Lite APK in a class loader of the target and calls one of the
// app's patch classes (android/lite: SmsPatch). A patch only changes objects in memory and returns, so rebornd detaches
// as soon as it has the answer: nothing of Frida stays in the process. A reboot, or a restart of the process, undoes
// the patch.

var (
	InjectBin     = filepath.Join(sys.BinDir, "frida-inject")
	InjectTimeout = 60 * time.Second
)

const injectMark = "AWRT-RESULT "

// The script frida-inject loads; %s is {apk, cls, anchor}. The class loader's parent is the one that loaded the anchor
// class, so the patch reaches the target's own classes (telephony in the phone process).
const injectScript = `'use strict';
const P = %s;
Java.perform(function () {
  let res;
  try {
    const parent = Java.use(P.anchor).class.getClassLoader();
    const loader = Java.use('dalvik.system.PathClassLoader').$new(P.apk, parent);
    res = '' + loader.loadClass(P.cls).getMethod('apply', []).invoke(null, []);
  } catch (e) {
    res = JSON.stringify({ ok: false, error: 'inject_failed', detail: '' + e });
  }
  console.log('` + injectMark + `' + res);
});
`

// InjectPatch runs <LitePkg>.<class>.apply() inside process pid and returns its result (the helper's reply format,
// agent.go). Errors are coded: agent_missing, inject_missing, inject_failed, or the patch's own code.
func InjectPatch(pid int, apk, class, anchor string) (json.RawMessage, error) {
	if apk == "" {
		return nil, sys.Cerr("agent_missing", "")
	}
	if !sys.Exists(InjectBin) {
		return nil, sys.Cerr("inject_missing", "")
	}
	params, _ := json.Marshal(map[string]string{"apk": apk, "cls": LitePkg + "." + class, "anchor": anchor})
	os.MkdirAll(sys.RunDir, 0755)
	script := filepath.Join(sys.RunDir, "inject-"+strings.ToLower(class)+".js")
	if err := os.WriteFile(script, []byte(fmt.Sprintf(injectScript, params)), 0600); err != nil {
		return nil, sys.Cerr("inject_failed", err.Error())
	}
	defer os.Remove(script)

	ctx, cancel := context.WithTimeout(context.Background(), InjectTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, InjectBin, "-p", strconv.Itoa(pid), "-s", script)
	r, w, err := os.Pipe()
	if err != nil {
		return nil, sys.Cerr("inject_failed", err.Error())
	}
	cmd.Stdout, cmd.Stderr = w, w
	err = cmd.Start()
	w.Close()
	if err != nil {
		r.Close()
		return nil, sys.Cerr("inject_failed", err.Error())
	}
	defer r.Close()

	var res []byte
	var tail []string // the injector's own messages, for the error
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 1<<20)
	for sc.Scan() {
		l := sc.Text()
		if strings.HasPrefix(l, injectMark) {
			res = []byte(strings.TrimPrefix(l, injectMark))
			break
		}
		if l = strings.TrimSpace(l); l != "" {
			tail = append(tail, l)
		}
	}
	// Done (or the injector gave up): ending frida-inject detaches it, which unloads Frida from the target
	cmd.Process.Signal(syscall.SIGTERM)
	go func() {
		for sc.Scan() {
		}
	}()
	done := make(chan struct{})
	go func() { cmd.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		cmd.Process.Kill()
		<-done
	}

	if res == nil {
		if len(tail) > 3 {
			tail = tail[len(tail)-3:]
		}
		detail := strings.Join(tail, " | ")
		if ctx.Err() != nil {
			detail = strings.TrimSpace("timeout " + detail)
		}
		return nil, sys.Cerr("inject_failed", detail)
	}
	rep, perr := ParseHelperReply(res)
	if perr != nil {
		return nil, sys.Cerr("inject_failed", string(bytes.TrimSpace(res)))
	}
	if !rep.OK {
		return nil, sys.Cerr(rep.Error, rep.Detail)
	}
	return rep.Result, nil
}

func pidsOf(name string) []int {
	ents, _ := os.ReadDir("/proc")
	var pids []int
	for _, e := range ents {
		pid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		if procName(pid) == name {
			pids = append(pids, pid)
		}
	}
	return pids
}

// procName is the first argument of a process (an app's process name), "" when it is gone
func procName(pid int) string {
	b, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "cmdline"))
	if err != nil {
		return ""
	}
	arg0, _, _ := bytes.Cut(b, []byte{0})
	return string(arg0)
}

// UserUnlocked: the device has been unlocked since it booted (user 0's credential-encrypted storage is available).
// Until then apps cannot start (their data is locked away), and the telephony framework keeps incoming messages for
// later. Replaced in tests.
var UserUnlocked = func() bool { return sys.Getprop("sys.user.0.ce_available") == "true" }

// PidOf is the process with that name, 0 when there is none
func PidOf(name string) int {
	if pids := pidsOf(name); len(pids) > 0 {
		return pids[0]
	}
	return 0
}
