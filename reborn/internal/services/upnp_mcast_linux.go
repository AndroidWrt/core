// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).

//go:build linux

package services

import (
	"net"
	"syscall"
)

func joinGroupOnIface(rc syscall.RawConn, in *net.Interface, group net.IP) {
	mreq := &syscall.IPMreqn{Ifindex: int32(in.Index)}
	copy(mreq.Multiaddr[:], group.To4())
	rc.Control(func(fd uintptr) {
		syscall.SetsockoptIPMreqn(int(fd), syscall.IPPROTO_IP, syscall.IP_ADD_MEMBERSHIP, mreq)
	})
}

func setMulticastIf(rc syscall.RawConn, in *net.Interface) {
	mreq := &syscall.IPMreqn{Ifindex: int32(in.Index)}
	rc.Control(func(fd uintptr) {
		syscall.SetsockoptIPMreqn(int(fd), syscall.IPPROTO_IP, syscall.IP_MULTICAST_IF, mreq)
		syscall.SetsockoptInt(int(fd), syscall.IPPROTO_IP, syscall.IP_MULTICAST_TTL, 2)
	})
}
