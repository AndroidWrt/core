// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).

package services

import (
	"context"
	"encoding/xml"
	"fmt"
	"html"
	"io"
	"log"
	"net"
	"net/http"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/AndroidWrt/core/reborn/internal/config"
	"github.com/AndroidWrt/core/reborn/internal/netutil"
	"github.com/AndroidWrt/core/reborn/internal/sys"
)

// UPnP IGD v1 (WANIPConnection:1): SSDP on 239.255.255.250:1900, description and SOAP control over HTTP.
// Everything only answers clients on lan subnets; wan-side packets are dropped before parsing.

const (
	ssdpGroupPort = 1900
	devIGD        = "urn:schemas-upnp-org:device:InternetGatewayDevice:1"
	devWAN        = "urn:schemas-upnp-org:device:WANDevice:1"
	devWANConn    = "urn:schemas-upnp-org:device:WANConnectionDevice:1"
	svcWANIP      = "urn:schemas-upnp-org:service:WANIPConnection:1"
	svcWANCommon  = "urn:schemas-upnp-org:service:WANCommonInterfaceConfig:1"
	upnpServerHdr = "Android UPnP/1.1 AndroidWrt/1.0"
)

var ssdpGroup = net.IPv4(239, 255, 255, 250)

type upnpServer struct {
	cfg   config.UPnPConfig
	name  string // friendlyName (hostname)
	panel int    // web panel port, announced as presentationURL
	ssdp  *net.UDPConn
	pmp   *net.UDPConn
	http  *http.Server
	stop  chan struct{}
}

// upnpLocalFor returns this device's address on the lan subnet that contains remote, nil for anyone else
var upnpLocalFor = func(remote net.IP) net.IP {
	for _, dev := range lanDevices() {
		in, err := net.InterfaceByName(dev)
		if err != nil {
			continue
		}
		addrs, _ := in.Addrs()
		for _, a := range addrs {
			if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil && n.Contains(remote) {
				return n.IP.To4()
			}
		}
	}
	return nil
}

func reuseAddr(network, address string, c syscall.RawConn) error {
	var serr error
	c.Control(func(fd uintptr) { serr = syscall.SetsockoptInt(int(fd), syscall.SOL_SOCKET, syscall.SO_REUSEADDR, 1) })
	return serr
}

func startUPnPServer(cfg config.UPnPConfig, name string, panel int) (*upnpServer, error) {
	s := &upnpServer{cfg: cfg, name: name, panel: panel, stop: make(chan struct{})}
	lc := net.ListenConfig{Control: reuseAddr}
	var errs []string
	if cfg.EnableUPnP {
		pc, err := lc.ListenPacket(context.Background(), "udp4", fmt.Sprintf("0.0.0.0:%d", ssdpGroupPort))
		if err != nil {
			errs = append(errs, "ssdp: "+err.Error())
		} else {
			s.ssdp = pc.(*net.UDPConn)
			s.joinGroups()
			go s.ssdpLoop()
			go s.notifyLoop()
		}
		mux := http.NewServeMux()
		mux.HandleFunc("/rootDesc.xml", s.hDesc)
		mux.HandleFunc("/WANIPCn.xml", hSCPD(scpdWANIP))
		mux.HandleFunc("/WANCfg.xml", hSCPD(scpdWANCommon))
		mux.HandleFunc("/ctl/IPConn", s.hControl(svcWANIP))
		mux.HandleFunc("/ctl/CmnIfCfg", s.hControl(svcWANCommon))
		mux.HandleFunc("/evt/", hEvent)
		s.http = &http.Server{Addr: fmt.Sprintf(":%d", cfg.Port), Handler: lanOnly(mux), ReadHeaderTimeout: 5 * time.Second}
		ln, err := net.Listen("tcp4", s.http.Addr)
		if err != nil {
			errs = append(errs, "http: "+err.Error())
		} else {
			go s.http.Serve(ln)
		}
	}
	if cfg.EnableNATPMP {
		pc, err := lc.ListenPacket(context.Background(), "udp4", fmt.Sprintf("0.0.0.0:%d", natpmpPort))
		if err != nil {
			errs = append(errs, "nat-pmp: "+err.Error())
		} else {
			s.pmp = pc.(*net.UDPConn)
			go s.pmpLoop()
		}
	}
	if len(errs) > 0 {
		return s, fmt.Errorf("%s", strings.Join(errs, "; "))
	}
	log.Printf("upnp: listening (igd: %v, nat-pmp/pcp: %v)", cfg.EnableUPnP, cfg.EnableNATPMP)
	return s, nil
}

