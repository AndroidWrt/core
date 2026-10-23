package main

import (
	"bufio"
	"net"
	"os/exec"
	"strings"
	"time"
)

type ProcStatus struct {
	Running bool   `json:"running"`
	PID     int    `json:"pid"`
	Uptime  int64  `json:"uptime"` // seconds
	Version string `json:"version"`
	LastErr string `json:"lastErr"`
}

type Client struct {
	IP   string `json:"ip"`
	MAC  string `json:"mac"`
	Name string `json:"name"`
}

type Status struct {
	Enabled      bool            `json:"enabled"`
	Root         bool            `json:"root"`      // whether rebornd runs as root
	Intercept    InterceptStatus `json:"intercept"` // how traffic gets into xray (intercept.go)
	Xray         ProcStatus      `json:"xray"`
	Smartdns     ProcStatus      `json:"smartdns"`
	APIface      string          `json:"apIface"`
	APAddr       string          `json:"apAddr"`
	UplinkIface  string          `json:"uplinkIface"`
	UplinkAddr   string          `json:"uplinkAddr"`
	ActiveNode   string          `json:"activeNode"`
	RulesApplied bool            `json:"rulesApplied"`
	Clients      []Client        `json:"clients"`
	Ver          CoreVers        `json:"coreVers"`
}

type CoreVers struct {
	Xray     string `json:"xray"`
	Smartdns string `json:"smartdns"`
	Geo      string `json:"geo"`
}

func procStatus(p *Proc, version string) ProcStatus {
	s := ProcStatus{Version: version}
	if p != nil && p.alive() {
		s.Running = true
		s.PID = p.cmd.Process.Pid
		s.Uptime = int64(time.Since(p.Started).Seconds())
	}
	if p != nil {
		s.LastErr = p.LastErr
	}
	return s
}

func binVersion(bin string, args ...string) string {
	out, err := exec.Command(bin, args...).CombinedOutput()
	if err != nil {
		return ""
	}
	line := strings.SplitN(strings.TrimSpace(string(out)), "\n", 2)[0]
	return strings.TrimSpace(line)
}

func ifaceAddr(name string) string {
	in, err := net.InterfaceByName(name)
	if err != nil {
		return ""
	}
	addrs, _ := in.Addrs()
	for _, a := range addrs {
		if ipn, ok := a.(*net.IPNet); ok && ipn.IP.To4() != nil {
			return ipn.String()
		}
	}
	return ""
}

// detectUplink returns the egress interface of the default route
func detectUplink() (string, string) {
	out, err := exec.Command("/system/bin/ip", "route", "show", "default").CombinedOutput()
	if err == nil {
		fields := strings.Fields(string(out))
		for i, f := range fields {
			if f == "dev" && i+1 < len(fields) {
				iface := fields[i+1]
				return iface, ifaceAddr(iface)
			}
		}
	}
	return "", ""
}

// apClients reads the AP interface's neighbor table + dnsmasq lease names
func apClients(ap string) []Client {
	leases := readLeases()
	var cs []Client
	out, err := exec.Command("/system/bin/ip", "neigh", "show", "dev", ap).CombinedOutput()
	if err != nil {
		return cs
	}
	sc := bufio.NewScanner(strings.NewReader(string(out)))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) < 1 {
			continue
		}
		ip := f[0]
		mac := ""
		state := ""
		for i := 0; i < len(f); i++ {
			if f[i] == "lladdr" && i+1 < len(f) {
				mac = f[i+1]
			}
		}
		if len(f) > 0 {
			state = f[len(f)-1]
		}
		if state == "FAILED" || mac == "" {
			continue
		}
		cs = append(cs, Client{IP: ip, MAC: mac, Name: leases[strings.ToLower(mac)]})
	}
	return cs
}

func readLeases() map[string]string {
	m := map[string]string{}
	for _, path := range []string{"/data/misc/dhcp/dnsmasq.leases", "/data/misc/dhcp/dhcpd.leases"} {
		out, err := exec.Command("/system/bin/cat", path).CombinedOutput()
		if err != nil {
			continue
		}
		sc := bufio.NewScanner(strings.NewReader(string(out)))
		for sc.Scan() {
			f := strings.Fields(sc.Text())
			// Format: <expiry> <mac> <ip> <name> <clientid>
			if len(f) >= 4 {
				m[strings.ToLower(f[1])] = f[3]
			}
		}
	}
	return m
}

func getStatus() Status {
	c := getConfig()
	s := Status{Enabled: c.Enabled}
	s.Root = isRoot()
	s.Intercept = interceptStatus(c)

	supMu.Lock()
	s.Xray = procStatus(xrayP, "")
	s.Smartdns = procStatus(smartP, "")
	ap := ""
	if curIC != nil {
		ap = curIC.Iface()
	}
	supMu.Unlock()

	if ap == "" {
		ap = detectAPInterface(c.APInterface)
	}
	s.APIface = ap
	s.APAddr = ifaceAddr(ap)
	s.UplinkIface, s.UplinkAddr = detectUplink()
	s.RulesApplied = rulesPresent()
	s.Clients = apClients(ap)

	if n := activeNode(c); n != nil {
		s.ActiveNode = n.Name
	}
	s.Ver = CoreVers{
		Xray:     binVersion(xrayBin(), "version"),
		Smartdns: binVersion(smartdnsBin(), "-v"),
	}
	return s
}

// rulesPresent checks whether the main mangle chain is hooked in
func rulesPresent() bool {
	out, err := exec.Command("/system/bin/iptables", "-t", "mangle", "-S", "PREROUTING").CombinedOutput()
	if err != nil {
		return false
	}
	return strings.Contains(string(out), chainMain)
}
