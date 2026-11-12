// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).

package netutil

import (
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"time"

	"github.com/AndroidWrt/core/reborn/internal/config"
)

// HTTPClientMaybeProxy goes through the local socks proxy when needed
func HTTPClientMaybeProxy(viaProxy bool) *http.Client {
	tr := &http.Transport{}
	if viaProxy {
		c := config.Get()
		p, _ := url.Parse(fmt.Sprintf("socks5://127.0.0.1:%d", c.SocksPort))
		tr.Proxy = http.ProxyURL(p)
	}
	return &http.Client{Timeout: 120 * time.Second, Transport: tr}
}

func Download(u string, viaProxy bool, dst string) error {
	cl := HTTPClientMaybeProxy(viaProxy)
	req, _ := http.NewRequest("GET", u, nil)
	req.Header.Set("User-Agent", "AndroidWrt/1.0 (+https://androidwrt.org)")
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
