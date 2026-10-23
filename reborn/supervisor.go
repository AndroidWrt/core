package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
)

type Proc struct {
	Name    string
	cmd     *exec.Cmd
	Started time.Time
	LastErr string
	exited  chan struct{}
}

var (
	supMu  sync.Mutex
	xrayP  *Proc
	smartP *Proc
	curIC  Interceptor // backend whose interception is currently applied; nil when off
)

func xrayBin() string     { return filepath.Join(BinDir, "xray") }
func smartdnsBin() string { return filepath.Join(BinDir, "smartdns") }

func logFile(name string) (*os.File, error) {
	return os.OpenFile(filepath.Join(LogDir, name), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644)
}

func startProc(name, bin string, args []string, env []string, logName string) (*Proc, error) {
	lf, err := logFile(logName)
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(bin, args...)
	cmd.Stdout = lf
	cmd.Stderr = lf
	cmd.Env = append(os.Environ(), env...)
	if err := cmd.Start(); err != nil {
		lf.Close()
		return nil, err
	}
	p := &Proc{Name: name, cmd: cmd, Started: time.Now(), exited: make(chan struct{})}
	go func() {
		err := cmd.Wait()
		lf.Close()
		if err != nil {
			p.LastErr = err.Error()
		}
		close(p.exited)
	}()
	return p, nil
}

// settle waits for the cores to get through startup: with a bad config, xray / smartdns exit immediately.
// They must be confirmed alive before the forwarding rules are applied, otherwise traffic is sent to a port nobody listens on and hotspot clients lose connectivity.
func (p *Proc) settle(d time.Duration, logName string) error {
	select {
	case <-p.exited:
		detail := p.LastErr
		if b, err := tailFile(filepath.Join(LogDir, logName), 20); err == nil {
			for _, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
				if strings.Contains(l, "Failed to start") || strings.Contains(strings.ToLower(l), "error") {
					detail = strings.TrimSpace(l)
				}
			}
		}
		return fmt.Errorf("%s exited during startup: %s", p.Name, detail)
	case <-time.After(d):
		return nil
	}
}

func (p *Proc) alive() bool {
	if p == nil || p.cmd == nil || p.cmd.Process == nil {
		return false
	}
	// Probe liveness with signal 0 (note: must use syscall.Signal(0); passing nil is treated as an invalid signal)
	if err := p.cmd.Process.Signal(syscall.Signal(0)); err != nil {
		return false
	}
	return true
}

func stopProc(p *Proc) {
	if p == nil || p.cmd == nil || p.cmd.Process == nil {
		return
	}
	p.cmd.Process.Kill()
}

// killStray is a fallback cleanup by process name (prevents duplicate instances) and waits for the process to really exit so the port is released
func killStray(bin string) {
	run("/system/bin/pkill", "-f", bin)
	for i := 0; i < 20; i++ {
		if out, _ := run("/system/bin/pgrep", "-f", bin); out == "" {
			return
		}
		time.Sleep(150 * time.Millisecond)
	}
	// Force-kill if still alive
	run("/system/bin/pkill", "-9", "-f", bin)
	time.Sleep(200 * time.Millisecond)
}

// cleanupStaleCores cleans up orphaned core processes left by a previous rebornd at startup
func cleanupStaleCores() {
	killStray(xrayBin())
	killStray(smartdnsBin())
}

func startXray(c *Config) error {
	cfgPath, err := buildXrayConfig(c)
	if err != nil {
		return fmt.Errorf("generate xray config: %w", err)
	}
	stopProc(xrayP)
	killStray(xrayBin())
	env := []string{"XRAY_LOCATION_ASSET=" + ShareDir}
	p, err := startProc("xray", xrayBin(), []string{"run", "-c", cfgPath}, env, "xray.log")
	if err != nil {
		return err
	}
	xrayP = p
	return p.settle(1500*time.Millisecond, "xray.log")
}

func startSmartdns(c *Config) error {
	cfgPath, err := buildSmartdnsConfig(c)
	if err != nil {
		return fmt.Errorf("generate smartdns config: %w", err)
	}
	stopProc(smartP)
	killStray(smartdnsBin())
	// -f run in foreground, -c config, -x disable fork
	p, err := startProc("smartdns", smartdnsBin(), []string{"-f", "-c", cfgPath}, nil, "smartdns.log")
	if err != nil {
		return err
	}
	smartP = p
	return p.settle(800*time.Millisecond, "smartdns.log")
}

// reconcile brings the system to the target state according to the config
func reconcile(c *Config) error {
	supMu.Lock()
	defer supMu.Unlock()

	ensureDirs()

	stopAll := func() {
		// Every backend clears up, not just the current one: this also removes leftovers of a previous rebornd
		for _, b := range backends {
			b.Clear()
		}
		stopProc(xrayP)
		stopProc(smartP)
		killStray(xrayBin())
		killStray(smartdnsBin())
		xrayP, smartP, curIC = nil, nil, nil
	}
	if !c.Enabled {
		stopAll()
		return nil
	}

	// Turning on: DNS first, then the proxy core, interception last. If any step fails, go back to "all off" and leave no rules pointing at a dead port
	fail := func(err error) error {
		stopAll()
		return err
	}
	ic := pickInterceptor(c)
	if err := ic.Available(); err != nil {
		return fail(err)
	}
	if err := startSmartdns(c); err != nil {
		return fail(err)
	}
	if err := startXray(c); err != nil {
		return fail(err)
	}
	if curIC != nil && curIC != ic {
		curIC.Clear()
	}
	if err := ic.Apply(c); err != nil {
		return fail(err)
	}
	curIC = ic
	return nil
}

func ensureDirs() {
	for _, d := range []string{BinDir, ShareDir, RunDir, LogDir, EtcDir} {
		os.MkdirAll(d, 0755)
	}
}

// isRoot reports whether rebornd runs as root (determines the available capabilities)
func isRoot() bool {
	if os.Geteuid() == 0 {
		return true
	}
	// Fallback: can we escalate via su
	if out, err := run("/system/bin/sh", "-c", "su -c id -u 2>/dev/null"); err == nil && out == "0" {
		return true
	}
	return false
}