func (s *upnpServer) close() {
	close(s.stop)
	if s.ssdp != nil {
		s.sendNotifyAll("ssdp:byebye")
		s.ssdp.Close()
	}
	if s.pmp != nil {
		s.pmp.Close()
	}
	if s.http != nil {
		s.http.Close()
	}
}

func lanOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, _, _ := net.SplitHostPort(r.RemoteAddr)
		if ip := net.ParseIP(host); ip == nil || upnpLocalFor(ip) == nil {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// ---- SSDP ----

// joinGroups joins the SSDP group on every lan interface (called again on each notify round: the hotspot comes and goes)
func (s *upnpServer) joinGroups() {
	rc, err := s.ssdp.SyscallConn()
	if err != nil {
		return
	}
	for _, dev := range lanDevices() {
		in, err := net.InterfaceByName(dev)
		if err != nil {
			continue
		}
		joinGroupOnIface(rc, in, ssdpGroup)
	}
}

// ssdpTargets are the notification types this device answers for
func ssdpTargets(uuid string) []string {
	return []string{"upnp:rootdevice", "uuid:" + uuid, devIGD, devWAN, devWANConn, svcWANIP, svcWANCommon}
}

func ssdpUSN(uuid, nt string) string {
	if nt == "uuid:"+uuid {
		return nt
	}
	return "uuid:" + uuid + "::" + nt
}

func (s *upnpServer) maxAge() int {
	if a := s.cfg.NotifyInterval*2 + 10; a > 1800 {
		return a
	}
	return 1800
}

// ssdpReply answers an M-SEARCH: one response per matching search target, nil when the request is not for us
func ssdpReply(req, uuid, location string, maxAge int) []string {
	lines := strings.Split(strings.ReplaceAll(req, "\r\n", "\n"), "\n")
	if len(lines) == 0 || !strings.HasPrefix(strings.ToUpper(lines[0]), "M-SEARCH * HTTP/1.1") {
		return nil
	}
	hdr := map[string]string{}
	for _, l := range lines[1:] {
		if k, v, ok := strings.Cut(l, ":"); ok {
			hdr[strings.ToUpper(strings.TrimSpace(k))] = strings.TrimSpace(v)
		}
	}
	if strings.Trim(hdr["MAN"], `"`) != "ssdp:discover" {
		return nil
	}
	st := hdr["ST"]
	var out []string
	for _, t := range ssdpTargets(uuid) {
		if st == "ssdp:all" || st == t {
			out = append(out, fmt.Sprintf("HTTP/1.1 200 OK\r\nCACHE-CONTROL: max-age=%d\r\nDATE: %s\r\nEXT:\r\nLOCATION: %s\r\nSERVER: %s\r\nST: %s\r\nUSN: %s\r\n\r\n",
				maxAge, time.Now().UTC().Format(http.TimeFormat), location, upnpServerHdr, t, ssdpUSN(uuid, t)))
		}
	}
	return out
}

func (s *upnpServer) location(local net.IP) string {
	return fmt.Sprintf("http://%s:%d/rootDesc.xml", local, s.cfg.Port)
}

func (s *upnpServer) ssdpLoop() {
	buf := make([]byte, 2048)
	for {
		n, src, err := s.ssdp.ReadFromUDP(buf)
		if err != nil {
			return
		}
		local := upnpLocalFor(src.IP)
		if local == nil {
			continue
		}
		for _, resp := range ssdpReply(string(buf[:n]), s.cfg.UUID, s.location(local), s.maxAge()) {
			s.ssdp.WriteToUDP([]byte(resp), src)
		}
	}
}

func (s *upnpServer) notifyLoop() {
	s.sendNotifyAll("ssdp:alive")
	tk := time.NewTicker(time.Duration(s.cfg.NotifyInterval) * time.Second)
	defer tk.Stop()
	for {
		select {
		case <-s.stop:
			return
		case <-tk.C:
			s.joinGroups()
			s.sendNotifyAll("ssdp:alive")
		}
	}
}

// sendNotifyAll multicasts NOTIFY on every lan interface (IP_MULTICAST_IF picks the interface)
func (s *upnpServer) sendNotifyAll(nts string) {
	rc, err := s.ssdp.SyscallConn()
	if err != nil {
		return
	}
	dst := &net.UDPAddr{IP: ssdpGroup, Port: ssdpGroupPort}
	for _, dev := range lanDevices() {
		in, err := net.InterfaceByName(dev)
		if err != nil {
			continue
		}
		local := ifaceIPv4(in)
		if local == nil {
			continue
		}
		setMulticastIf(rc, in)
		for _, nt := range ssdpTargets(s.cfg.UUID) {
			msg := "NOTIFY * HTTP/1.1\r\nHOST: 239.255.255.250:1900\r\nNT: " + nt + "\r\nNTS: " + nts + "\r\nUSN: " + ssdpUSN(s.cfg.UUID, nt) + "\r\n"
			if nts == "ssdp:alive" {
				msg += fmt.Sprintf("CACHE-CONTROL: max-age=%d\r\nLOCATION: %s\r\nSERVER: %s\r\n", s.maxAge(), s.location(local), upnpServerHdr)
			}
			s.ssdp.WriteToUDP([]byte(msg+"\r\n"), dst)
		}
	}
}

func ifaceIPv4(in *net.Interface) net.IP {
	addrs, _ := in.Addrs()
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil {
			return n.IP.To4()
		}
	}
	return nil
}

