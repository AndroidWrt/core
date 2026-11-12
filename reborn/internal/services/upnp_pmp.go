// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).

package services

import (
	"encoding/binary"
	"net"
	"time"
)

// NAT-PMP (RFC 6886, version 0) and PCP (RFC 6887, version 2) on UDP 5351. Both identify the client by the packet's
// source address, so a client can only ever map ports to itself. PCP supports ANNOUNCE and MAP; PEER is refused.

const natpmpPort = 5351

// NAT-PMP result codes
const (
	pmpSuccess         = 0
	pmpUnsuppVersion   = 1
	pmpNotAuthorized   = 2
	pmpNetworkFailure  = 3
	pmpOutOfResources  = 4
	pmpUnsupportedOpcd = 5
)

// PCP result codes
const (
	pcpSuccess          = 0
	pcpUnsuppVersion    = 1
	pcpNotAuthorized    = 2
	pcpMalformed        = 3
	pcpUnsuppOpcode     = 4
	pcpUnsuppOption     = 5
	pcpNetworkFailure   = 7
	pcpNoResources      = 8
	pcpUnsuppProtocol   = 9
	pcpAddressMismatch  = 12
	pcpShortErrLifetime = 30
)

func (s *upnpServer) pmpLoop() {
	buf := make([]byte, 1100)
	for {
		n, src, err := s.pmp.ReadFromUDP(buf)
		if err != nil {
			return
		}
		if upnpLocalFor(src.IP) == nil {
			continue
		}
		if resp := handlePMP(buf[:n], src.IP, time.Now()); resp != nil {
			s.pmp.WriteToUDP(resp, src)
		}
	}
}

// upnpMapResult translates a store code to NAT-PMP / PCP results
func pmpResult(code int) (pmp, pcp byte) {
	switch code {
	case upnpOK:
		return pmpSuccess, pcpSuccess
	case upnpNotAuthorized, upnpConflict:
		return pmpNotAuthorized, pcpNotAuthorized
	case upnpNoPortMapsLeft:
		return pmpOutOfResources, pcpNoResources
	}
	return pmpNetworkFailure, pcpNetworkFailure
}

func epochSecs(now time.Time) uint32 {
	upnp.Lock()
	defer upnp.Unlock()
	return uint32(now.Sub(upnp.epoch).Seconds())
}

// handlePMP answers one NAT-PMP or PCP request; nil means no answer (responses, garbage)
func handlePMP(req []byte, client net.IP, now time.Time) []byte {
	if len(req) < 2 {
		return nil
	}
	switch req[0] {
	case 0:
		return handleNATPMP(req, client, now)
	case 2:
		return handlePCP(req, client, now)
	}
	// Unknown version: answer in NAT-PMP form so either kind of client falls back (RFC 6887 §9)
	if req[1]&0x80 != 0 {
		return nil
	}
	resp := make([]byte, 8)
	resp[1] = 128 + req[1]
	binary.BigEndian.PutUint16(resp[2:], pmpUnsuppVersion)
	binary.BigEndian.PutUint32(resp[4:], epochSecs(now))
	return resp
}

func protoNum2Name(n byte) string {
	switch n {
	case 6:
		return "tcp"
	case 17:
		return "udp"
	}
	return ""
}

// findClientMap finds the client's map for an internal port (NAT-PMP and PCP key maps by client + internal port)
func findClientMap(proto string, ip string, intPort int) int {
	for i, m := range upnp.maps {
		if m.Proto == proto && m.IntIP == ip && m.IntPort == intPort {
			return i
		}
	}
	return -1
}

// pmpMapLocked creates, renews or deletes a client map; returns the external port, granted lifetime and store code
func pmpMapLocked(proto string, client net.IP, intPort, suggested int, lifetime uint32, by string, now time.Time) (int, uint32, int) {
	ip := client.To4().String()
	if lifetime == 0 {
		if intPort == 0 { // delete all of this client's maps for the protocol
			kept := upnp.maps[:0]
			for _, m := range upnp.maps {
				if !(m.Proto == proto && m.IntIP == ip) {
					kept = append(kept, m)
				}
			}
			upnp.maps = kept
		} else if i := findClientMap(proto, ip, intPort); i >= 0 {
			upnp.maps = append(upnp.maps[:i], upnp.maps[i+1:]...)
		}
		upnpSyncLocked()
		return 0, 0, upnpOK
	}
	if intPort == 0 {
		return 0, 0, upnpInvalidArgs
	}
	if !upnpReachable() {
		return 0, 0, upnpActionFailed
	}
	if lifetime > upnpMaxLeaseNP {
		lifetime = upnpMaxLeaseNP
	}
	if i := findClientMap(proto, ip, intPort); i >= 0 { // renewal keeps the external port
		suggested = upnp.maps[i].ExtPort
	}
	m := UPnPMap{Proto: proto, ExtPort: suggested, IntIP: ip, IntPort: intPort, Expires: now.Unix() + int64(lifetime), By: by, Desc: by}
	got, code := upnpAddLocked(m, client, false)
	if code != upnpOK {
		return 0, 0, code
	}
	upnpSyncLocked()
	return got.ExtPort, lifetime, upnpOK
}

