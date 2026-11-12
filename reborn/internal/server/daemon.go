// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).

package server

import (
	"embed"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/AndroidWrt/core/reborn/internal/cellular"
	"github.com/AndroidWrt/core/reborn/internal/config"
	"github.com/AndroidWrt/core/reborn/internal/firewall"
	"github.com/AndroidWrt/core/reborn/internal/httpx"
	"github.com/AndroidWrt/core/reborn/internal/netutil"
	"github.com/AndroidWrt/core/reborn/internal/network"
	"github.com/AndroidWrt/core/reborn/internal/ops"
	"github.com/AndroidWrt/core/reborn/internal/platform"
	"github.com/AndroidWrt/core/reborn/internal/proxy"
	"github.com/AndroidWrt/core/reborn/internal/services"
	"github.com/AndroidWrt/core/reborn/internal/sys"
)

// WireHooks connects cross-package callbacks so lower-level packages stay free of import cycles.
func WireHooks() {
	netutil.SmartdnsRunning = proxy.SmartdnsRunning
	firewall.EthPortZone = network.EthPortZone
	firewall.UPnPActive = services.UPnPActive
	platform.SMSOffByBuild = cellular.OffByBuild
	platform.EthPortCap = func() platform.Cap {
		st := network.GetEthPortState()
		return platform.CapIf(st.Supported, st.Reason)
	}
	config.OnApply = func(c *config.Config) {
		services.SSHApply(c)
		services.UPnPApply(c)
		firewall.Apply(c, true)
		if err := proxy.Reconcile(c); err != nil {
			log.Printf("config: apply failed: %v", err)
		}
	}
}

// Run starts rebornd background loops, applies saved state, and serves the web panel and REST API.
func Run(webFS embed.FS, portOverride int, noApply bool) {
	WireHooks()
	setLocalTimezone()
	netutil.InstallResolver()
	sys.EnsureDirs()
	proxy.CleanupStaleCores() // clean up orphaned xray/smartdns processes left by the previous instance
	c := config.Load()
	httpx.LoadSessions()
	go proxy.AutoUpdater()
	go config.Watch()
	services.SSHApply(c)
	services.UPnPApply(c)
	go services.UPnPWatch()
	go services.DDNSWatch()
	go services.CronLoop()
	go ops.LiteAuto()
	if err := firewall.Apply(c, true); err != nil {
		log.Printf("firewall: %v", err)
	}
	go firewall.Watch()
	go cellular.Watch()
	go cellular.WatchSMS()
	if portOverride > 0 {
		c.PanelPort = portOverride
	}

	// On startup, restore the saved state automatically (start-on-boot case).
	if c.Enabled && !noApply {
		go func() {
			time.Sleep(1 * time.Second)
			if err := proxy.Reconcile(c); err != nil {
				log.Printf("restore on startup failed: %v", err)
			} else {
				log.Printf("transparent proxy restored from saved state")
			}
		}()
	}

	sub, _ := fs.Sub(webFS, "web")
	mux := http.NewServeMux()
	mux.Handle("/", cacheHeaders(http.FileServer(http.FS(sub))))
	RegisterRoutes(mux)

	addr := fmt.Sprintf(":%d", c.PanelPort)
	log.Printf("AndroidWrt web panel listening on http://0.0.0.0%s", addr)
	srv := &http.Server{Addr: addr, Handler: httpx.Middleware(mux)}
	if err := srv.ListenAndServe(); err != nil {
		log.Printf("web panel exited: %v", err)
		os.Exit(1)
	}
}

// setLocalTimezone sets time.Local from the Android system time zone so logs show local time, like LuCI.
func setLocalTimezone() {
	if tz := sys.Getprop("persist.sys.timezone"); tz != "" {
		if loc, err := time.LoadLocation(tz); err == nil {
			time.Local = loc
		}
	}
}

// cacheHeaders ensures the entry page is revalidated after upgrades while hashed static assets cache immutably.
func cacheHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/assets/") {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			w.Header().Set("Cache-Control", "no-cache")
		}
		next.ServeHTTP(w, r)
	})
}
