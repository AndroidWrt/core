// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).

package proxy

import (
	"github.com/AndroidWrt/core/reborn/internal/config"
	"github.com/AndroidWrt/core/reborn/internal/firewall"
	"github.com/AndroidWrt/core/reborn/internal/sys"
)

// Interceptor defines the packet interception backend for transparent proxying.
type Interceptor interface {
	Name() string
	Available() error
	Apply(c *config.Config) error
	Clear()
}

type tproxyBackend struct{}

func (tproxyBackend) Name() string { return "tproxy" }

func (tproxyBackend) Available() error {
	if !sys.EuidRoot() {
		return sys.Cerr("root_required", "")
	}
	return nil
}

func (tproxyBackend) Apply(c *config.Config) error {
	_, err := firewall.ApplyTproxy(c)
	return err
}
func (tproxyBackend) Clear() {
	firewall.ClearTproxy("")
	firewall.TeardownRouting()
}

type vpnBackend struct{}

func (vpnBackend) Name() string               { return "vpn" }
func (vpnBackend) Available() error           { return sys.Cerr("vpn_unavailable", "Android VPN mode requires the unprivileged agent") }
func (vpnBackend) Apply(*config.Config) error { return vpnBackend{}.Available() }
func (vpnBackend) Clear()                     {}

var backends = []Interceptor{tproxyBackend{}, vpnBackend{}}

// PickInterceptor selects the interception backend configured or inferred from privileges.
func PickInterceptor(c *config.Config) Interceptor {
	switch c.Intercept {
	case "tproxy":
		return tproxyBackend{}
	case "vpn":
		return vpnBackend{}
	default:
		if sys.EuidRoot() {
			return tproxyBackend{}
		}
		return vpnBackend{}
	}
}

type InterceptInfo struct {
	Backend   string `json:"backend"`
	Available bool   `json:"available"`
	Reason    string `json:"reason,omitempty"`
}

func InterceptStatus(c *config.Config) InterceptInfo {
	ic := PickInterceptor(c)
	err := ic.Available()
	info := InterceptInfo{Backend: ic.Name(), Available: err == nil}
	if err != nil {
		info.Reason = sys.ErrCode(err)
	}
	return info
}
