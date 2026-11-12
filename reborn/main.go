// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).

package main

import (
	"embed"
	"flag"
	_ "time/tzdata" // Android has no /etc/localtime or zoneinfo, so the time zone data is bundled

	"github.com/AndroidWrt/core/reborn/internal/server"
)

//go:embed web
var webFS embed.FS

func main() {
	var portOverride int
	var noApply bool
	flag.IntVar(&portOverride, "port", 0, "override web panel port")
	flag.BoolVar(&noApply, "no-apply", false, "do not restore proxy rules on startup")
	flag.Parse()

	server.Run(webFS, portOverride, noApply)
}
