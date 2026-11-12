// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).

package config

import (
	"encoding/json"
	"log"
	"os"
	"sync"
	"time"

	"github.com/AndroidWrt/core/reborn/internal/sys"
)

var (
	cfgMu sync.RWMutex
	cfg   *Config

	// OnApply is wired by internal/server to apply a newly loaded config across subsystems.
	OnApply func(*Config)
)

// cfgStamp records the config file state at this process's last read/write, used to detect external edits
var cfgStamp struct {
	mod  time.Time
	size int64
}

func stampLocked() {
	if st, err := os.Stat(sys.CfgPath); err == nil {
		cfgStamp.mod, cfgStamp.size = st.ModTime(), st.Size()
	}
}

func Load() *Config {
	cfgMu.Lock()
	defer cfgMu.Unlock()
	os.MkdirAll(sys.EtcDir, 0755)
	for _, m := range [][2]string{{sys.OldCfgPath, sys.CfgPath}, {sys.OldNetctlPath, sys.NetctlPath}} {
		if _, err := os.Stat(m[1]); os.IsNotExist(err) && os.Rename(m[0], m[1]) == nil {
			os.Chmod(m[1], 0600)
			log.Printf("config: moved %s to %s", m[0], m[1])
		}
	}
	c := DefaultConfig()
	b, err := os.ReadFile(sys.CfgPath)
	if err == nil {
		_ = json.Unmarshal(b, c)
	}
	stampLocked()
	// Fill in missing defaults
	if c.PanelPort == 0 {
		c.PanelPort = 9000
	}
	if c.TproxyPort == 0 {
		c.TproxyPort = 12345
	}
	if c.SocksPort == 0 {
		c.SocksPort = 1080
	}
	if c.DNS.ListenPort == 0 {
		c.DNS.ListenPort = 5335
	}
	if c.LogLevel == "" {
		c.LogLevel = "warning"
	}
	if c.System.Hostname == "" {
		c.System.Hostname = "AndroidWrt"
	}
	if c.System.Lang == "" {
		c.System.Lang = "auto"
	}
	if c.SSH.Port == 0 {
		c.SSH.Port = 22
	}
	if !InterModes[c.Intercept] {
		c.Intercept = "auto"
	}
	if c.UPnP.Port == 0 {
		c.UPnP.Port = 5000
	}
	if c.UPnP.NotifyInterval == 0 {
		c.UPnP.NotifyInterval = 30
	}
	if c.UPnP.UUID == "" {
		c.UPnP.UUID = sys.NewUUID() // saved with the next config write; stable from then on
	}
	MigrateProxy(c)
	NormalizeLists(c)
	// Default auth admin/admin
	if c.Auth.Username == "" || c.Auth.PassHash == "" {
		c.Auth.Username = "admin"
		c.Auth.SetPassword("admin")
	}
	cfg = c
	return c
}

func Get() *Config {
	cfgMu.RLock()
	defer cfgMu.RUnlock()
	return cfg
}

func Set(c *Config) {
	cfgMu.Lock()
	cfg = c
	cfgMu.Unlock()
}

func Save(c *Config) error {
	cfgMu.Lock()
	defer cfgMu.Unlock()
	NormalizeLists(c)
	cfg = c
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	os.MkdirAll(sys.EtcDir, 0755)
	tmp := sys.CfgPath + ".tmp"
	// Contains the password hash and node credentials; readable by root only
	if err := os.WriteFile(tmp, b, 0600); err != nil {
		return err
	}
	if err := os.Rename(tmp, sys.CfgPath); err != nil {
		return err
	}
	stampLocked()
	return nil
}

// Apply makes a freshly loaded config take effect as a whole (after a manual edit, backup restore or reset)
func Apply(c *Config) {
	if OnApply != nil {
		OnApply(c)
	}
}

// Watch reloads etc/config.json after it is edited by hand (SSH / SFTP), the equivalent of OpenWrt's reload_config.
// If the file is not valid JSON, the running config is kept until the next edit.
func Watch() {
	for range time.Tick(2 * time.Second) {
		st, err := os.Stat(sys.CfgPath)
		if err != nil {
			continue
		}
		cfgMu.Lock()
		same := st.ModTime().Equal(cfgStamp.mod) && st.Size() == cfgStamp.size
		if !same {
			cfgStamp.mod, cfgStamp.size = st.ModTime(), st.Size()
		}
		cfgMu.Unlock()
		if same {
			continue
		}
		b, err := os.ReadFile(sys.CfgPath)
		var probe map[string]json.RawMessage
		if err == nil {
			err = json.Unmarshal(b, &probe)
		}
		if err != nil {
			log.Printf("config: %s changed but cannot be parsed, keeping the running configuration: %v", sys.CfgPath, err)
			continue
		}
		log.Printf("config: %s changed on disk, reloading", sys.CfgPath)
		Apply(Load())
	}
}
