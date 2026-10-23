package main

import (
	"embed"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
	"strings"
	"time"
	_ "time/tzdata" // Android has no /etc/localtime or zoneinfo, so the time zone data is bundled
)

//go:embed web
var webFS embed.FS

var startedAt = time.Now()

func main() {
	var portOverride int
	var noApply bool
	flag.IntVar(&portOverride, "port", 0, "override web panel port")
	flag.BoolVar(&noApply, "no-apply", false, "do not restore proxy rules on startup")
	flag.Parse()

	setLocalTimezone()
	ensureDirs()
	cleanupStaleCores() // clean up orphaned xray/smartdns processes left by the previous instance
	c := loadConfig()
	loadSessions()
	go autoUpdater()
	go watchConfig()
	sshApply(c)
	if err := fwApply(c, true); err != nil {
		log.Printf("firewall: %v", err)
	}
	go fwWatch()
	if portOverride > 0 {
		c.PanelPort = portOverride
	}

	// On startup, restore the saved state automatically (start-on-boot case)
	if c.Enabled && !noApply {
		go func() {
			time.Sleep(1 * time.Second)
			if err := reconcile(c); err != nil {
				log.Printf("restore on startup failed: %v", err)
			} else {
				log.Printf("transparent proxy restored from saved state")
			}
		}()
	}

	sub, _ := fs.Sub(webFS, "web")
	mux := http.NewServeMux()
	mux.Handle("/", cacheHeaders(http.FileServer(http.FS(sub))))
	registerAPI(mux)

	addr := fmt.Sprintf(":%d", c.PanelPort)
	log.Printf("AndroidWrt web panel listening on http://0.0.0.0%s", addr)
	srv := &http.Server{Addr: addr, Handler: authMiddleware(mux)}
	if err := srv.ListenAndServe(); err != nil {
		log.Printf("web panel exited: %v", err)
		os.Exit(1)
	}
}

// setLocalTimezone sets time.Local from the Android system time zone so logs show local time, like LuCI
func setLocalTimezone() {
	if tz := getprop("persist.sys.timezone"); tz != "" {
		if loc, err := time.LoadLocation(tz); err == nil {
			time.Local = loc
		}
	}
}

// cacheHeaders: the entry page is revalidated every time (takes effect right after an upgrade); hashed static assets are cached long-term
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
