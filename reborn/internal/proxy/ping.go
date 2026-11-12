// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).

package proxy

import (
	"encoding/json"
	"net"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/AndroidWrt/core/reborn/internal/config"
	"github.com/AndroidWrt/core/reborn/internal/httpx"
)

// HNodesPing measures TCP connect latency per node (ms, or -1 on failure).
func HNodesPing(w http.ResponseWriter, r *http.Request) {
	var in struct {
		IDs []string `json:"ids"`
	}
	json.NewDecoder(r.Body).Decode(&in)
	c := config.Get()
	want := map[string]bool{}
	for _, id := range in.IDs {
		want[id] = true
	}
	res := map[string]int{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, 16)
	for _, n := range c.Nodes {
		if len(want) > 0 && !want[n.ID] {
			continue
		}
		wg.Add(1)
		go func(n config.Node) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			ms := -1
			t0 := time.Now()
			conn, err := net.DialTimeout("tcp", net.JoinHostPort(n.Address, strconv.Itoa(n.Port)), 3*time.Second)
			if err == nil {
				ms = int(time.Since(t0).Milliseconds())
				conn.Close()
			}
			mu.Lock()
			res[n.ID] = ms
			mu.Unlock()
		}(n)
	}
	wg.Wait()
	httpx.OK(w, res)
}
