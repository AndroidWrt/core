// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).

package platform

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/AndroidWrt/core/reborn/internal/sys"
)

// Shaped after Android 11's ServiceState / SignalStrength toString (LTE anchor with an NR NSA leg)
const telephonyDump = `last known state:
  Phone Id=0
  mCallState=0
  mServiceState={mVoiceRegState=0(IN_SERVICE), mDataRegState=0(IN_SERVICE), mChannelNumber=1850, duplexMode()=1, mCellBandwidths=[20000, 10000], mOperatorAlphaLong=au, mOperatorAlphaShort=au, isManualNetworkSelection=false(automatic), getRilVoiceRadioTechnology=14(LTE), getRilDataRadioTechnology=14(LTE), mNetworkRegistrationInfos=[NetworkRegistrationInfo{ domain=PS transportType=WWAN registrationState=HOME roamingType=NOT_ROAMING accessNetworkTechnology=LTE cellIdentity=CellIdentityLte:{ mCi=12345 mPci=301 mTac=4660 mEarfcn=1850 mBands=[3] mBandwidth=20000 mMcc=440 mMnc=51 mAlphaLong=au mAlphaShort=au} nrState=CONNECTED}], mIsDataRoamingFromRegistration=false, mIsIwlanPreferred=false}
  mSignalStrength=SignalStrength:{mCdma=CellSignalStrengthCdma: cdmaDbm=2147483647 cdmaEcio=2147483647 level=0,mGsm=CellSignalStrengthGsm: rssi=2147483647 ber=2147483647 mTa=2147483647 mLevel=0,mWcdma=CellSignalStrengthWcdma: ss=2147483647 ber=2147483647 rscp=2147483647 ecno=2147483647 mLevel=0,mTdscdma=CellSignalStrengthTdscdma: rssi=2147483647 ber=2147483647 rscp=2147483647 mLevel=0,mLte=CellSignalStrengthLte: rssi=-55 rsrp=-87 rsrq=-8 rssnr=12 cqi=2147483647 ta=2147483647 level=3 parametersUseForLevel=0,mNr=CellSignalStrengthNr:{ csiRsrp = 2147483647 csiRsrq = 2147483647 csiSinr = 2147483647 ssRsrp = -91 ssRsrq = -11 ssSinr = 17 level = 4 parametersUseForLevel = 0 },primary=CellSignalStrengthLte}
  mMessageWaiting=false
  Phone Id=1
  mServiceState={mVoiceRegState=1(OUT_OF_SERVICE), mDataRegState=1(OUT_OF_SERVICE), mOperatorAlphaLong=null}
`

func TestParseTelephonyRegistry(t *testing.T) {
	c := ParseTelephonyRegistry(telephonyDump)
	if !c.Registered || c.Operator != "au" || c.Network != "LTE+NR" || c.Roaming {
		t.Errorf("registration = %+v", c)
	}
	if c.Channel != 1850 || c.PCI != 301 || len(c.Bands) != 1 || c.Bands[0] != 3 || len(c.Bandwidths) != 2 || c.Bandwidths[1] != 10000 {
		t.Errorf("cell = %+v", c)
	}
	if c.LTE == nil || *c.LTE.RSRP != -87 || *c.LTE.RSRQ != -8 || *c.LTE.RSSNR != 12 || *c.LTE.RSSI != -55 {
		t.Errorf("lte = %+v", c.LTE)
	}
	// The GSM / CDMA blocks before mLte must not leak into the LTE values, and Integer.MAX_VALUE means "not reported"
	if c.NR == nil || *c.NR.RSRP != -91 || *c.NR.SINR != 17 || c.Level != 4 {
		t.Errorf("nr = %+v level %d", c.NR, c.Level)
	}
	// Only the first phone is read: phone 1 is out of service
	empty := ParseTelephonyRegistry("")
	if empty.Registered || empty.LTE != nil || empty.NR != nil {
		t.Errorf("empty dump = %+v", empty)
	}
	lteOnly := ParseTelephonyRegistry(`  mSignalStrength=SignalStrength:{mLte=CellSignalStrengthLte: rssi=-70 rsrp=-100 rsrq=-12 rssnr=2147483647 level=2,mNr=CellSignalStrengthNr:{ ssRsrp = 2147483647 ssRsrq = 2147483647 ssSinr = 2147483647 level = 0 }}`)
	if lteOnly.NR != nil || lteOnly.LTE == nil || lteOnly.LTE.RSSNR != nil || lteOnly.Level != 2 {
		t.Errorf("lte only = %+v / %+v", lteOnly.LTE, lteOnly.NR)
	}
}

func TestParseDumpsysBattery(t *testing.T) {
	b := ParseDumpsysBattery(`Current Battery Service state:
  AC powered: false
  USB powered: true
  Wireless powered: false
  status: 2
  health: 2
  present: true
  level: 87
  scale: 100
  voltage: 4231
  temperature: 312
  technology: Li-ion
`)
	if b == nil || b.Level != 87 || b.Status != "Charging" || b.Health != "Good" || b.Plugged != "usb" || b.Temp != 31.2 || b.Voltage != 4231 {
		t.Errorf("battery = %+v", b)
	}
	if ParseDumpsysBattery("Can't find service: battery") != nil {
		t.Error("parsed garbage")
	}
}