// ---- Description ----

func (s *upnpServer) hDesc(w http.ResponseWriter, r *http.Request) {
	host, _, _ := net.SplitHostPort(r.RemoteAddr)
	local := upnpLocalFor(net.ParseIP(host))
	w.Header().Set("Content-Type", `text/xml; charset="utf-8"`)
	io.WriteString(w, rootDesc(s.name, s.cfg.UUID, fmt.Sprintf("http://%s:%d/", local, s.panel)))
}

func rootDesc(name, uuid, presentation string) string {
	x := html.EscapeString
	return `<?xml version="1.0"?>
<root xmlns="urn:schemas-upnp-org:device-1-0"><specVersion><major>1</major><minor>0</minor></specVersion>
<device><deviceType>` + devIGD + `</deviceType><friendlyName>` + x(name) + `</friendlyName>
<manufacturer>AndroidWrt</manufacturer><manufacturerURL>https://github.com/AndroidWrt</manufacturerURL>
<modelDescription>AndroidWrt router</modelDescription><modelName>AndroidWrt</modelName><modelNumber>1</modelNumber>
<UDN>uuid:` + uuid + `</UDN><presentationURL>` + x(presentation) + `</presentationURL>
<deviceList><device><deviceType>` + devWAN + `</deviceType><friendlyName>WAN Device</friendlyName>
<manufacturer>AndroidWrt</manufacturer><modelName>WAN Device</modelName><UDN>uuid:` + uuid + `-wan</UDN>
<serviceList><service><serviceType>` + svcWANCommon + `</serviceType><serviceId>urn:upnp-org:serviceId:WANCommonIFC1</serviceId>
<SCPDURL>/WANCfg.xml</SCPDURL><controlURL>/ctl/CmnIfCfg</controlURL><eventSubURL>/evt/CmnIfCfg</eventSubURL></service></serviceList>
<deviceList><device><deviceType>` + devWANConn + `</deviceType><friendlyName>WAN Connection Device</friendlyName>
<manufacturer>AndroidWrt</manufacturer><modelName>WAN Connection Device</modelName><UDN>uuid:` + uuid + `-conn</UDN>
<serviceList><service><serviceType>` + svcWANIP + `</serviceType><serviceId>urn:upnp-org:serviceId:WANIPConn1</serviceId>
<SCPDURL>/WANIPCn.xml</SCPDURL><controlURL>/ctl/IPConn</controlURL><eventSubURL>/evt/IPConn</eventSubURL></service></serviceList>
</device></deviceList></device></deviceList></device></root>
`
}

