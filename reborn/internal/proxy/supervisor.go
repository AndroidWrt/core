// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).

package proxy

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/AndroidWrt/core/reborn/internal/config"
	"github.com/AndroidWrt/core/reborn/internal/sys"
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
	curIC  Interceptor
)

func XrayBin() string     { return filepath.Join(sys.BinDir, "xray") }
func SmartdnsBin() string { return filepath.Join(sys.BinDir, "smartdns") }

func SmartdnsRunning() bool {
	supMu.Lock()
	p := smartP
	supMu.Unlock()
	return p.alive()
}

func XrayRunning() bool {
	supMu.Lock()
	p := xrayP
	supMu.Unlock()
	return p.alive()
}

func ActiveMode() string {
	supMu.Lock()
	ic := curIC
	supMu.Unlock()
	if ic == nil {
		return ""
	}
	return ic.Name()
}

type StatusSnapshot struct {
	XrayRunning     bool
	XrayPID         int
	XrayStarted     time.Time
	XrayLastErr     string
	SmartdnsRunning bool
	SmartdnsPID     int
	SmartdnsStarted time.Time
	SmartdnsLastErr string
	ActiveMode      string
}

func Snapshot() StatusSnapshot {
	supMu.Lock()
	defer supMu.Unlock()
	var ss StatusSnapshot
	if xrayP != nil {
		ss.XrayRunning = xrayP.alive()
		if ss.XrayRunning {
			ss.XrayPID = xrayP.cmd.Process.Pid
		}
		ss.XrayStarted = xrayP.Started
		ss.XrayLastErr = xrayP.LastErr
	}
	if smartP != nil {
		ss.SmartdnsRunning = smartP.alive()
		if ss.SmartdnsRunning {
			ss.SmartdnsPID = smartP.cmd.Process.Pid
		}
		ss.SmartdnsStarted = smartP.Started
		ss.SmartdnsLastErr = smartP.LastErr
	}
	if curIC != nil {
		ss.ActiveMode = curIC.Name()
	}
	return ss
}

func logFile(name string) (*os.File, error) {
	return os.OpenFile(filepath.Join(sys.LogDir, name), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644)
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

func (p *Proc) settle(d time.Duration, logName string) error {
	select {
	case <-p.exited:
		detail := p.LastErr
		if b, err := sys.TailFile(filepath.Join(sys.LogDir, logName), 20); err == nil {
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

func killStray(bin string) {
	sys.Run("/system/bin/pkill", "-f", bin)
	for i := 0; i < 20; i++ {
		if out, _ := sys.Run("/system/bin/pgrep", "-f", bin); out == "" {
			return
		}
		time.Sleep(150 * time.Millisecond)
	}
	sys.Run("/system/bin/pkill", "-9", "-f", bin)
	time.Sleep(200 * time.Millisecond)
}

func CleanupStaleCores() {
	killStray(XrayBin())
	killStray(SmartdnsBin())
}

func startXray(c *config.Config) error {
	cfgPath, err := BuildXrayConfig(c)
	if err != nil {
		return fmt.Errorf("generate xray config: %w", err)
	}
	stopProc(xrayP)
	killStray(XrayBin())
	env := []string{"XRAY_LOCATION_ASSET=" + sys.ShareDir}
	p, err := startProc("xray", XrayBin(), []string{"run", "-c", cfgPath}, env, "xray.log")
	if err != nil {
		return err
	}
	xrayP = p
	return p.settle(1500*time.Millisecond, "xray.log")
}

func startSmartdns(c *config.Config) error {
	cfgPath, err := BuildSmartdnsConfig(c)
	if err != nil {
		return fmt.Errorf("generate smartdns config: %w", err)
	}
	stopProc(smartP)
	killStray(SmartdnsBin())
	p, err := startProc("smartdns", SmartdnsBin(), []string{"-f", "-c", cfgPath}, nil, "smartdns.log")
	if err != nil {
		return err
	}
	smartP = p
	return p.settle(800*time.Millisecond, "smartdns.log")
}

func Reconcile(c *config.Config) error {
	supMu.Lock()
	defer supMu.Unlock()

	sys.EnsureDirs()

	stopAll := func() {
		for _, b := range backends {
			b.Clear()
		}
		stopProc(xrayP)
		stopProc(smartP)
		killStray(XrayBin())
		killStray(SmartdnsBin())
		xrayP, smartP, curIC = nil, nil, nil
	}
	if !c.Enabled {
		stopAll()
		return nil
	}

	fail := func(err error) error {
		stopAll()
		return err
	}
	ic := PickInterceptor(c)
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
