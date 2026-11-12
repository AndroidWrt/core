// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).

package platform

import (
	"net"
	"net/http"
	"os"
	"sort"
	"sync"
	"time"

	"github.com/AndroidWrt/core/reborn/internal/httpx"
	"github.com/AndroidWrt/core/reborn/internal/netutil"
)

// Realtime graphs (mirrors LuCI "Status → Realtime Graphs": Load / Bandwidth / Connections).
// Like luci-bwc the sampler only runs while someone is looking: the first request starts it,
// and it stops (dropping its history) once nobody has asked for a minute. 60 samples 3 seconds apart = a 3 minute window.

const (
	rtStep = 3 * time.Second
	rtSize = 61 // 61 counter samples give 60 rates
	rtIdle = time.Minute
)

type rtSample struct {
	T      int64 // unix ms
	Load   [3]float64
	Ifaces map[string][2]uint64 // rx bytes, tx bytes
	Conn   *[3]int              // tcp, udp, other; nil when conntrack cannot be read
}

var rt struct {
	sync.Mutex
	ring    []rtSample
	lastReq time.Time
	running bool
}

func takeSample() rtSample {
	s := rtSample{T: time.Now().UnixMilli(), Load: ReadLoad()}
	if b, err := os.ReadFile("/proc/net/dev"); err == nil {
		s.Ifaces = netutil.ParseNetDev(string(b))
	}
	if cs, ok := netutil.ReadConntrack(); ok {
		n := netutil.ConnCounts(cs)
		s.Conn = &n
	}
	return s
}

func rtPush(s rtSample) {
	rt.ring = append(rt.ring, s)
	if len(rt.ring) > rtSize {
		rt.ring = rt.ring[len(rt.ring)-rtSize:]
	}
}

func rtSampler() {
	tk := time.NewTicker(rtStep)
	defer tk.Stop()
	for range tk.C {
		s := takeSample()
		rt.Lock()
		if time.Since(rt.lastReq) > rtIdle {
			rt.running, rt.ring = false, nil
			rt.Unlock()
			return
		}
		rtPush(s)
		rt.Unlock()
	}
}

// rtTouch records a viewer and starts the sampler if needed; returns a copy of the history
func rtTouch() []rtSample {
	rt.Lock()
	defer rt.Unlock()
	rt.lastReq = time.Now()
	if !rt.running {
		rt.running = true
		rt.ring = nil
		rtPush(takeSample())
		go rtSampler()
	}
	return append([]rtSample(nil), rt.ring...)
}

type rtIface struct {
	Type string     `json:"type"`
	Up   bool       `json:"up"`
	Rx   []*float64 `json:"rx"` // bytes per second; null where unknown (first sample, counter reset, interface absent)
	Tx   []*float64 `json:"tx"`
}

type rtResult struct {
	Step   int                 `json:"step"` // seconds
	Window int                 `json:"window"`
	Time   []int64             `json:"time"` // unix ms of each point
	Load   [][3]float64        `json:"load"`
	Ifaces map[string]*rtIface `json:"ifaces"`
	Conn   []*[3]int           `json:"conn"` // null entries where conntrack was unreadable
}

func rate(prev, cur uint64, dt float64) *float64 {
	if cur < prev || dt <= 0 {
		return nil
	}
	v := float64(cur-prev) / dt
	return &v
}

// rtSeries turns counter samples into per-interval points: point i covers the interval ending at sample i+1
func rtSeries(ring []rtSample) rtResult {
	res := rtResult{Step: int(rtStep / time.Second), Window: int(rtStep/time.Second) * (rtSize - 1), Ifaces: map[string]*rtIface{}}
	if len(ring) < 2 {
		return res
	}
	last := ring[len(ring)-1]
	names := []string{}
	for name, c := range last.Ifaces {
		// Skip loopback and the many idle virtual interfaces (Android has a dozen rmnet* that never carry traffic)
		if name != "lo" && c[0]+c[1] > 0 {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	for _, name := range names {
		ri := &rtIface{Type: netutil.IfaceType(name)}
		if in, err := net.InterfaceByName(name); err == nil {
			ri.Up = in.Flags&net.FlagUp != 0
		}
		res.Ifaces[name] = ri
	}
	for i := 1; i < len(ring); i++ {
		p, c := ring[i-1], ring[i]
		dt := float64(c.T-p.T) / 1000
		res.Time = append(res.Time, c.T)
		res.Load = append(res.Load, c.Load)
		res.Conn = append(res.Conn, c.Conn)
		for name, ri := range res.Ifaces {
			pc, ok1 := p.Ifaces[name]
			cc, ok2 := c.Ifaces[name]
			if !ok1 || !ok2 {
				ri.Rx, ri.Tx = append(ri.Rx, nil), append(ri.Tx, nil)
				continue
			}
			ri.Rx = append(ri.Rx, rate(pc[0], cc[0], dt))
			ri.Tx = append(ri.Tx, rate(pc[1], cc[1], dt))
		}
	}
	return res
}

func HRealtime(w http.ResponseWriter, r *http.Request) {
	httpx.OK(w, rtSeries(rtTouch()))
}

// HConntrack lists active connections, largest transfer first (LuCI "Connections" table)
func HConntrack(w http.ResponseWriter, r *http.Request) {
	const max = 300
	cs, avail := netutil.ReadConntrack()
	sort.SliceStable(cs, func(i, j int) bool { return cs[i].Bytes > cs[j].Bytes })
	total := len(cs)
	if len(cs) > max {
		cs = cs[:max]
	}
	if cs == nil {
		cs = []netutil.Conn{}
	}
	httpx.OK(w, map[string]interface{}{"available": avail, "total": total, "list": cs})
}