// scpd builds a service description from "Action: in1,in2 > out1,out2" lines; state variables are declared as strings / ui
func scpd(actions []string, vars map[string]string) string {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0"?>
<scpd xmlns="urn:schemas-upnp-org:service-1-0"><specVersion><major>1</major><minor>0</minor></specVersion><actionList>`)
	for _, a := range actions {
		name, rest, _ := strings.Cut(a, ":")
		in, out, _ := strings.Cut(rest, ">")
		b.WriteString("<action><name>" + name + "</name><argumentList>")
		for dir, list := range map[string]string{"in": in, "out": out} {
			for _, arg := range strings.Split(list, ",") {
				if arg = strings.TrimSpace(arg); arg != "" {
					b.WriteString("<argument><name>" + arg + "</name><direction>" + dir + "</direction><relatedStateVariable>" + stateVar(arg) + "</relatedStateVariable></argument>")
				}
			}
		}
		b.WriteString("</argumentList></action>")
	}
	b.WriteString("</actionList><serviceStateTable>")
	for v, ty := range vars {
		b.WriteString(`<stateVariable sendEvents="no"><name>` + v + "</name><dataType>" + ty + "</dataType></stateVariable>")
	}
	b.WriteString("</serviceStateTable></scpd>\n")
	return b.String()
}

// stateVar maps an argument to its state variable (NewExternalPort → ExternalPort, NewPortMappingIndex → PortMappingNumberOfEntries)
func stateVar(arg string) string {
	switch arg {
	case "NewPortMappingIndex":
		return "PortMappingNumberOfEntries"
	case "NewProtocol":
		return "PortMappingProtocol"
	case "NewEnabled":
		return "PortMappingEnabled"
	case "NewLeaseDuration":
		return "PortMappingLeaseDuration"
	case "NewReservedPort":
		return "ExternalPort"
	}
	return strings.TrimPrefix(arg, "New")
}

var scpdWANIP = scpd([]string{
	"SetConnectionType: NewConnectionType >",
	"GetConnectionTypeInfo: > NewConnectionType,NewPossibleConnectionTypes",
	"GetStatusInfo: > NewConnectionStatus,NewLastConnectionError,NewUptime",
	"GetNATRSIPStatus: > NewRSIPAvailable,NewNATEnabled",
	"GetGenericPortMappingEntry: NewPortMappingIndex > NewRemoteHost,NewExternalPort,NewProtocol,NewInternalPort,NewInternalClient,NewEnabled,NewPortMappingDescription,NewLeaseDuration",
	"GetSpecificPortMappingEntry: NewRemoteHost,NewExternalPort,NewProtocol > NewInternalPort,NewInternalClient,NewEnabled,NewPortMappingDescription,NewLeaseDuration",
	"AddPortMapping: NewRemoteHost,NewExternalPort,NewProtocol,NewInternalPort,NewInternalClient,NewEnabled,NewPortMappingDescription,NewLeaseDuration >",
	"AddAnyPortMapping: NewRemoteHost,NewExternalPort,NewProtocol,NewInternalPort,NewInternalClient,NewEnabled,NewPortMappingDescription,NewLeaseDuration > NewReservedPort",
	"DeletePortMapping: NewRemoteHost,NewExternalPort,NewProtocol >",
	"GetExternalIPAddress: > NewExternalIPAddress",
}, map[string]string{
	"ConnectionType": "string", "PossibleConnectionTypes": "string", "ConnectionStatus": "string", "Uptime": "ui4",
	"LastConnectionError": "string", "RSIPAvailable": "boolean", "NATEnabled": "boolean", "ExternalIPAddress": "string",
	"PortMappingNumberOfEntries": "ui2", "PortMappingEnabled": "boolean", "PortMappingLeaseDuration": "ui4",
	"RemoteHost": "string", "ExternalPort": "ui2", "InternalPort": "ui2", "PortMappingProtocol": "string",
	"InternalClient": "string", "PortMappingDescription": "string",
})

var scpdWANCommon = scpd([]string{
	"GetCommonLinkProperties: > NewWANAccessType,NewLayer1UpstreamMaxBitRate,NewLayer1DownstreamMaxBitRate,NewPhysicalLinkStatus",
	"GetTotalBytesSent: > NewTotalBytesSent",
	"GetTotalBytesReceived: > NewTotalBytesReceived",
	"GetTotalPacketsSent: > NewTotalPacketsSent",
	"GetTotalPacketsReceived: > NewTotalPacketsReceived",
}, map[string]string{
	"WANAccessType": "string", "Layer1UpstreamMaxBitRate": "ui4", "Layer1DownstreamMaxBitRate": "ui4", "PhysicalLinkStatus": "string",
	"TotalBytesSent": "ui4", "TotalBytesReceived": "ui4", "TotalPacketsSent": "ui4", "TotalPacketsReceived": "ui4",
})

func hSCPD(doc string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", `text/xml; charset="utf-8"`)
		io.WriteString(w, doc)
	}
}

// hEvent accepts (UN)SUBSCRIBE so clients that insist on eventing go on; no events are sent (nothing here changes on its own)
func hEvent(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case "SUBSCRIBE":
		w.Header().Set("SID", "uuid:"+sys.NewUUID())
		w.Header().Set("TIMEOUT", "Second-1800")
		w.WriteHeader(200)
	case "UNSUBSCRIBE":
		w.WriteHeader(200)
	default:
		w.WriteHeader(405)
	}
}

// ---- SOAP control ----

// parseSOAP returns the action element name and its arguments
func parseSOAP(body io.Reader) (string, map[string]string, error) {
	d := xml.NewDecoder(io.LimitReader(body, 64<<10))
	depth, inBody := 0, false
	action, cur := "", ""
	args := map[string]string{}
	for {
		tok, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", nil, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			depth++
			switch {
			case t.Name.Local == "Body":
				inBody = true
			case inBody && action == "":
				action = t.Name.Local
			case action != "":
				cur = t.Name.Local
			}
		case xml.CharData:
			if cur != "" {
				args[cur] += string(t)
			}
		case xml.EndElement:
			depth--
			cur = ""
		}
	}
	if action == "" {
		return "", nil, fmt.Errorf("no action")
	}
	for k, v := range args {
		args[k] = strings.TrimSpace(v)
	}
	return action, args, nil
}

func soapResponse(w http.ResponseWriter, svc, action string, out [][2]string) {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0"?>` + "\n" + `<s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/" s:encodingStyle="http://schemas.xmlsoap.org/soap/encoding/"><s:Body>`)
	b.WriteString("<u:" + action + `Response xmlns:u="` + svc + `">`)
	for _, kv := range out {
		b.WriteString("<" + kv[0] + ">" + html.EscapeString(kv[1]) + "</" + kv[0] + ">")
	}
	b.WriteString("</u:" + action + "Response></s:Body></s:Envelope>\n")
	w.Header().Set("Content-Type", `text/xml; charset="utf-8"`)
	w.Header().Set("EXT", "")
	io.WriteString(w, b.String())
}

