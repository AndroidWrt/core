// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).

package ops

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/AndroidWrt/core/reborn/internal/config"
	"github.com/AndroidWrt/core/reborn/internal/httpx"
	"github.com/AndroidWrt/core/reborn/internal/netutil"
	"github.com/AndroidWrt/core/reborn/internal/proxy"
	"github.com/AndroidWrt/core/reborn/internal/sys"
)

const (
	xrayAPI     = "https://api.github.com/repos/XTLS/Xray-core/releases/latest"
	smartdnsAPI = "https://api.github.com/repos/pymumu/smartdns/releases/latest"
)

type ghRelease struct {
	TagName string `json:"tag_name"`
	Assets  []struct {
		Name string `json:"name"`
		URL  string `json:"browser_download_url"`
		Size int64  `json:"size"`
	} `json:"assets"`
}

func ghLatest(api string, viaProxy bool) (*ghRelease, error) {
	cl := netutil.HTTPClientMaybeProxy(viaProxy)
	req, _ := http.NewRequest("GET", api, nil)
	req.Header.Set("User-Agent", "AndroidWrt/1.0 (+https://androidwrt.org)")
	resp, err := cl.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var rel ghRelease
	if err := json.NewDecoder(resp.Body).Decode(&rel); err != nil {
		return nil, err
	}
	return &rel, nil
}

type UpdateInfo struct {
	Component string `json:"component"`
	Current   string `json:"current"`
	Latest    string `json:"latest"`
	Asset     string `json:"asset"`
	URL       string `json:"url"`
	HasUpdate bool   `json:"hasUpdate"`
}

func HUpdateCheck(w http.ResponseWriter, r *http.Request) {
	viaProxy := r.URL.Query().Get("proxy") == "1"
	var infos []UpdateInfo

	if rel, err := ghLatest(xrayAPI, viaProxy); err == nil {
		info := UpdateInfo{Component: "xray", Current: netutil.BinVersion(proxy.XrayBin(), "version"), Latest: rel.TagName}
		for _, a := range rel.Assets {
			if a.Name == "Xray-android-arm64-v8a.zip" {
				info.Asset = a.Name
				info.URL = a.URL
			}
		}
		info.HasUpdate = info.Latest != "" && !strings.Contains(info.Current, strings.TrimPrefix(info.Latest, "v"))
		infos = append(infos, info)
	}
	if rel, err := ghLatest(smartdnsAPI, viaProxy); err == nil {
		info := UpdateInfo{Component: "smartdns", Current: netutil.BinVersion(proxy.SmartdnsBin(), "-v"), Latest: rel.TagName}
		for _, a := range rel.Assets {
			if a.Name == "smartdns-aarch64" {
				info.Asset = a.Name
				info.URL = a.URL
			}
		}
		info.HasUpdate = info.Latest != ""
		infos = append(infos, info)
	}
	httpx.OK(w, infos)
}

func HUpdate(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Component string `json:"component"` // xray|smartdns|geo
		ViaProxy  bool   `json:"viaProxy"`
	}
	json.NewDecoder(r.Body).Decode(&in)
	var ver string
	var err error
	switch in.Component {
	case "xray":
		ver, err = updateXray(in.ViaProxy)
	case "smartdns":
		ver, err = updateSmartdns(in.ViaProxy)
	case "geo":
		ver, err = updateGeo(in.ViaProxy)
	default:
		httpx.FailCode(w, 400, "unknown_component", in.Component)
		return
	}
	if err != nil {
		httpx.FailErr(w, 500, "update_failed", err)
		return
	}
	httpx.Result(w, "core_updated", map[string]interface{}{"component": in.Component, "version": ver})
}

func installBinary(src, dstName string) error {
	if !sys.IsELF(src) {
		return fmt.Errorf("%s: downloaded file is not a valid ELF binary", dstName)
	}
	dst := filepath.Join(sys.BinDir, dstName)
	bak := dst + ".bak"
	os.Rename(dst, bak)
	if err := os.Rename(src, dst); err != nil {
		os.Rename(bak, dst) // roll back
		return err
	}
	os.Chmod(dst, 0755)
	return nil
}

func updateXray(viaProxy bool) (string, error) {
	rel, err := ghLatest(xrayAPI, viaProxy)
	if err != nil {
		return "", err
	}
	var url string
	for _, a := range rel.Assets {
		if a.Name == "Xray-android-arm64-v8a.zip" {
			url = a.URL
		}
	}
	if url == "" {
		return "", fmt.Errorf("release asset Xray-android-arm64-v8a.zip not found")
	}
	tmp := filepath.Join(sys.RunDir, "xray-dl.zip")
	if err := netutil.Download(url, viaProxy, tmp); err != nil {
		return "", err
	}
	defer os.Remove(tmp)
	// Extract xray + geo into a temp directory
	exDir := filepath.Join(sys.RunDir, "xray-ex")
	os.RemoveAll(exDir)
	os.MkdirAll(exDir, 0755)
	if err := sys.Unzip(tmp, exDir); err != nil {
		return "", err
	}
	if err := installBinary(filepath.Join(exDir, "xray"), "xray"); err != nil {
		return "", err
	}
	// Sync geo data
	for _, g := range []string{"geoip.dat", "geosite.dat"} {
		src := filepath.Join(exDir, g)
		if _, err := os.Stat(src); err == nil {
			sys.CopyFile(src, filepath.Join(sys.ShareDir, g))
		}
	}
	os.RemoveAll(exDir)
	restartIfRunning()
	return rel.TagName, nil
}

func updateSmartdns(viaProxy bool) (string, error) {
	rel, err := ghLatest(smartdnsAPI, viaProxy)
	if err != nil {
		return "", err
	}
	var url string
	for _, a := range rel.Assets {
		if a.Name == "smartdns-aarch64" {
			url = a.URL
		}
	}
	if url == "" {
		return "", fmt.Errorf("release asset smartdns-aarch64 not found")
	}
	tmp := filepath.Join(sys.RunDir, "smartdns-dl")
	if err := netutil.Download(url, viaProxy, tmp); err != nil {
		return "", err
	}
	if err := installBinary(tmp, "smartdns"); err != nil {
		os.Remove(tmp)
		return "", err
	}
	restartIfRunning()
	return rel.TagName, nil
}

// updateGeo updates geoip/geosite from the Loyalsoldier rule repositories
func updateGeo(viaProxy bool) (string, error) {
	files := map[string]string{
		"geoip.dat":   "https://github.com/Loyalsoldier/v2ray-rules-dat/releases/latest/download/geoip.dat",
		"geosite.dat": "https://github.com/Loyalsoldier/v2ray-rules-dat/releases/latest/download/geosite.dat",
	}
	for name, u := range files {
		tmp := filepath.Join(sys.RunDir, name+".dl")
		if err := netutil.Download(u, viaProxy, tmp); err != nil {
			return "", fmt.Errorf("%s: %w", name, err)
		}
		if err := os.Rename(tmp, filepath.Join(sys.ShareDir, name)); err != nil {
			return "", err
		}
	}
	restartIfRunning()
	return "", nil
}

func restartIfRunning() {
	c := config.Get()
	if c.Enabled {
		proxy.Reconcile(c)
	}
}
