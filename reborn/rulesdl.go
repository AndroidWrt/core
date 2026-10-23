package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"time"
)

// Rule list downloads (mirrors Passwall "Rule Manage"): GFW list, China domain list, China IP ranges, GeoIP/GeoSite

var allRuleLists = []string{"gfwlist", "chnlist", "chnroute", "geoip", "geosite"}

// toDomains normalizes common list formats into one domain per line: plain domains, dnsmasq server=/d/ip, ipset=/d/x
func toDomains(b []byte) []byte {
	var out bytes.Buffer
	sc := bufio.NewScanner(bytes.NewReader(b))
	sc.Buffer(make([]byte, 1024*1024), 1024*1024)
	for sc.Scan() {
		l := strings.TrimSpace(sc.Text())
		if l == "" || strings.HasPrefix(l, "#") || strings.HasPrefix(l, "!") {
			continue
		}
		if strings.HasPrefix(l, "server=/") || strings.HasPrefix(l, "ipset=/") || strings.HasPrefix(l, "nftset=/") {
			parts := strings.Split(l, "/")
			if len(parts) >= 2 {
				l = parts[1]
			}
		}
		l = strings.TrimPrefix(strings.TrimPrefix(l, "full:"), "domain:")
		if strings.ContainsAny(l, " :/*@") {
			continue
		}
		out.WriteString(strings.TrimPrefix(l, "."))
		out.WriteByte('\n')
	}
	return out.Bytes()
}

func writeAtomic(path string, b []byte, mode os.FileMode) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, mode); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// mergeLines merges multiple sources and deduplicates, keeping first-seen order
func mergeLines(parts [][]byte) []byte {
	seen := map[string]bool{}
	var out bytes.Buffer
	for _, p := range parts {
		sc := bufio.NewScanner(bytes.NewReader(p))
		sc.Buffer(make([]byte, 1024*1024), 1024*1024)
		for sc.Scan() {
			l := strings.TrimSpace(sc.Text())
			if l == "" || strings.HasPrefix(l, "#") || seen[l] {
				continue
			}
			seen[l] = true
			out.WriteString(l + "\n")
		}
	}
	return out.Bytes()
}

// updateRuleLists downloads the given lists; returns the entry count of each (byte count for geo files).
// If any source of a list fails to download, the old file is kept, to avoid misrouting from a partially merged list.
func updateRuleLists(items []string, viaProxy bool) (map[string]int, error) {
	defer debug.FreeOSMemory() // downloaded geo files are often over ten MB; give the memory back right after use
	c := getConfig()
	res := map[string]int{}
	var errs []string
	for _, it := range items {
		var srcs []string
		var dst string
		switch it {
		case "gfwlist":
			srcs, dst = c.Rules.GFWListURLs, listFile("gfwlist.txt")
		case "chnlist":
			srcs, dst = c.Rules.ChnListURLs, listFile("chnlist.txt")
		case "chnroute":
			srcs, dst = c.Rules.ChnRouteURLs, listFile("chnroute.txt")
		case "geoip":
			srcs, dst = []string{c.Rules.GeoIPURL}, filepath.Join(ShareDir, "geoip.dat")
		case "geosite":
			srcs, dst = []string{c.Rules.GeositeURL}, filepath.Join(ShareDir, "geosite.dat")
		default:
			continue
		}
		var parts [][]byte
		failed := false
		for _, src := range srcs {
			if src = strings.TrimSpace(src); src == "" {
				continue
			}
			b, err := httpGet(src, viaProxy, "", 64<<20)
			if err != nil {
				errs = append(errs, it+": "+err.Error())
				failed = true
				break
			}
			if it == "gfwlist" || it == "chnlist" {
				b = toDomains(b)
			}
			parts = append(parts, b)
		}
		if failed || len(parts) == 0 {
			continue
		}
		var b []byte
		if it == "geoip" || it == "geosite" {
			b = parts[0]
		} else {
			b = mergeLines(parts)
		}
		if len(b) == 0 {
			errs = append(errs, it+": empty")
			continue
		}
		if err := writeAtomic(dst, b, 0644); err != nil {
			errs = append(errs, it+": "+err.Error())
			continue
		}
		if it == "geoip" || it == "geosite" {
			res[it] = len(b)
		} else {
			res[it] = bytes.Count(b, []byte{'\n'})
		}
	}
	c = getConfig()
	c.Rules.LastUpdate = time.Now().Unix()
	saveConfig(c)
	if c.Enabled {
		reconcile(c)
	}
	if len(errs) > 0 {
		return res, fmt.Errorf("%s", strings.Join(errs, "; "))
	}
	return res, nil
}

func hRulesUpdate(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Items    []string `json:"items"`
		ViaProxy bool     `json:"viaProxy"`
	}
	json.NewDecoder(r.Body).Decode(&in)
	if len(in.Items) == 0 {
		in.Items = allRuleLists
	}
	res, err := updateRuleLists(in.Items, in.ViaProxy)
	if err != nil && len(res) == 0 {
		failCode(w, 500, "update_failed", err.Error())
		return
	}
	p := map[string]interface{}{"n": len(res), "failed": len(in.Items) - len(res)}
	if err != nil {
		p["detail"] = err.Error()
	}
	result(w, "rules_updated", p)
}

// hRulesInfo list file status
func hRulesInfo(w http.ResponseWriter, r *http.Request) {
	info := map[string]interface{}{}
	files := map[string]string{
		"gfwlist": listFile("gfwlist.txt"), "chnlist": listFile("chnlist.txt"), "chnroute": listFile("chnroute.txt"),
		"geoip": filepath.Join(ShareDir, "geoip.dat"), "geosite": filepath.Join(ShareDir, "geosite.dat"),
	}
	for k, f := range files {
		st, err := os.Stat(f)
		if err != nil {
			info[k] = nil
			continue
		}
		info[k] = map[string]interface{}{"size": st.Size(), "mtime": st.ModTime().Unix()}
	}
	ok(w, info)
}
