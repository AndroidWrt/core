// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).

package platform

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"

	"github.com/AndroidWrt/core/reborn/internal/httpx"
	"github.com/AndroidWrt/core/reborn/internal/sys"
)

// Status → Processes (mirrors LuCI's process list: PID, owner, command, CPU %, memory %, and Hang Up / Terminate / Kill).
// CPU usage is the share of the CPU time that passed between two requests, as top computes it.

type ProcInfo struct {
	PID     int     `json:"pid"`
	PPID    int     `json:"ppid"`
	User    string  `json:"user"`
	State   string  `json:"state"`
	Command string  `json:"command"`
	CPU     float64 `json:"cpu"` // percent of all CPUs
	Mem     float64 `json:"mem"` // percent of RAM (RSS)
	RSS     uint64  `json:"rss"` // bytes
}

var procSample struct {
	sync.Mutex
	total uint64         // jiffies of all CPUs at the previous request
	ticks map[int]uint64 // pid → utime+stime at the previous request
}

// ParseProcStat parses /proc/<pid>/stat; the command name is in parentheses and may contain spaces or ')'
func ParseProcStat(s string) (comm, state string, ppid int, ticks, rssPages uint64, ok bool) {
	l, r := strings.IndexByte(s, '('), strings.LastIndexByte(s, ')')
	if l < 0 || r < l {
		return
	}
	comm = s[l+1 : r]
	f := strings.Fields(s[r+1:])
	if len(f) < 22 {
		return
	}
	state = f[0]
	ppid, _ = strconv.Atoi(f[1])
	ut, _ := strconv.ParseUint(f[11], 10, 64)
	st, _ := strconv.ParseUint(f[12], 10, 64)
	rssPages, _ = strconv.ParseUint(f[21], 10, 64)
	return comm, state, ppid, ut + st, rssPages, true
}

// cpuTotal sums the first "cpu" line of /proc/stat
func cpuTotal(stat string) uint64 {
	line, _, _ := strings.Cut(stat, "\n")
	f := strings.Fields(line)
	var sum uint64
	if len(f) > 0 && f[0] == "cpu" {
		for _, v := range f[1:] {
			n, _ := strconv.ParseUint(v, 10, 64)
			sum += n
		}
	}
	return sum
}

// androidUser names a uid the way Android's ps does (root, system, shell, u0_a123 …)
func androidUser(uid int) string {
	names := map[int]string{0: "root", 1000: "system", 1001: "radio", 1002: "bluetooth", 1010: "wifi", 1013: "media",
		1017: "keystore", 1020: "mdnsr", 1021: "gps", 1027: "nfc", 1036: "logd", 1041: "audioserver", 1047: "cameraserver",
		1051: "nobody", 1052: "nobody", 1066: "statsd", 1068: "secure_element", 1069: "lmkd", 2000: "shell", 9999: "nobody"}
	if n, ok := names[uid]; ok {
		return n
	}
	if app := uid % 100000; app >= 10000 && app < 20000 {
		return "u" + strconv.Itoa(uid/100000) + "_a" + strconv.Itoa(app-10000)
	}
	return strconv.Itoa(uid)
}

func procUID(status string) int {
	for _, l := range strings.Split(status, "\n") {
		if strings.HasPrefix(l, "Uid:") {
			if f := strings.Fields(l); len(f) > 1 {
				uid, _ := strconv.Atoi(f[1])
				return uid
			}
		}
	}
	return -1
}

