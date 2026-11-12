// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).

package platform

import (
	"bufio"
	"net/http"
	"os"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/AndroidWrt/core/reborn/internal/config"
	"github.com/AndroidWrt/core/reborn/internal/httpx"
	"github.com/AndroidWrt/core/reborn/internal/sys"
)

// SysInfo mirrors the System and Memory blocks of LuCI "Status → Overview".
// Only raw values are returned; the frontend formats them per LuCI's %t / %1024.2mB rules.
type SysInfo struct {
	Hostname       string     `json:"hostname"`
	Model          string     `json:"model"`
	Architecture   string     `json:"architecture"`
	TargetPlatform string     `json:"targetPlatform"`
	Firmware       string     `json:"firmware"`
	Android        string     `json:"android"`
	Kernel         string     `json:"kernel"`
	LocalTime      int64      `json:"localTime"` // unix seconds
	Uptime         int64      `json:"uptime"`    // seconds
	Load           [3]float64 `json:"load"`
	Mem            MemInfo    `json:"mem"`
	Storage        DiskInfo   `json:"storage"`
	RootMethod     string     `json:"rootMethod"` // KernelSU / Magisk / ""
	RootTemporary  bool       `json:"rootTemporary"`
	SELinux        string     `json:"selinux"`
}

type MemInfo struct {
	Total     uint64 `json:"total"` // bytes
	Available uint64 `json:"available"`
	Buffered  uint64 `json:"buffered"`
	Cached    uint64 `json:"cached"`
}

type DiskInfo struct {
	Total uint64 `json:"total"` // bytes
	Used  uint64 `json:"used"`
}

// sys.FirmwareVersion holds the firmware version string.

func ReadMeminfo() MemInfo {
	var m MemInfo
	f, err := os.Open("/proc/meminfo")
	if err != nil {
		return m
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		fs := strings.Fields(sc.Text())
		if len(fs) < 2 {
			continue
		}
		kb, _ := strconv.ParseUint(fs[1], 10, 64)
		switch fs[0] {
		case "MemTotal:":
			m.Total = kb * 1024
		case "MemAvailable:":
			m.Available = kb * 1024
		case "Buffers:":
			m.Buffered = kb * 1024
		case "Cached:":
			m.Cached = kb * 1024
		}
	}
	return m
}

func readUptime() int64 {
	b, err := os.ReadFile("/proc/uptime")
	if err != nil {
		return 0
	}
	f := strings.Fields(string(b))
	if len(f) == 0 {
		return 0
	}
	v, _ := strconv.ParseFloat(f[0], 64)
	return int64(v)
}

func ReadLoad() [3]float64 {
	var l [3]float64
	b, err := os.ReadFile("/proc/loadavg")
	if err != nil {
		return l
	}
	f := strings.Fields(string(b))
	for i := 0; i < 3 && i < len(f); i++ {
		l[i], _ = strconv.ParseFloat(f[i], 64)
	}
	return l
}

func readDisk(path string) DiskInfo {
	var st syscall.Statfs_t
	if err := syscall.Statfs(path, &st); err != nil {
		return DiskInfo{}
	}
	total := uint64(st.Blocks) * uint64(st.Bsize)
	free := uint64(st.Bfree) * uint64(st.Bsize)
	return DiskInfo{Total: total, Used: total - free}
}

func GetSysInfo() SysInfo {
	si := SysInfo{
		Hostname:       config.Get().System.Hostname,
		Model:          strings.TrimSpace(sys.Getprop("ro.product.manufacturer") + " " + sys.Getprop("ro.product.model")),
		Architecture:   sys.Sh("uname -m"),
		TargetPlatform: sys.Getprop("ro.board.platform"),
		Firmware:       sys.FirmwareVersion,
		Android:        "Android " + sys.Getprop("ro.build.version.release") + " / " + sys.Getprop("ro.build.display.id"),
		Kernel:         sys.Sh("uname -r"),
		LocalTime:      time.Now().Unix(),
		Uptime:         readUptime(),
		Load:           ReadLoad(),
		Mem:            ReadMeminfo(),
		Storage:        readDisk("/data"),
		SELinux:        sys.Sh("getenforce"),
	}
	// KernelSU is loaded at runtime by SCRoot (LKM) and is gone after a reboot
	if strings.Contains(sys.Sh("cat /proc/modules 2>/dev/null"), "ksu") || sys.Sh("su -v 2>/dev/null") != "" {
		si.RootMethod = "KernelSU"
		si.RootTemporary = sys.Getprop("ro.boot.flash.locked") == "1"
	}
	return si
}

func HSysinfo(w http.ResponseWriter, r *http.Request) {
	httpx.OK(w, GetSysInfo())
}
