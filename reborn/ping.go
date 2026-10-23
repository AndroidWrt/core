package main

import (
	"encoding/json"
	"net"
	"net/http"
	"strconv"
	"sync"
	"time"
)

// hNodesPing node latency test (TCP connect time, like Passwall's tcping); returns id → milliseconds, -1 for timeout/failure
func hNodesPing(w http.ResponseWriter, r *http.Request) {
	var in struct {
		IDs []string `json:"ids"` // empty = all
	}
	json.NewDecoder(r.Body).Decode(&in)
	c := getConfig()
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
		go func(n Node) {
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
	ok(w, res)
}
