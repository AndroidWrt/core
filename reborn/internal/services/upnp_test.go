// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).

package services

import (
	"encoding/binary"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/AndroidWrt/core/reborn/internal/config"
	"github.com/AndroidWrt/core/reborn/internal/firewall"
	"github.com/AndroidWrt/core/reborn/internal/sys"
)

func has(rules []string, want string) bool {
	for _, r := range rules {
		if r == want {
			return true
		}
	}
	return false
}

// upnpTest resets the UPnP state: default ACL, a public uplink address, captured iptables-restore input
func upnpTest(t *testing.T) *[]string {
	t.Helper()
	oldRunDir, oldRoot := sys.RunDir, sys.EuidRoot
	sys.RunDir = t.TempDir()
	sys.EuidRoot = func() bool { return true }
	t.Cleanup(func() { sys.RunDir, sys.EuidRoot = oldRunDir, oldRoot })
	upnp.Lock()
	upnp.cfg = config.DefaultUPnP()
	upnp.cfg.Enabled, upnp.cfg.UUID = true, "11111111-2222-4333-8444-555555555555"
	upnp.maps = nil
	upnp.epoch = time.Now().Add(-100 * time.Second)
	upnp.static = func() []config.FwRedirect { return nil }
	var restores []string
	upnp.restore = func(text string) error { restores = append(restores, text); return nil }
	upnp.Unlock()
	upnpExternalIP = func() (net.IP, bool) { return net.IPv4(203, 0, 113, 7).To4(), false }
	return &restores
}

var (
	cli10 = net.IPv4(192, 168, 43, 10)
	cli11 = net.IPv4(192, 168, 43, 11)
)

func add(t *testing.T, m UPnPMap, client net.IP, exact bool) (UPnPMap, int) {
	upnp.Lock()
	defer upnp.Unlock()
	return upnpAddLocked(m, client, exact)
}

func TestUPnPACLAndSecureMode(t *testing.T) {
	upnpTest(t)
	if _, code := add(t, UPnPMap{Proto: "tcp", ExtPort: 3074, IntIP: "192.168.43.10", IntPort: 3074}, cli10, true); code != upnpOK {
		t.Fatalf("high port refused: %d", code)
	}
	// Default ACL: no privileged ports, on either side
	if _, code := add(t, UPnPMap{Proto: "tcp", ExtPort: 80, IntIP: "192.168.43.10", IntPort: 8080}, cli10, true); code != upnpNotAuthorized {
		t.Errorf("external port 80: %d", code)
	}
	if _, code := add(t, UPnPMap{Proto: "tcp", ExtPort: 8080, IntIP: "192.168.43.10", IntPort: 22}, cli10, true); code != upnpNotAuthorized {
		t.Errorf("internal port 22: %d", code)
	}
	// Secure mode: a client cannot point a map at another host
	if _, code := add(t, UPnPMap{Proto: "udp", ExtPort: 5000, IntIP: "192.168.43.11", IntPort: 5000}, cli10, true); code != upnpNotAuthorized {
		t.Errorf("secure mode: %d", code)
	}
	upnp.cfg.SecureMode = false
	if _, code := add(t, UPnPMap{Proto: "udp", ExtPort: 5000, IntIP: "192.168.43.11", IntPort: 5000}, cli10, true); code != upnpOK {
		t.Errorf("secure mode off: %d", code)
	}
}