func TestBatterySysfs(t *testing.T) {
	root := t.TempDir()
	write := func(path, v string) {
		p := filepath.Join(root, "class", "power_supply", path)
		os.MkdirAll(filepath.Dir(p), 0755)
		os.WriteFile(p, []byte(v+"\n"), 0644)
	}
	write("battery/capacity", "64")
	write("battery/status", "Discharging")
	write("battery/temp", "295")
	write("battery/voltage_now", "3900000")
	write("battery/current_now", "-450000")
	write("ac/type", "Mains")
	write("ac/online", "0")
	write("usb/type", "USB")
	write("usb/online", "1")
	b, err := BatteryFromSysfs(root)
	if err != nil || b.Level != 64 || b.Temp != 29.5 || b.Voltage != 3900 || b.Current == nil || *b.Current != -450 || b.Plugged != "usb" {
		t.Errorf("battery = %+v, %v", b, err)
	}
	if _, err := BatteryFromSysfs(t.TempDir()); err == nil {
		t.Error("no battery node but no error")
	}
}

func TestHelperReply(t *testing.T) {
	r, err := ParseHelperReply([]byte("WARNING: linker: something\n{\"ok\":true,\"result\":{\"ssid\":\"x\"}}\n"))
	if err != nil || !r.OK || string(r.Result) != `{"ssid":"x"}` {
		t.Errorf("reply = %+v, %v", r, err)
	}
	r, err = ParseHelperReply([]byte(`{"ok":false,"error":"hotspot_unsupported","detail":"API 29"}`))
	if err != nil || r.OK || r.Error != "hotspot_unsupported" {
		t.Errorf("error reply = %+v, %v", r, err)
	}
	if _, err := ParseHelperReply([]byte("Exception in thread main\n")); err == nil {
		t.Error("garbage accepted")
	}
	_, err = RunHelper("", nil, "version")
	var ce *sys.CodedErr
	if !errors.As(err, &ce) || ce.Code != "agent_missing" {
		t.Errorf("missing apk: %v", err)
	}
}

func TestValidateHotspot(t *testing.T) {
	good := HotspotConfig{SSID: "AndroidWrt", Passphrase: "12345678", Security: "wpa2", Band: "any", Blocked: []string{"AA-BB-CC-DD-EE-FF"}}
	if err := ValidateHotspot(&good); err != nil || good.Blocked[0] != "aa:bb:cc:dd:ee:ff" {
		t.Fatalf("good config: %v %v", err, good.Blocked)
	}
	// Dual band: a channel per band, the single channel is dropped; outside dual, per-band channels are dropped
	dual := HotspotConfig{SSID: "x", Passphrase: "12345678", Security: "wpa2", Band: "dual", Channel: 6,
		Channels: map[string]int{"2g": 6, "5g": 0}, Caps: &HotspotCaps{Dual: true}}
	if err := ValidateHotspot(&dual); err != nil || dual.Channel != 0 || dual.Channels["2g"] != 6 || dual.Caps != nil {
		t.Fatalf("dual config: %v %+v", err, dual)
	}
	single := HotspotConfig{SSID: "x", Passphrase: "12345678", Security: "wpa2", Band: "5g", Channels: map[string]int{"2g": 6}}
	if err := ValidateHotspot(&single); err != nil || len(single.Channels) != 0 {
		t.Fatalf("single band kept per-band channels: %v %+v", err, single)
	}
	open := HotspotConfig{SSID: "Guest", Security: "open", Band: "2g"}
	if err := ValidateHotspot(&open); err != nil {
		t.Errorf("open network rejected: %v", err)
	}
	for _, h := range []HotspotConfig{
		{SSID: "", Passphrase: "12345678", Security: "wpa2", Band: "any"},
		{SSID: "123456789012345678901234567890123", Passphrase: "12345678", Security: "wpa2", Band: "any"},
		{SSID: "x", Passphrase: "short", Security: "wpa2", Band: "any"},
		{SSID: "x", Passphrase: "12345678", Security: "wep", Band: "any"},
		{SSID: "x", Passphrase: "12345678", Security: "wpa2", Band: "60g"},
		{SSID: "x", Passphrase: "12345678", Security: "wpa2", Band: "any", Channel: 999},
		{SSID: "x", Passphrase: "12345678", Security: "wpa2", Band: "any", Blocked: []string{"not-a-mac"}},
		{SSID: "x", Passphrase: "12345678", Security: "wpa2", Band: "dual", Channels: map[string]int{"6g": 5}},
		{SSID: "x", Passphrase: "12345678", Security: "wpa2", Band: "dual", Channels: map[string]int{"5g": 300}},
	} {
		h := h
		if ValidateHotspot(&h) == nil {
			t.Errorf("accepted %+v", h)
		}
	}
}
