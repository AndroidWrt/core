// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).

package sys

import (
	"os"
	"path/filepath"
)

// Install root directory (on the device)
const (
	Base            = "/data/androidwrt"
	FirmwareVersion = "AndroidWrt 1.0"
)

var (
	BinDir   = filepath.Join(Base, "bin")
	ShareDir = filepath.Join(Base, "share")
	RunDir   = filepath.Join(Base, "run")
	LogDir   = filepath.Join(Base, "log")
	// User config lives under etc/ (the equivalent of OpenWrt's /etc/config) and can be read and written directly over SSH / SFTP
	EtcDir        = filepath.Join(Base, "etc")
	CfgPath       = filepath.Join(EtcDir, "config.json")
	OldCfgPath    = filepath.Join(Base, "config.json") // legacy location, migrated on startup
	NetctlPath    = filepath.Join(EtcDir, "network.json")
	OldNetctlPath = filepath.Join(Base, "netctl.json")
	SMSDir        = filepath.Join(Base, "sms")
	AutoBackupDir = filepath.Join(Base, "backup")
)

func SSHDir() string       { return filepath.Join(EtcDir, "ssh") }
func AuthKeysPath() string { return filepath.Join(SSHDir(), "authorized_keys") }
func ProfilePath() string  { return filepath.Join(EtcDir, "profile") }
func BannerPath() string   { return filepath.Join(EtcDir, "banner") }

func EnsureDirs() {
	for _, d := range []string{BinDir, ShareDir, RunDir, LogDir, EtcDir} {
		os.MkdirAll(d, 0755)
	}
}