func soapFault(w http.ResponseWriter, code int) {
	w.Header().Set("Content-Type", `text/xml; charset="utf-8"`)
	w.WriteHeader(500)
	fmt.Fprintf(w, `<?xml version="1.0"?>
<s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/" s:encodingStyle="http://schemas.xmlsoap.org/soap/encoding/"><s:Body><s:Fault><faultcode>s:Client</faultcode><faultstring>UPnPError</faultstring><detail><UPnPError xmlns="urn:schemas-upnp-org:control-1-0"><errorCode>%d</errorCode><errorDescription>%s</errorDescription></UPnPError></detail></s:Fault></s:Body></s:Envelope>
`, code, upnpErrText[code])
}

func (s *upnpServer) hControl(svc string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(405)
			return
		}
		action, args, err := parseSOAP(r.Body)
		if err != nil {
			soapFault(w, 401)
			return
		}
		host, _, _ := net.SplitHostPort(r.RemoteAddr)
		out, code := upnpAction(svc, action, args, net.ParseIP(host), time.Now())
		if code != upnpOK {
			soapFault(w, code)
			return
		}
		soapResponse(w, svc, action, out)
	}
}

func protoOf(s string) string {
	switch strings.ToUpper(s) {
	case "TCP":
		return "tcp"
	case "UDP":
		return "udp"
	}
	return ""
}

