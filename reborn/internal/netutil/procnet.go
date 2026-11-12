// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).

package netutil

import (
	"os"
	"strconv"
	"strings"
)

// Conn is one entry of the kernel connection tracking table
type Conn struct {
	Family  string `json:"family"` // ipv4 | ipv6
	Proto   string `json:"proto"`  // tcp | udp | icmp | …
	Src     string `json:"src"`
	Dst     string `json:"dst"`
	Sport   string `json:"sport"`
	Dport   string `json:"dport"`
	Bytes   uint64 `json:"bytes"`   // both directions; 0 when nf_conntrack_acct is off
	Packets uint64 `json:"packets"` // both directions
}

// ParseNetDev parses /proc/net/dev into interface → (rx bytes, tx bytes)
func ParseNetDev(text string) map[string][2]uint64 {
	m := map[string][2]uint64{}
	for _, l := range strings.Split(text, "\n") {
		name, rest, found := strings.Cut(l, ":")
		if !found {
			continue
		}
		f := strings.Fields(rest)
		if len(f) < 16 {
			continue // header lines
		}
		rx, err1 := strconv.ParseUint(f[0], 10, 64)
		tx, err2 := strconv.ParseUint(f[8], 10, 64)
		if err1 == nil && err2 == nil {
			m[strings.TrimSpace(name)] = [2]uint64{rx, tx}
		}
	}
	return m
}

// ParseConntrack parses /proc/net/nf_conntrack lines:
// "ipv4 2 tcp 6 431999 ESTABLISHED src=… dst=… sport=… dport=… packets=… bytes=… src=… [ASSURED] …"
// Addresses and ports are taken from the original direction; byte and packet counters are summed over both directions.
func ParseConntrack(text string) []Conn {
	var cs []Conn
	for _, l := range strings.Split(text, "\n") {
		f := strings.Fields(l)
		if len(f) < 4 {
			continue
		}
		c := Conn{Family: f[0], Proto: f[2]}
		for _, kv := range f[3:] {
			k, v, ok := strings.Cut(kv, "=")
			if !ok {
				continue
			}
			switch k {
			case "src":
				if c.Src == "" {
					c.Src = v
				}
			case "dst":
				if c.Dst == "" {
					c.Dst = v
				}
			case "sport":
				if c.Sport == "" {
					c.Sport = v
				}
			case "dport":
				if c.Dport == "" {
					c.Dport = v
				}
			case "bytes":
				n, _ := strconv.ParseUint(v, 10, 64)
				c.Bytes += n
			case "packets":
				n, _ := strconv.ParseUint(v, 10, 64)
				c.Packets += n
			}
		}
		if c.Src != "" {
			cs = append(cs, c)
		}
	}
	return cs
}

// ReadConntrack returns the connection table; ok is false when the kernel does not expose it
func ReadConntrack() ([]Conn, bool) {
	for _, p := range []string{"/proc/net/nf_conntrack", "/proc/net/ip_conntrack"} {
		if b, err := os.ReadFile(p); err == nil {
			return ParseConntrack(string(b)), true
		}
	}
	return nil, false
}

func ConnCounts(cs []Conn) [3]int {
	var n [3]int
	for _, c := range cs {
		switch c.Proto {
		case "tcp":
			n[0]++
		case "udp":
			n[1]++
		default:
			n[2]++
		}
	}
	return n
}
