package main

import (
	"archive/zip"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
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

// httpClientMaybeProxy goes through the local socks proxy when needed
func httpClientMaybeProxy(viaProxy bool) *http.Client {
	tr := &http.Transport{}
	if viaProxy {
		c := getConfig()
		p, _ := url.Parse(fmt.Sprintf("socks5://127.0.0.1:%d", c.SocksPort))
		tr.Proxy = http.ProxyURL(p)
	}
	return &http.Client{Timeout: 120 * time.Second, Transport: tr}
}

func ghLatest(api string, viaProxy bool) (*ghRelease, error) {
	cl := httpClientMaybeProxy(viaProxy)
	req, _ := http.NewRequest("GET", api, nil)
	req.Header.Set("User-Agent", "AndroidWrt/1.0")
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

func hUpdateCheck(w http.ResponseWriter, r *http.Request) {
	viaProxy := r.URL.Query().Get("proxy") == "1"
	var infos []UpdateInfo

	if rel, err := ghLatest(xrayAPI, viaProxy); err == nil {
		info := UpdateInfo{Component: "xray", Current: binVersion(xrayBin(), "version"), Latest: rel.TagName}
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
		info := UpdateInfo{Component: "smartdns", Current: binVersion(smartdnsBin(), "-v"), Latest: rel.TagName}
		for _, a := range rel.Assets {
			if a.Name == "smartdns-aarch64" {
				info.Asset = a.Name
				info.URL = a.URL
			}
		}
		info.HasUpdate = info.Latest != ""
		infos = append(infos, info)
	}
	ok(w, infos)
}

func hUpdate(w http.ResponseWriter, r *http.Request) {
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
		failCode(w, 400, "unknown_component", in.Component)
		return
	}
	if err != nil {
		failErr(w, 500, "update_failed", err)
		return
	}
	result(w, "core_updated", map[string]interface{}{"component": in.Component, "version": ver})
}

func download(u string, viaProxy bool, dst string) error {
	cl := httpClientMaybeProxy(viaProxy)
	req, _ := http.NewRequest("GET", u, nil)
	req.Header.Set("User-Agent", "AndroidWrt/1.0")
	resp, err := cl.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("download: HTTP %d", resp.StatusCode)
	}
	f, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = io.Copy(f, resp.Body)
	return err
}

// isELF checks that the file is an ELF, to avoid writing a broken binary
func isELF(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	magic := make([]byte, 4)
	if _, err := f.Read(magic); err != nil {
		return false
	}
	return magic[0] == 0x7f && magic[1] == 'E' && magic[2] == 'L' && magic[3] == 'F'
}

func installBinary(src, dstName string) error {
	if !isELF(src) {
		return fmt.Errorf("%s: downloaded file is not a valid ELF binary", dstName)
	}
	dst := filepath.Join(BinDir, dstName)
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
	tmp := filepath.Join(RunDir, "xray-dl.zip")
	if err := download(url, viaProxy, tmp); err != nil {
		return "", err
	}
	defer os.Remove(tmp)
	// Extract xray + geo into a temp directory
	exDir := filepath.Join(RunDir, "xray-ex")
	os.RemoveAll(exDir)
	os.MkdirAll(exDir, 0755)
	if err := unzip(tmp, exDir); err != nil {
		return "", err
	}
	if err := installBinary(filepath.Join(exDir, "xray"), "xray"); err != nil {
		return "", err
	}
	// Sync geo data
	for _, g := range []string{"geoip.dat", "geosite.dat"} {
		src := filepath.Join(exDir, g)
		if _, err := os.Stat(src); err == nil {
			copyFile(src, filepath.Join(ShareDir, g))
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
	tmp := filepath.Join(RunDir, "smartdns-dl")
	if err := download(url, viaProxy, tmp); err != nil {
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
		tmp := filepath.Join(RunDir, name+".dl")
		if err := download(u, viaProxy, tmp); err != nil {
			return "", fmt.Errorf("%s: %w", name, err)
		}
		if err := os.Rename(tmp, filepath.Join(ShareDir, name)); err != nil {
			return "", err
		}
	}
	restartIfRunning()
	return "", nil
}

func restartIfRunning() {
	c := getConfig()
	if c.Enabled {
		reconcile(c)
	}
}

func unzip(src, dst string) error {
	r, err := zip.OpenReader(src)
	if err != nil {
		return err
	}
	defer r.Close()
	for _, f := range r.File {
		if f.FileInfo().IsDir() {
			continue
		}
		name := filepath.Base(f.Name)
		rc, err := f.Open()
		if err != nil {
			return err
		}
		out, err := os.Create(filepath.Join(dst, name))
		if err != nil {
			rc.Close()
			return err
		}
		io.Copy(out, rc)
		out.Close()
		rc.Close()
	}
	return nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer out.Close()
	_, err = io.Copy(out, in)
	return err
}