func leaseLeft(m UPnPMap, now time.Time) string {
	if m.Expires == 0 {
		return "0"
	}
	return strconv.FormatInt(max(m.Expires-now.Unix(), 1), 10)
}

func mapEntry(m UPnPMap, now time.Time) [][2]string {
	return [][2]string{{"NewRemoteHost", ""}, {"NewExternalPort", strconv.Itoa(m.ExtPort)}, {"NewProtocol", strings.ToUpper(m.Proto)},
		{"NewInternalPort", strconv.Itoa(m.IntPort)}, {"NewInternalClient", m.IntIP}, {"NewEnabled", "1"},
		{"NewPortMappingDescription", m.Desc}, {"NewLeaseDuration", leaseLeft(m, now)}}
}

// upnpAction runs one SOAP action for client; the returned code is upnpOK or a UPnP error code
func upnpAction(svc, action string, a map[string]string, client net.IP, now time.Time) ([][2]string, int) {
	if client == nil || client.To4() == nil {
		return nil, upnpNotAuthorized
	}
	if svc == svcWANCommon {
		return commonIfAction(action)
	}
	switch action {
	case "GetExternalIPAddress":
		ip, _ := upnpExternalIP()
		s := "0.0.0.0"
		if ip != nil {
			s = ip.String()
		}
		return [][2]string{{"NewExternalIPAddress", s}}, upnpOK
	case "GetStatusInfo":
		st := "Disconnected"
		if ip, _ := upnpExternalIP(); ip != nil {
			st = "Connected"
		}
		upnp.Lock()
		up := int64(now.Sub(upnp.epoch).Seconds())
		upnp.Unlock()
		return [][2]string{{"NewConnectionStatus", st}, {"NewLastConnectionError", "ERROR_NONE"}, {"NewUptime", strconv.FormatInt(up, 10)}}, upnpOK
	case "GetConnectionTypeInfo":
		return [][2]string{{"NewConnectionType", "IP_Routed"}, {"NewPossibleConnectionTypes", "IP_Routed"}}, upnpOK
	case "SetConnectionType":
		return nil, upnpOK
	case "GetNATRSIPStatus":
		return [][2]string{{"NewRSIPAvailable", "0"}, {"NewNATEnabled", "1"}}, upnpOK
	case "GetGenericPortMappingEntry":
		i, err := strconv.Atoi(a["NewPortMappingIndex"])
		upnp.Lock()
		defer upnp.Unlock()
		if err != nil || i < 0 || i >= len(upnp.maps) {
			return nil, 713
		}
		return mapEntry(upnp.maps[i], now), upnpOK
	case "GetSpecificPortMappingEntry":
		ext, err := strconv.Atoi(a["NewExternalPort"])
		proto := protoOf(a["NewProtocol"])
		if err != nil || proto == "" {
			return nil, upnpInvalidArgs
		}
		upnp.Lock()
		defer upnp.Unlock()
		i := findMap(proto, ext)
		if i < 0 {
			return nil, upnpNoSuchEntry
		}
		e := mapEntry(upnp.maps[i], now)
		return e[3:], upnpOK
	case "AddPortMapping", "AddAnyPortMapping":
		ext, err1 := strconv.Atoi(a["NewExternalPort"])
		in, err2 := strconv.Atoi(a["NewInternalPort"])
		lease, err3 := strconv.ParseInt(orZero(a["NewLeaseDuration"]), 10, 64)
		proto := protoOf(a["NewProtocol"])
		if err1 != nil || err2 != nil || err3 != nil || proto == "" || lease < 0 {
			return nil, upnpInvalidArgs
		}
		if a["NewRemoteHost"] != "" {
			return nil, 726
		}
		if ext == 0 && action == "AddPortMapping" {
			return nil, 716
		}
		upnp.Lock()
		defer upnp.Unlock()
		if !upnpReachable() {
			return nil, upnpActionFailed
		}
		if a["NewEnabled"] == "0" {
			upnpDeleteLocked(proto, ext, client)
			upnpSyncLocked()
			return nil, upnpOK
		}
		m := UPnPMap{Proto: proto, ExtPort: ext, IntIP: a["NewInternalClient"], IntPort: in, Desc: sys.Truncate(a["NewPortMappingDescription"], 64), By: "upnp"}
		if lease > 0 {
			m.Expires = now.Unix() + lease
		}
		got, code := upnpAddLocked(m, client, action == "AddPortMapping")
		if code != upnpOK {
			return nil, code
		}
		upnpSyncLocked()
		if action == "AddAnyPortMapping" {
			return [][2]string{{"NewReservedPort", strconv.Itoa(got.ExtPort)}}, upnpOK
		}
		return nil, upnpOK
	case "DeletePortMapping":
		ext, err := strconv.Atoi(a["NewExternalPort"])
		proto := protoOf(a["NewProtocol"])
		if err != nil || proto == "" {
			return nil, upnpInvalidArgs
		}
		upnp.Lock()
		defer upnp.Unlock()
		if code := upnpDeleteLocked(proto, ext, client); code != upnpOK {
			return nil, code
		}
		upnpSyncLocked()
		return nil, upnpOK
	}
	return nil, 401
}

