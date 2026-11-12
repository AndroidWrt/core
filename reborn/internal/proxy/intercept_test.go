// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).

package proxy

import (
	"errors"
	"os"
	"testing"

	"github.com/AndroidWrt/core/reborn/internal/config"
	"github.com/AndroidWrt/core/reborn/internal/sys"
)

func TestPickInterceptor(t *testing.T) {
	c := config.DefaultConfig()
	c.Intercept = "vpn"
	ic := PickInterceptor(c)
	var ce *sys.CodedErr
	if ic.Name() != "vpn" || !errors.As(ic.Available(), &ce) || ce.Code != "vpn_unavailable" {
		t.Errorf("vpn: got %s / %v", ic.Name(), ic.Available())
	}
	if st := InterceptStatus(c); st.Available || st.Reason != "vpn_unavailable" || st.Backend != "vpn" {
		t.Errorf("vpn status = %+v", st)
	}
	c.Intercept = "tproxy"
	if PickInterceptor(c).Name() != "tproxy" {
		t.Error("explicit tproxy not honoured")
	}
	c.Intercept = "auto"
	want := "vpn"
	if os.Geteuid() == 0 {
		want = "tproxy"
	}
	if got := PickInterceptor(c).Name(); got != want {
		t.Errorf("auto picked %s, want %s", got, want)
	}
}
