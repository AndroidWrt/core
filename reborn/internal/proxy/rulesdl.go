// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).

package proxy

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

	"github.com/AndroidWrt/core/reborn/internal/config"
	"github.com/AndroidWrt/core/reborn/internal/httpx"
	"github.com/AndroidWrt/core/reborn/internal/sys"
)

var allRuleLists = []string{"gfwlist", "chnlist", "chnroute", "geoip", "geosite"}

func listFile(name string) string {
	return filepath.Join(sys.ShareDir, "rules", name)
}

func mergeLines(parts [][]byte) []byte {
	seen := map[string]bool{}
	var out bytes.Buffer
	for _, p := range parts {
		sc := bufio.NewScanner(bytes.NewReader(p))
		for sc.Scan() {
			l := strings.TrimSpace(sc.Text())
			if l == "" || strings.HasPrefix(l, "#") || seen[l] {
				continue
			}
			seen[l] = true
			out.WriteString(l)
			out.WriteByte('\n')
		}
	}
	return out.Bytes()
}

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

func UpdateRuleLists(items []string, viaProxy bool) (map[string]int, error) {
	defer debug.FreeOSMemory()
	c := config.Get()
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
			srcs, dst = []string{c.Rules.GeoIPURL}, filepath.Join(sys.ShareDir, "geoip.dat")
		case "geosite":
			srcs, dst = []string{c.Rules.GeositeURL}, filepath.Join(sys.ShareDir, "geosite.dat")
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
		os.MkdirAll(filepath.Dir(dst), 0755)
		if err := sys.WriteAtomic(dst, b, 0644); err != nil {
			errs = append(errs, it+": "+err.Error())
			continue
		}
		if it == "geoip" || it == "geosite" {
			res[it] = len(b)
		} else {
			res[it] = bytes.Count(b, []byte{'\n'})
		}
	}
	c = config.Get()
	c.Rules.LastUpdate = time.Now().Unix()
	config.Save(c)
	if c.Enabled {
		Reconcile(c)
	}
	if len(errs) > 0 {
		return res, fmt.Errorf("%s", strings.Join(errs, "; "))
	}
	return res, nil
}

func HRulesUpdate(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Items    []string `json:"items"`
		ViaProxy bool     `json:"viaProxy"`
	}
	json.NewDecoder(r.Body).Decode(&in)
	if len(in.Items) == 0 {
		in.Items = allRuleLists
	}
	res, err := UpdateRuleLists(in.Items, in.ViaProxy)
	if err != nil && len(res) == 0 {
		httpx.FailCode(w, 500, "update_failed", err.Error())
		return
	}
	p := map[string]interface{}{"n": len(res), "failed": len(in.Items) - len(res)}
	if err != nil {
		p["detail"] = err.Error()
	}
	httpx.Result(w, "rules_updated", p)
}

func HRulesInfo(w http.ResponseWriter, r *http.Request) {
	info := map[string]interface{}{}
	files := map[string]string{
		"gfwlist": listFile("gfwlist.txt"), "chnlist": listFile("chnlist.txt"), "chnroute": listFile("chnroute.txt"),
		"geoip": filepath.Join(sys.ShareDir, "geoip.dat"), "geosite": filepath.Join(sys.ShareDir, "geosite.dat"),
	}
	for k, f := range files {
		st, err := os.Stat(f)
		if err != nil {
			info[k] = nil
			continue
		}
		info[k] = map[string]interface{}{"size": st.Size(), "mtime": st.ModTime().Unix()}
	}
	httpx.OK(w, info)
}