func orZero(s string) string {
	if s == "" {
		return "0"
	}
	return s
}

// commonIfAction answers WANCommonInterfaceConfig from the uplink's counters (ui4 wraps at 2^32 by definition)
func commonIfAction(action string) ([][2]string, int) {
	up, _ := netutil.DetectUplink()
	counter := func(k string) string {
		v, _ := strconv.ParseUint(netutil.ReadSysNet(up, "statistics/"+k), 10, 64)
		return strconv.FormatUint(v%(1<<32), 10)
	}
	switch action {
	case "GetCommonLinkProperties":
		link := "Down"
		if up != "" {
			link = "Up"
		}
		return [][2]string{{"NewWANAccessType", "Ethernet"}, {"NewLayer1UpstreamMaxBitRate", "1000000000"},
			{"NewLayer1DownstreamMaxBitRate", "1000000000"}, {"NewPhysicalLinkStatus", link}}, upnpOK
	case "GetTotalBytesSent":
		return [][2]string{{"NewTotalBytesSent", counter("tx_bytes")}}, upnpOK
	case "GetTotalBytesReceived":
		return [][2]string{{"NewTotalBytesReceived", counter("rx_bytes")}}, upnpOK
	case "GetTotalPacketsSent":
		return [][2]string{{"NewTotalPacketsSent", counter("tx_packets")}}, upnpOK
	case "GetTotalPacketsReceived":
		return [][2]string{{"NewTotalPacketsReceived", counter("rx_packets")}}, upnpOK
	}
	return nil, 401
}
