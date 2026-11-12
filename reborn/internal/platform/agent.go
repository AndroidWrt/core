// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).

package platform

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/AndroidWrt/core/reborn/internal/sys"
)

// The helper of the AndroidWrt Lite app (android/lite, HelperClass) reaches framework services that
// have no shell interface, such as the SoftAP configuration. rebornd runs it as root through app_process, one command per call:
//
//   CLASSPATH=<lite apk> app_process /system/bin org.androidwrt.core.helper.Helper <command> [args]   (JSON on stdin)
//
// It prints exactly one JSON object: {"ok":true,"result":…} or {"ok":false,"error":"<code>","detail":"…"}.
// Root callers pass the framework's permission checks (uid 0 is granted every permission), so no app permission is involved.

type HelperReply struct {
	OK     bool            `json:"ok"`
	Result json.RawMessage `json:"result"`
	Error  string          `json:"error"`
	Detail string          `json:"detail"`
}

// RunHelper runs one helper command; the error is coded (agent_missing / agent_failed / the helper's own code)
func RunHelper(apk string, stdin []byte, args ...string) (json.RawMessage, error) {
	if apk == "" {
		return nil, sys.Cerr("agent_missing", "")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/system/bin/app_process", append([]string{"/system/bin", HelperClass}, args...)...)
	cmd.Env = append(os.Environ(), "CLASSPATH="+apk)
	cmd.Stdin = bytes.NewReader(stdin)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	rep, perr := ParseHelperReply(out)
	if perr != nil {
		detail := strings.TrimSpace(stderr.String())
		if err != nil {
			detail = strings.TrimSpace(err.Error() + " " + detail)
		}
		return nil, sys.Cerr("agent_failed", detail)
	}
	if !rep.OK {
		return nil, sys.Cerr(rep.Error, rep.Detail)
	}
	return rep.Result, nil
}

// ParseHelperReply takes the last JSON line of the output (ART may print warnings before it)
func ParseHelperReply(out []byte) (*HelperReply, error) {
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		l := strings.TrimSpace(lines[i])
		if !strings.HasPrefix(l, "{") {
			continue
		}
		var r HelperReply
		if err := json.Unmarshal([]byte(l), &r); err == nil && (r.OK || r.Error != "") {
			return &r, nil
		}
	}
	return nil, os.ErrInvalid
}

func (p *AndroidRoot) apk() string {
	p.Agent() // refreshes the cached path
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.agentApk
}

func (p *AndroidRoot) helperSet(cmd string, in interface{}) error {
	b, _ := json.Marshal(in)
	_, err := RunHelper(p.apk(), b, cmd)
	return err
}

func (p *AndroidRoot) Hotspot() (*HotspotConfig, error) {
	res, err := RunHelper(p.apk(), nil, "hotspot-get")
	if err != nil {
		return nil, err
	}
	var h HotspotConfig
	if err := json.Unmarshal(res, &h); err != nil {
		return nil, sys.Cerr("agent_failed", err.Error())
	}
	if h.Blocked == nil {
		h.Blocked = []string{}
	}
	if h.Channels == nil {
		h.Channels = map[string]int{}
	}
	return &h, nil
}

// SetHotspot stores the configuration; when the hotspot is on and the name / security / band changed, the helper
// restarts it. restartNeeded: stored, but the restart did not work out and the user has to toggle the hotspot.
func (p *AndroidRoot) SetHotspot(h *HotspotConfig) (bool, error) {
	in, _ := json.Marshal(h)
	res, err := RunHelper(p.apk(), in, "hotspot-set")
	if err != nil {
		return false, err
	}
	var r struct {
		Restarted     bool   `json:"restarted"`
		RestartNeeded bool   `json:"restartNeeded"`
		Detail        string `json:"detail"`
	}
	json.Unmarshal(res, &r)
	if r.RestartNeeded {
		return false, sys.Cerr("hotspot_restart_needed", r.Detail)
	}
	return r.Restarted, nil
}
