package main

import (
	"bufio"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"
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

const firmwareVersion = "AndroidWrt 1.0"

func getprop(k string) string {
	out, _ := exec.Command("/system/bin/getprop", k).CombinedOutput()
	return strings.TrimSpace(string(out))
}

func sh(cmd string) string {
	out, _ := exec.Command("/system/bin/sh", "-c", cmd).CombinedOutput()
	return strings.TrimSpace(string(out))
}

func readMeminfo() MemInfo {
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

func readLoad() [3]float64 {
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
	total := st.Blocks * uint64(st.Bsize)
	free := st.Bfree * uint64(st.Bsize)
	return DiskInfo{Total: total, Used: total - free}
}

func getSysInfo() SysInfo {
	si := SysInfo{
		Hostname:       getConfig().System.Hostname,
		Model:          strings.TrimSpace(getprop("ro.product.manufacturer") + " " + getprop("ro.product.model")),
		Architecture:   sh("uname -m"),
		TargetPlatform: getprop("ro.board.platform"),
		Firmware:       firmwareVersion,
		Android:        "Android " + getprop("ro.build.version.release") + " / " + getprop("ro.build.display.id"),
		Kernel:         sh("uname -r"),
		LocalTime:      time.Now().Unix(),
		Uptime:         readUptime(),
		Load:           readLoad(),
		Mem:            readMeminfo(),
		Storage:        readDisk("/data"),
		SELinux:        sh("getenforce"),
	}
	// KernelSU is loaded at runtime by SCRoot (LKM) and is gone after a reboot
	if strings.Contains(sh("cat /proc/modules 2>/dev/null"), "ksu") || sh("su -v 2>/dev/null") != "" {
		si.RootMethod = "KernelSU"
		si.RootTemporary = getprop("ro.boot.flash.locked") == "1"
	}
	return si
}

func hSysinfo(w http.ResponseWriter, r *http.Request) {
	ok(w, getSysInfo())
}
