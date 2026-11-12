// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).

//go:build !linux

package services

import (
	"net"
	"syscall"
)

func joinGroupOnIface(syscall.RawConn, *net.Interface, net.IP) {}
func setMulticastIf(syscall.RawConn, *net.Interface)            {}
