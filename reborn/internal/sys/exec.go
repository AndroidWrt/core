// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).

package sys

import (
	"os"
	"os/exec"
	"strings"
)

// EuidRoot reports whether the process runs as root; replaceable in unit tests.
var EuidRoot = func() bool { return os.Geteuid() == 0 }

func Run(name string, args ...string) (string, error) {
	out, err := exec.Command(name, args...).CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

func Getprop(k string) string {
	out, _ := exec.Command("/system/bin/getprop", k).CombinedOutput()
	return strings.TrimSpace(string(out))
}

func Sh(cmd string) string {
	out, _ := exec.Command("/system/bin/sh", "-c", cmd).CombinedOutput()
	return strings.TrimSpace(string(out))
}

// IsRoot reports whether rebornd runs as root (determines the available capabilities)
func IsRoot() bool {
	if EuidRoot() {
		return true
	}
	// Fallback: can we escalate via su
	if out, err := Run("/system/bin/sh", "-c", "su -c id -u 2>/dev/null"); err == nil && out == "0" {
		return true
	}
	return false
}