func ListProcs() []ProcInfo {
	entries, _ := os.ReadDir("/proc")
	statB, _ := os.ReadFile("/proc/stat")
	total := cpuTotal(string(statB))
	memTotal := ReadMeminfo().Total
	page := uint64(os.Getpagesize())

	procSample.Lock()
	defer procSample.Unlock()
	dTotal := total - procSample.total
	if procSample.total == 0 || total < procSample.total {
		dTotal = 0
	}
	ticks := map[int]uint64{}
	out := []ProcInfo{}
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		dir := filepath.Join("/proc", e.Name())
		sb, err := os.ReadFile(filepath.Join(dir, "stat"))
		if err != nil {
			continue
		}
		comm, state, ppid, t, rss, ok := ParseProcStat(string(sb))
		if !ok {
			continue
		}
		ticks[pid] = t
		p := ProcInfo{PID: pid, PPID: ppid, State: state, Command: comm, RSS: rss * page}
		if cl, err := os.ReadFile(filepath.Join(dir, "cmdline")); err == nil && len(cl) > 0 {
			p.Command = strings.TrimSpace(strings.ReplaceAll(string(cl), "\x00", " "))
		} else {
			p.Command = "[" + comm + "]" // kernel thread
		}
		if st, err := os.ReadFile(filepath.Join(dir, "status")); err == nil {
			p.User = androidUser(procUID(string(st)))
		}
		if prev, seen := procSample.ticks[pid]; seen && dTotal > 0 && t >= prev {
			p.CPU = float64(t-prev) * 100 / float64(dTotal)
		}
		if memTotal > 0 {
			p.Mem = float64(p.RSS) * 100 / float64(memTotal)
		}
		out = append(out, p)
	}
	procSample.total, procSample.ticks = total, ticks
	sort.Slice(out, func(i, j int) bool {
		if out[i].CPU != out[j].CPU {
			return out[i].CPU > out[j].CPU
		}
		return out[i].RSS > out[j].RSS
	})
	return out
}

func HProcs(w http.ResponseWriter, r *http.Request) {
	httpx.OK(w, ListProcs())
}

var procSignals = map[string]syscall.Signal{"HUP": syscall.SIGHUP, "TERM": syscall.SIGTERM, "KILL": syscall.SIGKILL}

// HProcSignal sends Hang Up / Terminate / Kill. init and rebornd itself are refused: killing them takes the router down.
func HProcSignal(w http.ResponseWriter, r *http.Request) {
	var in struct {
		PID    int    `json:"pid"`
		Signal string `json:"signal"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		httpx.FailCode(w, 400, "bad_request", err.Error())
		return
	}
	if c := GetCaps()["processKill"]; !c.OK {
		httpx.FailCode(w, 403, c.Reason, "")
		return
	}
	sig, known := procSignals[in.Signal]
	if !known || in.PID <= 1 || in.PID == os.Getpid() {
		httpx.FailCode(w, 400, "bad_request", "pid / signal")
		return
	}
	if err := syscall.Kill(in.PID, sig); err != nil {
		httpx.FailCode(w, 500, "apply_failed", err.Error())
		return
	}
	httpx.Result(w, "applied", nil)
}

// HDmesg is Status → Kernel Log
func HDmesg(w http.ResponseWriter, r *http.Request) {
	if c := GetCaps()["dmesg"]; !c.OK {
		httpx.FailCode(w, 403, c.Reason, "")
		return
	}
	out, err := sys.Run("/system/bin/dmesg")
	if err != nil && out == "" {
		httpx.FailCode(w, 500, "apply_failed", err.Error())
		return
	}
	if len(out) > 512<<10 {
		out = out[len(out)-512<<10:]
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Write([]byte(out))
}

// HFwStatus is Status → Firewall: the live tables as iptables lists them (with packet / byte counters)
func HFwStatus(w http.ResponseWriter, r *http.Request) {
	if c := GetCaps()["firewall"]; !c.OK {
		httpx.FailCode(w, 403, c.Reason, "")
		return
	}
	res := map[string]string{}
	for _, fam := range []struct{ key, bin string }{{"ipv4", "/system/bin/iptables"}, {"ipv6", "/system/bin/ip6tables"}} {
		for _, table := range []string{"filter", "nat", "mangle", "raw"} {
			if fam.key == "ipv6" && table == "nat" {
				continue // Android does not NAT IPv6
			}
			out, _ := sys.Run(fam.bin, "-w", "-t", table, "-L", "-n", "-v", "-x")
			res[fam.key+"/"+table] = out
		}
	}
	httpx.OK(w, res)
}