func TestUPnPConflicts(t *testing.T) {
	upnpTest(t)
	add(t, UPnPMap{Proto: "tcp", ExtPort: 25565, IntIP: "192.168.43.10", IntPort: 25565, Desc: "a"}, cli10, true)
	// The same client renews / changes its own map in place
	if _, code := add(t, UPnPMap{Proto: "tcp", ExtPort: 25565, IntIP: "192.168.43.10", IntPort: 25566, Desc: "b"}, cli10, true); code != upnpOK || len(upnp.maps) != 1 || upnp.maps[0].IntPort != 25566 {
		t.Errorf("renewal: %d %+v", code, upnp.maps)
	}
	// Another client: exact request conflicts, a flexible one gets the next free port
	if _, code := add(t, UPnPMap{Proto: "tcp", ExtPort: 25565, IntIP: "192.168.43.11", IntPort: 25565}, cli11, true); code != upnpConflict {
		t.Errorf("exact conflict: %d", code)
	}
	if got, code := add(t, UPnPMap{Proto: "tcp", ExtPort: 25565, IntIP: "192.168.43.11", IntPort: 25565}, cli11, false); code != upnpOK || got.ExtPort != 25566 {
		t.Errorf("flexible: %d %d", code, got.ExtPort)
	}
	// UDP is a separate namespace
	if _, code := add(t, UPnPMap{Proto: "udp", ExtPort: 25565, IntIP: "192.168.43.11", IntPort: 25565}, cli11, true); code != upnpOK {
		t.Errorf("udp same port: %d", code)
	}
	// Static port forwards win
	upnp.static = func() []config.FwRedirect {
		return []config.FwRedirect{{Enabled: true, Proto: []string{"udp"}, SrcDPort: "27015-27030", DestIP: "192.168.43.20"}}
	}
	if _, code := add(t, UPnPMap{Proto: "udp", ExtPort: 27020, IntIP: "192.168.43.10", IntPort: 27020}, cli10, true); code != upnpConflict {
		t.Errorf("static forward conflict: %d", code)
	}
	// Owners only delete their own maps in secure mode
	upnp.Lock()
	if code := upnpDeleteLocked("tcp", 25565, cli11); code != upnpNotAuthorized {
		t.Errorf("foreign delete: %d", code)
	}
	if code := upnpDeleteLocked("tcp", 25565, cli10); code != upnpOK {
		t.Errorf("own delete: %d", code)
	}
	upnp.Unlock()
}

func TestUPnPLimitsAndExpiry(t *testing.T) {
	upnpTest(t)
	upnp.cfg.SecureMode = false
	for i := 0; i < upnpMaxMaps; i++ {
		if _, code := add(t, UPnPMap{Proto: "tcp", ExtPort: 10000 + i, IntIP: "192.168.43.10", IntPort: 10000 + i}, cli10, true); code != upnpOK {
			t.Fatalf("map %d: %d", i, code)
		}
	}
	if _, code := add(t, UPnPMap{Proto: "tcp", ExtPort: 20000, IntIP: "192.168.43.10", IntPort: 20000}, cli10, true); code != upnpNoPortMapsLeft {
		t.Errorf("over the cap: %d", code)
	}
	now := time.Now()
	upnp.maps = []UPnPMap{{Proto: "tcp", ExtPort: 1, Expires: now.Unix() - 1}, {Proto: "tcp", ExtPort: 2, Expires: 0}, {Proto: "tcp", ExtPort: 3, Expires: now.Unix() + 60}}
	if !upnpSweepLocked(now) || len(upnp.maps) != 2 || upnp.maps[0].ExtPort != 2 {
		t.Errorf("sweep: %+v", upnp.maps)
	}
}

func TestUPnPRestoreText(t *testing.T) {
	got := upnpRestoreText([]UPnPMap{{Proto: "udp", ExtPort: 3074, IntIP: "192.168.43.10", IntPort: 3074}})
	want := "*nat\n:AWRT_UPNP - [0:0]\n-F AWRT_UPNP\n-A AWRT_UPNP -p udp --dport 3074 -j DNAT --to-destination 192.168.43.10:3074\nCOMMIT\n"
	if got != want {
		t.Errorf("restore text:\n%s", got)
	}
	// With UPnP on the wan dispatch chain exists even without static forwards, and jumps to AWRT_UPNP
	tp := &firewall.Ipt{Dry: []string{}}
	if !firewall.BuildDNAT(tp, config.DefaultFirewall(), "_A", []string{"wlan0"}, nil, true) || !has(tp.Dry, "-t nat -A AWRT_PRE_A -i wlan0 -j AWRT_UPNP") {
		t.Errorf("dispatch: %v", tp.Dry)
	}
}

