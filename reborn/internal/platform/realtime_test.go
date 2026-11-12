// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).

package platform

import (
	"testing"

	"github.com/AndroidWrt/core/reborn/internal/netutil"
)

func TestParseNetDev(t *testing.T) {
	text := `Inter-|   Receive                                                |  Transmit
 face |bytes    packets errs drop fifo frame compressed multicast|bytes    packets errs drop fifo colls carrier compressed
    lo:    1000      10    0    0    0     0          0         0     1000      10    0    0    0     0       0          0
 wlan0:123456789012 99    0    0    0     0          0         0  5555     44    0    0    0     0       0          0
swlan0: 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0`
	m := netutil.ParseNetDev(text)
	if len(m) != 3 {
		t.Fatalf("got %d interfaces: %v", len(m), m)
	}
	// No space after the colon once the byte counter gets large
	if m["wlan0"] != [2]uint64{123456789012, 5555} {
		t.Errorf("wlan0 = %v", m["wlan0"])
	}
}

func TestParseConntrack(t *testing.T) {
	text := `ipv4     2 tcp      6 431999 ESTABLISHED src=192.168.43.10 dst=142.250.1.1 sport=51234 dport=443 packets=10 bytes=1500 src=142.250.1.1 dst=10.0.50.149 sport=443 dport=51234 packets=12 bytes=9000 [ASSURED] mark=0 zone=0 use=2
ipv4     2 udp      17 25 src=192.168.43.11 dst=8.8.8.8 sport=5353 dport=53 src=8.8.8.8 dst=10.0.50.149 sport=53 dport=5353 [UNREPLIED] mark=0 zone=0 use=2
ipv6     10 icmpv6   58 29 src=fe80::1 dst=ff02::2 type=133 code=0 id=0 src=ff02::2 dst=fe80::1 type=134 code=0 id=0 mark=0 zone=0 use=2
`
	cs := netutil.ParseConntrack(text)
	if len(cs) != 3 {
		t.Fatalf("got %d entries", len(cs))
	}
	c := cs[0]
	// Original direction addresses, counters summed over both directions
	if c.Src != "192.168.43.10" || c.Dst != "142.250.1.1" || c.Sport != "51234" || c.Dport != "443" || c.Bytes != 10500 || c.Packets != 22 {
		t.Errorf("tcp entry = %+v", c)
	}
	if cs[1].Bytes != 0 || cs[1].Proto != "udp" {
		t.Errorf("udp entry without accounting = %+v", cs[1])
	}
	if n := netutil.ConnCounts(cs); n != [3]int{1, 1, 1} {
		t.Errorf("counts = %v", n)
	}
}

func TestRealtimeSeries(t *testing.T) {
	n := func(v int) *[3]int { x := [3]int{v, 0, 0}; return &x }
	ring := []rtSample{
		{T: 0, Ifaces: map[string][2]uint64{"wlan0": {1000, 100}, "lo": {5, 5}, "rmnet_data7": {0, 0}}, Conn: n(1)},
		{T: 3000, Ifaces: map[string][2]uint64{"wlan0": {4000, 400}, "lo": {9, 9}, "rmnet_data7": {0, 0}}, Conn: n(2)},
		// Counter went backwards (interface re-created): no rate for this interval
		{T: 6000, Ifaces: map[string][2]uint64{"wlan0": {300, 30}, "lo": {9, 9}, "rmnet_data7": {0, 0}, "swlan0": {50, 60}}},
		{T: 9000, Ifaces: map[string][2]uint64{"wlan0": {3300, 330}, "lo": {9, 9}, "rmnet_data7": {0, 0}, "swlan0": {350, 960}}, Conn: n(4)},
	}
	r := rtSeries(ring)
	if len(r.Time) != 3 || r.Time[0] != 3000 {
		t.Fatalf("time = %v", r.Time)
	}
	if _, ok := r.Ifaces["lo"]; ok {
		t.Error("loopback included")
	}
	if _, ok := r.Ifaces["rmnet_data7"]; ok {
		t.Error("idle interface included")
	}
	w := r.Ifaces["wlan0"]
	if w == nil || *w.Rx[0] != 1000 || *w.Tx[0] != 100 || w.Rx[1] != nil || *w.Rx[2] != 1000 {
		t.Errorf("wlan0 rx = %v", w.Rx)
	}
	// An interface that appeared mid-window has no rate before it existed
	s := r.Ifaces["swlan0"]
	if s == nil || s.Rx[0] != nil || s.Rx[1] != nil || *s.Tx[2] != 300 {
		t.Errorf("swlan0 = %+v", s)
	}
	if r.Conn[1] != nil || (*r.Conn[2])[0] != 4 {
		t.Errorf("conn = %v", r.Conn)
	}
}
