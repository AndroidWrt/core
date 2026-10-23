package main

import (
	"errors"
	"os"
	"testing"
)

func TestPickInterceptor(t *testing.T) {
	c := defaultConfig()
	c.Intercept = "vpn"
	ic := pickInterceptor(c)
	var ce *codedErr
	if ic.Name() != "vpn" || !errors.As(ic.Available(), &ce) || ce.Code != "vpn_unavailable" {
		t.Errorf("vpn: got %s / %v", ic.Name(), ic.Available())
	}
	if st := interceptStatus(c); st.Available || st.Reason != "vpn_unavailable" || st.Backend != "vpn" {
		t.Errorf("vpn status = %+v", st)
	}
	c.Intercept = "tproxy"
	if pickInterceptor(c).Name() != "tproxy" {
		t.Error("explicit tproxy not honoured")
	}
	// auto: the transparent gateway exactly when rebornd itself is root
	c.Intercept = "auto"
	want := "vpn"
	if os.Geteuid() == 0 {
		want = "tproxy"
	}
	if got := pickInterceptor(c).Name(); got != want {
		t.Errorf("auto picked %s, want %s", got, want)
	}
}