const soapAdd = `<?xml version="1.0"?>
<s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/" s:encodingStyle="http://schemas.xmlsoap.org/soap/encoding/"><s:Body>
<u:AddPortMapping xmlns:u="urn:schemas-upnp-org:service:WANIPConnection:1"><NewRemoteHost></NewRemoteHost><NewExternalPort>3074</NewExternalPort>
<NewProtocol>UDP</NewProtocol><NewInternalPort>3074</NewInternalPort><NewInternalClient>192.168.43.10</NewInternalClient><NewEnabled>1</NewEnabled>
<NewPortMappingDescription>Xbox &amp; co</NewPortMappingDescription><NewLeaseDuration>3600</NewLeaseDuration></u:AddPortMapping></s:Body></s:Envelope>`

func TestUPnPSOAP(t *testing.T) {
	restores := upnpTest(t)
	s := &upnpServer{cfg: upnp.cfg}
	h := s.hControl(svcWANIP)
	post := func(body, remote string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, "/ctl/IPConn", strings.NewReader(body))
		r.RemoteAddr = remote
		w := httptest.NewRecorder()
		h(w, r)
		return w
	}
	if w := post(soapAdd, "192.168.43.10:51000"); w.Code != 200 || !strings.Contains(w.Body.String(), "AddPortMappingResponse") {
		t.Fatalf("add: %d %s", w.Code, w.Body)
	}
	if len(upnp.maps) != 1 || upnp.maps[0].Desc != "Xbox & co" || upnp.maps[0].Expires == 0 || len(*restores) == 0 {
		t.Fatalf("stored %+v, restores %d", upnp.maps, len(*restores))
	}
	if !strings.Contains((*restores)[len(*restores)-1], "--dport 3074 -j DNAT --to-destination 192.168.43.10:3074") {
		t.Errorf("iptables: %s", (*restores)[len(*restores)-1])
	}
	// Someone else asking for the same port gets ConflictInMappingEntry as a SOAP fault
	w := post(strings.Replace(soapAdd, "192.168.43.10<", "192.168.43.11<", 1), "192.168.43.11:51000")
	if w.Code != 500 || !strings.Contains(w.Body.String(), "<errorCode>718</errorCode>") {
		t.Errorf("conflict: %d %s", w.Code, w.Body)
	}
	out, code := upnpAction(svcWANIP, "GetGenericPortMappingEntry", map[string]string{"NewPortMappingIndex": "0"}, cli10, time.Now())
	if code != upnpOK || out[1][1] != "3074" || out[2][1] != "UDP" || out[4][1] != "192.168.43.10" {
		t.Errorf("generic entry: %d %v", code, out)
	}
	if _, code := upnpAction(svcWANIP, "GetGenericPortMappingEntry", map[string]string{"NewPortMappingIndex": "1"}, cli10, time.Now()); code != 713 {
		t.Errorf("index past the end: %d", code)
	}
	if out, code := upnpAction(svcWANIP, "GetExternalIPAddress", nil, cli10, time.Now()); code != upnpOK || out[0][1] != "203.0.113.7" {
		t.Errorf("external ip: %v", out)
	}
	if _, code := upnpAction(svcWANIP, "AddPortMapping", map[string]string{"NewExternalPort": "0", "NewProtocol": "TCP", "NewInternalPort": "3074", "NewInternalClient": "192.168.43.10"}, cli10, time.Now()); code != 716 {
		t.Errorf("wildcard external port: %d", code)
	}
	if _, code := upnpAction(svcWANIP, "DeletePortMapping", map[string]string{"NewExternalPort": "3074", "NewProtocol": "UDP"}, cli10, time.Now()); code != upnpOK || len(upnp.maps) != 0 {
		t.Errorf("delete: %d %v", code, upnp.maps)
	}
	// Behind carrier NAT the maps would be unreachable: refused unless "Allow private IPv4" is on
	upnpExternalIP = func() (net.IP, bool) { return net.IPv4(100, 70, 1, 2).To4(), true }
	if w := post(soapAdd, "192.168.43.10:51000"); w.Code != 500 || !strings.Contains(w.Body.String(), "<errorCode>501</errorCode>") {
		t.Errorf("private uplink: %d %s", w.Code, w.Body)
	}
	if w := post("<not soap", "192.168.43.10:51000"); w.Code != 500 {
		t.Errorf("garbage: %d", w.Code)
	}
}

