package main

import "os"

// Interception layer (DEV.md §0): the part that decides how traffic gets into xray.
// Everything above it — nodes, subscriptions, routing, SmartDNS, the panel and the config — is shared;
// reconcile() starts the cores, then hands over to one backend:
//
//   tproxy  root: iptables TPROXY + policy routing (netrules.go) for hotspot clients
//   vpn     no root: Android VpnService + tun2socks into xray's socks inbound, provided by a companion app (planned)
//
// cfg.Intercept picks one explicitly; "auto" (the default) uses tproxy when rebornd has root and vpn otherwise.

type Interceptor interface {
	Name() string
	// Available returns nil when the backend can run on this device, otherwise a coded error saying why not
	Available() error
	// Apply starts intercepting; the cores are already running
	Apply(c *Config) error
	// Clear stops intercepting; also used to clean up leftovers, so it must be safe when nothing is applied
	Clear()
	// Iface is the interface the interception is bound to ("" when none)
	Iface() string
}

type tproxyBackend struct{ ap string }

func (b *tproxyBackend) Name() string { return "tproxy" }

// rebornd runs iptables / ip itself, so it needs to be root (a working su alone is not enough)
func (b *tproxyBackend) Available() error {
	if os.Geteuid() != 0 {
		return cerr("root_required", "")
	}
	return nil
}

func (b *tproxyBackend) Apply(c *Config) error {
	ap, err := applyTproxy(c)
	b.ap = ap
	return err
}

func (b *tproxyBackend) Clear() {
	clearTproxy(b.ap)
	teardownRouting()
	b.ap = ""
}

func (b *tproxyBackend) Iface() string { return b.ap }

// vpnBackend is the plug point for rootless mode. The VpnService side lives in a companion app that does not exist yet,
// so it reports itself unavailable instead of pretending to work.
type vpnBackend struct{}

func (vpnBackend) Name() string { return "vpn" }

func (vpnBackend) Available() error {
	return cerr("vpn_unavailable", "")
}

func (b vpnBackend) Apply(c *Config) error { return b.Available() }
func (vpnBackend) Clear()                  {}
func (vpnBackend) Iface() string           { return "" }

var (
	tproxyIC   = &tproxyBackend{}
	vpnIC      = vpnBackend{}
	backends   = []Interceptor{tproxyIC, vpnIC}
	interModes = map[string]bool{"auto": true, "tproxy": true, "vpn": true}
)

// pickInterceptor returns the backend for this config on this device
func pickInterceptor(c *Config) Interceptor {
	switch c.Intercept {
	case "tproxy":
		return tproxyIC
	case "vpn":
		return vpnIC
	}
	if tproxyIC.Available() == nil {
		return tproxyIC
	}
	return vpnIC
}

// InterceptStatus is what the panel shows about the interception layer
type InterceptStatus struct {
	Mode      string `json:"mode"`      // configured: auto | tproxy | vpn
	Backend   string `json:"backend"`   // the one reconcile() uses: tproxy | vpn
	Available bool   `json:"available"` // whether it can run here (the master switch is disabled otherwise)
	Reason    string `json:"reason"`    // error code when not available
}

func interceptStatus(c *Config) InterceptStatus {
	ic := pickInterceptor(c)
	s := InterceptStatus{Mode: c.Intercept, Backend: ic.Name(), Available: true}
	if err := ic.Available(); err != nil {
		s.Available = false
		if ce, ok := err.(*codedErr); ok {
			s.Reason = ce.Code
		}
	}
	return s
}
