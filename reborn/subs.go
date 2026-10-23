package main

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

var subMu sync.Mutex // serializes subscription updates so they don't rewrite nodes concurrently with auto update

// httpGet downloads a URL; with viaProxy it goes through the local xray socks inbound
func httpGet(u string, viaProxy bool, ua string, limit int64) ([]byte, error) {
	tr := &http.Transport{}
	if viaProxy {
		px, _ := url.Parse(fmt.Sprintf("socks5://127.0.0.1:%d", getConfig().SocksPort))
		tr.Proxy = http.ProxyURL(px)
	}
	cl := &http.Client{Timeout: 60 * time.Second, Transport: tr}
	req, err := http.NewRequest("GET", u, nil)
	if err != nil {
		return nil, err
	}
	if ua == "" {
		ua = "AndroidWrt/1.0"
	}
	req.Header.Set("User-Agent", ua)
	resp, err := cl.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, limit))
}

func fetchSubscription(u string) (string, error) {
	b, err := httpGet(u, false, "", 8<<20)
	return string(b), err
}

// filterNodes filters nodes using Passwall's keyword filter modes
func filterNodes(nodes []Node, s *Subscription) []Node {
	has := func(name string, kws []string) bool {
		for _, k := range kws {
			if k = strings.TrimSpace(k); k != "" && strings.Contains(name, k) {
				return true
			}
		}
		return false
	}
	var out []Node
	for _, n := range nodes {
		d, k := has(n.Name, s.Discard), has(n.Name, s.Keep)
		keep := true
		switch s.FilterMode {
		case "discard":
			keep = !d
		case "keep":
			keep = k
		case "discard_keep": // discard list, but the keep list takes precedence
			keep = k || !d
		case "keep_discard": // keep list, but the discard list takes precedence
			keep = !d && k
		}
		if keep {
			out = append(out, n)
		}
	}
	return out
}

// updateSubscription fetches and replaces the nodes of this subscription; returns the new node count
func updateSubscription(id string) (int, error) {
	subMu.Lock()
	defer subMu.Unlock()
	c := getConfig()
	var sub *Subscription
	for i := range c.Subscriptions {
		if c.Subscriptions[i].ID == id {
			sub = &c.Subscriptions[i]
		}
	}
	if sub == nil {
		return 0, cerr("bad_request", "subscription not found")
	}
	body, err := httpGet(sub.URL, sub.ViaProxy, sub.UserAgent, 8<<20)
	if err != nil {
		sub.LastError = err.Error()
		saveConfig(c)
		return 0, cerr("sub_fetch_failed", err.Error())
	}
	nodes, _ := parseLinks(string(body))
	nodes = filterNodes(nodes, sub)
	if len(nodes) == 0 {
		sub.LastError = "no nodes"
		saveConfig(c)
		return 0, cerr("no_nodes_parsed", "")
	}

	// Remember old node ID → name; after the update, map references (TCP/UDP/shunt/access control) to the new IDs by name
	oldName := map[string]string{}
	var kept []Node
	for _, n := range c.Nodes {
		if n.SubID == sub.ID {
			oldName[n.ID] = n.Name
		} else {
			kept = append(kept, n)
		}
	}
	newByName := map[string]string{}
	for i := range nodes {
		nodes[i].ID = newID("n")
		time.Sleep(time.Microsecond)
		nodes[i].SubID = sub.ID
		nodes[i].Group = sub.Remarks
		if _, dup := newByName[nodes[i].Name]; !dup {
			newByName[nodes[i].Name] = nodes[i].ID
		}
	}
	// Migrate old node references to the new nodes by name; unmatched ones are left to dropDangling
	remap := func(ref string) string {
		if name, ok := oldName[ref]; ok {
			if nid, ok := newByName[name]; ok {
				return nid
			}
		}
		return ref
	}
	c.Nodes = append(kept, nodes...)
	c.Proxy.TCPNode = remap(c.Proxy.TCPNode)
	c.Proxy.UDPNode = remap(c.Proxy.UDPNode)
	c.Shunt.DefaultNode = remap(c.Shunt.DefaultNode)
	for k, v := range c.Shunt.Targets {
		c.Shunt.Targets[k] = remap(v)
	}
	for i := range c.ACL {
		c.ACL[i].TCPNode = remap(c.ACL[i].TCPNode)
		c.ACL[i].UDPNode = remap(c.ACL[i].UDPNode)
	}
	dropDangling(c)
	sub.LastUpdate = time.Now().Unix()
	sub.NodeCount = len(nodes)
	sub.LastError = ""
	if err := saveConfig(c); err != nil {
		return 0, err
	}
	if c.Enabled {
		reconcile(c)
	}
	return len(nodes), nil
}

func firstNodeID(c *Config) string {
	if len(c.Nodes) > 0 {
		return c.Nodes[0].ID
	}
	return ""
}

// ---- HTTP ----

func hSubsUpdate(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ID string `json:"id"` // empty = all
	}
	json.NewDecoder(r.Body).Decode(&in)
	var ids []string
	for _, s := range getConfig().Subscriptions {
		if in.ID == "" || in.ID == s.ID {
			ids = append(ids, s.ID)
		}
	}
	total, failed := 0, 0
	var lastErr error
	for _, id := range ids {
		n, err := updateSubscription(id)
		if err != nil {
			failed++
			lastErr = err
			continue
		}
		total += n
	}
	if failed > 0 && failed == len(ids) && lastErr != nil {
		failErr(w, 500, "sub_fetch_failed", lastErr)
		return
	}
	result(w, "subs_updated", map[string]interface{}{"nodes": total, "failed": failed})
}

func hSubsDeleteNodes(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ID string `json:"id"` // empty = all subscription nodes
	}
	json.NewDecoder(r.Body).Decode(&in)
	subMu.Lock()
	defer subMu.Unlock()
	c := getConfig()
	var kept []Node
	removed, inUse := 0, false
	for _, n := range c.Nodes {
		if n.SubID != "" && (in.ID == "" || n.SubID == in.ID) {
			removed++
			inUse = inUse || nodeInUse(c, n.ID)
			continue
		}
		kept = append(kept, n)
	}
	c.Nodes = kept
	dropDangling(c)
	saveConfig(c)
	if c.Enabled && inUse {
		if err := reconcile(c); err != nil {
			failErr(w, 500, "apply_failed", err)
			return
		}
	}
	result(w, "nodes_deleted", map[string]interface{}{"n": removed})
}

// autoUpdater updates subscriptions and rule lists on schedule (checks every 10 minutes)
func autoUpdater() {
	for {
		time.Sleep(10 * time.Minute)
		now := time.Now()
		c := getConfig()
		for _, s := range c.Subscriptions {
			due := false
			switch s.AutoUpdate {
			case "interval":
				due = s.Interval > 0 && now.Unix()-s.LastUpdate >= int64(s.Interval)*3600
			case "daily":
				due = now.Hour() == s.UpdateHour && time.Unix(s.LastUpdate, 0).YearDay() != now.YearDay()
			}
			if due {
				if _, err := updateSubscription(s.ID); err != nil {
					log.Printf("auto update subscription %s: %v", s.Remarks, err)
				}
			}
		}
		if c.Rules.AutoUpdate == "daily" && now.Hour() == c.Rules.UpdateHour && time.Unix(c.Rules.LastUpdate, 0).YearDay() != now.YearDay() {
			if _, err := updateRuleLists(allRuleLists, true); err != nil {
				log.Printf("auto update rule lists: %v", err)
			}
		}
	}
}