func TestSSDPReply(t *testing.T) {
	loc := "http://192.168.43.1:5000/rootDesc.xml"
	all := ssdpReply("M-SEARCH * HTTP/1.1\r\nHOST: 239.255.255.250:1900\r\nMAN: \"ssdp:discover\"\r\nMX: 2\r\nST: ssdp:all\r\n\r\n", "u-1", loc, 1800)
	if len(all) != len(ssdpTargets("u-1")) {
		t.Errorf("ssdp:all answered %d times", len(all))
	}
	igd := ssdpReply("M-SEARCH * HTTP/1.1\r\nMAN: \"ssdp:discover\"\r\nST: "+devIGD+"\r\n\r\n", "u-1", loc, 1800)
	if len(igd) != 1 || !strings.Contains(igd[0], "USN: uuid:u-1::"+devIGD) || !strings.Contains(igd[0], "LOCATION: "+loc) {
		t.Errorf("igd reply: %v", igd)
	}
	if r := ssdpReply("M-SEARCH * HTTP/1.1\r\nMAN: \"ssdp:discover\"\r\nST: urn:schemas-upnp-org:device:MediaRenderer:1\r\n\r\n", "u-1", loc, 1800); len(r) != 0 {
		t.Errorf("answered for a foreign type: %v", r)
	}
	if r := ssdpReply("M-SEARCH * HTTP/1.1\r\nMAN: \"ssdp:something\"\r\nST: ssdp:all\r\n\r\n", "u-1", loc, 1800); r != nil {
		t.Errorf("answered without ssdp:discover: %v", r)
	}
	if r := ssdpReply("NOTIFY * HTTP/1.1\r\nNT: upnp:rootdevice\r\n\r\n", "u-1", loc, 1800); r != nil {
		t.Errorf("answered a NOTIFY: %v", r)
	}
}