func handleNATPMP(req []byte, client net.IP, now time.Time) []byte {
	op := req[1]
	if op&0x80 != 0 {
		return nil
	}
	epoch := epochSecs(now)
	switch op {
	case 0: // external address
		resp := make([]byte, 12)
		resp[1] = 128
		ip, private := upnpExternalIP()
		upnp.Lock()
		allow := upnp.cfg.AllowPrivate
		upnp.Unlock()
		if ip == nil || (private && !allow) {
			binary.BigEndian.PutUint16(resp[2:], pmpNetworkFailure)
		} else {
			copy(resp[8:], ip)
		}
		binary.BigEndian.PutUint32(resp[4:], epoch)
		return resp
	case 1, 2: // map UDP / TCP
		resp := make([]byte, 16)
		resp[1] = 128 + op
		binary.BigEndian.PutUint32(resp[4:], epoch)
		if len(req) < 12 {
			binary.BigEndian.PutUint16(resp[2:], pmpNotAuthorized)
			return resp
		}
		proto := map[byte]string{1: "udp", 2: "tcp"}[op]
		intPort := int(binary.BigEndian.Uint16(req[4:]))
		suggested := int(binary.BigEndian.Uint16(req[6:]))
		lifetime := binary.BigEndian.Uint32(req[8:])
		upnp.Lock()
		ext, life, code := pmpMapLocked(proto, client, intPort, suggested, lifetime, "natpmp", now)
		upnp.Unlock()
		r, _ := pmpResult(code)
		binary.BigEndian.PutUint16(resp[2:], uint16(r))
		binary.BigEndian.PutUint16(resp[8:], uint16(intPort))
		binary.BigEndian.PutUint16(resp[10:], uint16(ext))
		binary.BigEndian.PutUint32(resp[12:], life)
		return resp
	}
	resp := make([]byte, 8)
	resp[1] = 128 + op
	binary.BigEndian.PutUint16(resp[2:], pmpUnsupportedOpcd)
	binary.BigEndian.PutUint32(resp[4:], epoch)
	return resp
}

// handlePCP answers PCP ANNOUNCE and MAP requests
func handlePCP(req []byte, client net.IP, now time.Time) []byte {
	if req[1]&0x80 != 0 || len(req) < 24 {
		return nil
	}
	op := req[1] & 0x7f
	body := []byte{}
	if op == 1 && len(req) >= 60 {
		body = append(body, req[24:60]...)
	}
	resp := func(result byte, lifetime uint32, b []byte) []byte {
		out := make([]byte, 24, 24+len(b))
		out[0], out[1], out[3] = 2, 0x80|op, result
		binary.BigEndian.PutUint32(out[4:], lifetime)
		binary.BigEndian.PutUint32(out[8:], epochSecs(now))
		return append(out, b...)
	}
	if len(req)%4 != 0 || len(req) > 1100 {
		return resp(pcpMalformed, pcpShortErrLifetime, body)
	}
	if !net.IP(req[8:24]).Equal(client) {
		return resp(pcpAddressMismatch, pcpShortErrLifetime, body)
	}
	switch op {
	case 0: // ANNOUNCE
		return resp(pcpSuccess, 0, nil)
	case 1: // MAP
	default:
		return resp(pcpUnsuppOpcode, pcpShortErrLifetime, body)
	}
	if len(req) < 60 {
		return resp(pcpMalformed, pcpShortErrLifetime, body)
	}
	// Options: none are implemented, so a mandatory one (code < 128) cannot be honoured
	for o := req[60:]; len(o) >= 4; {
		code, olen := o[0], int(binary.BigEndian.Uint16(o[2:]))
		if code < 128 {
			return resp(pcpUnsuppOption, pcpShortErrLifetime, body)
		}
		step := 4 + (olen+3)/4*4
		if step > len(o) {
			return resp(pcpMalformed, pcpShortErrLifetime, body)
		}
		o = o[step:]
	}
	proto := protoNum2Name(req[36])
	if proto == "" {
		return resp(pcpUnsuppProtocol, pcpShortErrLifetime, body)
	}
	lifetime := binary.BigEndian.Uint32(req[4:])
	intPort := int(binary.BigEndian.Uint16(req[40:]))
	suggested := int(binary.BigEndian.Uint16(req[42:]))
	upnp.Lock()
	ext, life, code := pmpMapLocked(proto, client, intPort, suggested, lifetime, "pcp", now)
	upnp.Unlock()
	_, result := pmpResult(code)
	if code == upnpInvalidArgs {
		result = pcpMalformed
	}
	if result != pcpSuccess {
		return resp(result, pcpShortErrLifetime, body)
	}
	binary.BigEndian.PutUint16(body[18:], uint16(ext))
	extIP := net.IPv4zero
	if ip, _ := upnpExternalIP(); ip != nil {
		extIP = ip
	}
	copy(body[20:36], extIP.To16())
	return resp(pcpSuccess, life, body)
}
