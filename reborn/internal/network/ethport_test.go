// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).

package network

import (
	"errors"
	"reflect"
	"testing"

	"github.com/AndroidWrt/core/reborn/internal/sys"
)

type ethFakes struct {
	prop     string
	setErr   error
	linkErr  error
	ifaces   []string
	steps    []string
	supports bool
}

func newEthFakes(t *testing.T) *ethFakes {
	t.Helper()
	oldSup, oldGet, oldSet, oldLink, oldIfaces, oldWait := ethTetherSupported, ethGetprop, ethSetprop, ethLink, ethIfaces, ethLinkWait
	t.Cleanup(func() {
		ethTetherSupported, ethGetprop, ethSetprop, ethLink, ethIfaces, ethLinkWait = oldSup, oldGet, oldSet, oldLink, oldIfaces, oldWait
	})
	f := &ethFakes{prop: "true", ifaces: []string{"eth0"}, supports: true}
	ethLinkWait = 0
	ethTetherSupported = func() bool { return f.supports }
	ethGetprop = func(k string) string {
		if k != ethTetherProp {
			t.Fatalf("getprop %s", k)
		}
		return f.prop
	}
	ethSetprop = func(k, v string) error {
		f.steps = append(f.steps, "setprop "+v)
		if f.setErr != nil {
			return f.setErr
		}
		f.prop = v
		return nil
	}
	ethLink = func(iface string, up bool) error {
		s := "down"
		if up {
			s = "up"
		}
		f.steps = append(f.steps, iface+" "+s)
		return f.linkErr
	}
	ethIfaces = func() []string { return f.ifaces }
	return f
}

func TestEthPortSwitch(t *testing.T) {
	f := newEthFakes(t)
	if err := SetEthPortMode("wan"); err != nil {
		t.Fatal(err)
	}
	if want := []string{"eth0 down", "setprop false", "eth0 up"}; !reflect.DeepEqual(f.steps, want) {
		t.Errorf("lan → wan: %v, want %v", f.steps, want)
	}
	if st := GetEthPortState(); !st.Supported || st.Iface != "eth0" || st.Mode != "wan" {
		t.Errorf("state after the switch: %+v", st)
	}

	f.steps = nil
	if err := SetEthPortMode("wan"); err != nil || f.steps != nil {
		t.Errorf("already wan: %v, steps %v (want nothing done)", err, f.steps)
	}

	f.steps = nil
	if err := SetEthPortMode("lan"); err != nil || f.prop != "true" {
		t.Errorf("wan → lan: %v, property %q", err, f.prop)
	}
	if want := []string{"eth0 down", "setprop true", "eth0 up"}; !reflect.DeepEqual(f.steps, want) {
		t.Errorf("wan → lan: %v, want %v", f.steps, want)
	}

	if err := SetEthPortMode("bridge"); sys.ErrCode(err) != "bad_request" {
		t.Errorf("unknown mode: %v", err)
	}
}

func TestEthPortSetpropFails(t *testing.T) {
	f := newEthFakes(t)
	f.setErr = sys.Cerr("setprop_failed", ethTetherProp)
	if err := SetEthPortMode("wan"); sys.ErrCode(err) != "setprop_failed" {
		t.Errorf("err %v, want setprop_failed", err)
	}
	if want := []string{"eth0 down", "setprop false", "eth0 up"}; !reflect.DeepEqual(f.steps, want) {
		t.Errorf("steps %v, want the link back up: %v", f.steps, want)
	}
	if f.prop != "true" {
		t.Errorf("property %q changed", f.prop)
	}

	f.setErr, f.steps, f.linkErr = nil, nil, errors.New("no such device")
	if err := SetEthPortMode("wan"); sys.ErrCode(err) != "link_failed" || !reflect.DeepEqual(f.steps, []string{"eth0 down"}) {
		t.Errorf("link down failed: %v, steps %v (want link_failed before the property is touched)", err, f.steps)
	}
}

func TestEthPortZone(t *testing.T) {
	f := newEthFakes(t)
	if z := EthPortZone("eth0"); z != "lan" {
		t.Errorf("eth0 in LAN mode: %s", z)
	}
	if z := EthPortZone("eth1"); z != "wan" {
		t.Errorf("another Ethernet interface: %s", z)
	}
	f.prop = "false"
	if z := EthPortZone("eth0"); z != "wan" {
		t.Errorf("eth0 in WAN mode: %s", z)
	}
	f.prop, f.supports = "true", false
	if z := EthPortZone("eth0"); z != "wan" {
		t.Errorf("AOSP ethernet-service with the property set anyway: %s", z)
	}
}

func TestEthPortUnsupported(t *testing.T) {
	f := newEthFakes(t)
	f.supports = false
	if st := GetEthPortState(); st.Supported || st.Reason != "ethport_unsupported" {
		t.Errorf("no vendor service: %+v", st)
	}
	if err := SetEthPortMode("wan"); sys.ErrCode(err) != "ethport_unsupported" || f.steps != nil {
		t.Errorf("switch without the vendor service: %v, steps %v", err, f.steps)
	}
	f.supports, f.ifaces = true, nil
	if st := GetEthPortState(); st.Supported || st.Reason != "ethport_missing" {
		t.Errorf("no eth interface: %+v", st)
	}
	if err := SetEthPortMode("wan"); sys.ErrCode(err) != "ethport_missing" {
		t.Errorf("switch without an eth interface: %v", err)
	}
}