func TestNATPMP(t *testing.T) {
	upnpTest(t)
	now := time.Now()
	ext := handlePMP([]byte{0, 0}, cli10, now)
	if len(ext) != 12 || ext[1] != 128 || binary.BigEndian.Uint16(ext[2:]) != 0 || !net.IP(ext[8:12]).Equal(net.IPv4(203, 0, 113, 7)) || binary.BigEndian.Uint32(ext[4:]) < 100 {
		t.Errorf("external address response % x", ext)
	}
	req := make([]byte, 12)
	req[1] = 2 // TCP
	binary.BigEndian.PutUint16(req[4:], 8000)
	binary.BigEndian.PutUint16(req[6:], 8000)
	binary.BigEndian.PutUint32(req[8:], 7200)
	resp := handlePMP(req, cli10, now)
	if len(resp) != 16 || resp[1] != 130 || binary.BigEndian.Uint16(resp[2:]) != 0 || binary.BigEndian.Uint16(resp[10:]) != 8000 || binary.BigEndian.Uint32(resp[12:]) != 7200 {
		t.Fatalf("map response % x", resp)
	}
	if len(upnp.maps) != 1 || upnp.maps[0].IntIP != "192.168.43.10" || upnp.maps[0].By != "natpmp" {
		t.Errorf("stored %+v", upnp.maps)
	}
	// Another client asking for the same port is moved to a free one
	resp = handlePMP(req, cli11, now)
	if binary.BigEndian.Uint16(resp[2:]) != 0 || binary.BigEndian.Uint16(resp[10:]) == 8000 {
		t.Errorf("second client: % x", resp)
	}
	// Lifetime 0 deletes the client's map for that internal port
	binary.BigEndian.PutUint32(req[8:], 0)
	handlePMP(req, cli10, now)
	if len(upnp.maps) != 1 || upnp.maps[0].IntIP != "192.168.43.11" {
		t.Errorf("after delete: %+v", upnp.maps)
	}
	if r := handlePMP([]byte{0, 9}, cli10, now); len(r) != 8 || binary.BigEndian.Uint16(r[2:]) != pmpUnsupportedOpcd {
		t.Errorf("unknown opcode: % x", r)
	}
	if r := handlePMP([]byte{1, 0}, cli10, now); len(r) != 8 || binary.BigEndian.Uint16(r[2:]) != pmpUnsuppVersion {
		t.Errorf("unknown version: % x", r)
	}
	if r := handlePMP([]byte{0, 128, 0, 0}, cli10, now); r != nil {
		t.Errorf("answered a response: % x", r)
	}
}

func pcpMap(client net.IP, proto byte, intPort, ext uint16, lifetime uint32) []byte {
	req := make([]byte, 60)
	req[0], req[1] = 2, 1
	binary.BigEndian.PutUint32(req[4:], lifetime)
	copy(req[8:24], client.To16())
	copy(req[24:36], "nonce-123456")
	req[36] = proto
	binary.BigEndian.PutUint16(req[40:], intPort)
	binary.BigEndian.PutUint16(req[42:], ext)
	return req
}

func TestPCP(t *testing.T) {
	upnpTest(t)
	now := time.Now()
	resp := handlePMP(pcpMap(cli10, 17, 9000, 9000, 3600), cli10, now)
	if len(resp) != 60 || resp[0] != 2 || resp[1] != 0x81 || resp[3] != pcpSuccess || binary.BigEndian.Uint32(resp[4:]) != 3600 {
		t.Fatalf("map response % x", resp)
	}
	if string(resp[24:36]) != "nonce-123456" || binary.BigEndian.Uint16(resp[42:]) != 9000 || !net.IP(resp[44:60]).Equal(net.IPv4(203, 0, 113, 7)) {
		t.Errorf("map body % x", resp[24:])
	}
	if len(upnp.maps) != 1 || upnp.maps[0].Proto != "udp" || upnp.maps[0].By != "pcp" {
		t.Errorf("stored %+v", upnp.maps)
	}
	// The client address in the header must be the sender
	if r := handlePMP(pcpMap(cli11, 17, 9001, 9001, 3600), cli10, now); r[3] != pcpAddressMismatch {
		t.Errorf("address mismatch: %d", r[3])
	}
	if r := handlePMP(pcpMap(cli10, 0, 9001, 9001, 3600), cli10, now); r[3] != pcpUnsuppProtocol {
		t.Errorf("all protocols: %d", r[3])
	}
	// A mandatory option (FILTER = 3) cannot be honoured
	withOpt := append(pcpMap(cli10, 6, 9002, 9002, 3600), 3, 0, 0, 20)
	withOpt = append(withOpt, make([]byte, 20)...)
	if r := handlePMP(withOpt, cli10, now); r[3] != pcpUnsuppOption {
		t.Errorf("mandatory option: %d", r[3])
	}
	ann := make([]byte, 24)
	ann[0] = 2
	copy(ann[8:24], cli10.To16())
	if r := handlePMP(ann, cli10, now); len(r) != 24 || r[1] != 0x80 || r[3] != pcpSuccess {
		t.Errorf("announce: % x", r)
	}
	if r := handlePMP(pcpMap(cli10, 17, 9000, 9000, 0), cli10, now); r[3] != pcpSuccess || len(upnp.maps) != 0 {
		t.Errorf("delete: %d %+v", r[3], upnp.maps)
	}
}

func TestUPnPACLRanges(t *testing.T) {
	for _, c := range []struct {
		spec string
		p    int
		want bool
	}{{"1024-65535", 1024, true}, {"1024-65535", 1023, false}, {"0-65535", 0, true}, {"80", 80, true}, {"80", 81, false}, {"x", 1, false}} {
		if got := inPortRange(c.spec, c.p); got != c.want {
			t.Errorf("inPortRange(%q, %d) = %v", c.spec, c.p, got)
		}
	}
	bad := config.DefaultUPnP()
	bad.Rules = append(bad.Rules, config.UPnPRule{Action: "allow", ExtPorts: "1-2; reboot", IntAddr: "0.0.0.0/0", IntPorts: "1-2"})
	if ValidateUPnP(&bad) == nil {
		t.Error("accepted bad rule ports")
	}
	good := config.DefaultUPnP()
	if err := ValidateUPnP(&good); err != nil {
		t.Errorf("defaults rejected: %v", err)
	}
}

// Real sockets on loopback: M-SEARCH → LOCATION → description → SOAP AddPortMapping, and a NAT-PMP request
func TestUPnPServerLoopback(t *testing.T) {
	restores := upnpTest(t)
	old := upnpLocalFor
	upnpLocalFor = func(remote net.IP) net.IP {
		if remote.IsLoopback() {
			return net.IPv4(127, 0, 0, 1)
		}
		return nil
	}
	defer func() { upnpLocalFor = old }()
	cfg := upnp.cfg
	cfg.Port = 45000 + time.Now().Nanosecond()%1000
	srv, err := startUPnPServer(cfg, "AndroidWrt", 9000)
	if err != nil {
		t.Skipf("ports busy here: %v", err)
	}
	defer srv.close()

	c, err := net.DialUDP("udp4", nil, &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: ssdpGroupPort})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.Write([]byte("M-SEARCH * HTTP/1.1\r\nHOST: 239.255.255.250:1900\r\nMAN: \"ssdp:discover\"\r\nMX: 1\r\nST: " + devIGD + "\r\n\r\n"))
	c.SetReadDeadline(time.Now().Add(2 * time.Second))
	buf := make([]byte, 2048)
	n, err := c.Read(buf)
	if err != nil {
		t.Fatalf("no SSDP answer: %v", err)
	}
	loc := ""
	for _, l := range strings.Split(string(buf[:n]), "\r\n") {
		if strings.HasPrefix(l, "LOCATION: ") {
			loc = strings.TrimPrefix(l, "LOCATION: ")
		}
	}
	resp, err := http.Get(loc)
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("description %s: %v", loc, err)
	}
	resp.Body.Close()
	ctl := strings.Replace(loc, "/rootDesc.xml", "/ctl/IPConn", 1)
	req, _ := http.NewRequest(http.MethodPost, ctl, strings.NewReader(strings.Replace(soapAdd, "192.168.43.10", "127.0.0.1", 1)))
	req.Header.Set("SOAPAction", `"`+svcWANIP+`#AddPortMapping"`)
	resp, err = http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("AddPortMapping: %v %v", err, resp)
	}
	resp.Body.Close()
	if len(upnp.maps) != 1 || len(*restores) == 0 {
		t.Fatalf("map not stored: %+v", upnp.maps)
	}

	p, err := net.DialUDP("udp4", nil, &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: natpmpPort})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	p.Write([]byte{0, 0})
	p.SetReadDeadline(time.Now().Add(2 * time.Second))
	if n, err := p.Read(buf); err != nil || n != 12 || buf[1] != 128 {
		t.Errorf("NAT-PMP answer: %d % x %v", n, buf[:n], err)
	}
}
