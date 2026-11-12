// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).

package platform

import (
	"reflect"
	"testing"

	"github.com/AndroidWrt/core/reborn/internal/config"
)

// The row is the content tool's real output on the SCR01 for a probe APN with commas and colons in its values
func TestParseContentRows(t *testing.T) {
	cols := []string{"_id", "name", "apn", "type", "mmsc", "user", "password", "authtype", "proxy"}
	out := "Row: 0 _id=17, name=AWRT, PROBE, apn=awrt.probe, type=default,mms, mmsc=http://mms.example:8080/x, user=a=b, c, password=p:w, authtype=-1, proxy=\n" +
		"Row: 1 _id=18, name=EE, apn=everywhere, type=default, mmsc=NULL, user=, password=, authtype=0, proxy=NULL\n" +
		"Row: 2 _id=19, broken=1\n"
	rows := ParseContentRows(out, cols)
	want := []map[string]string{
		{"_id": "17", "name": "AWRT, PROBE", "apn": "awrt.probe", "type": "default,mms", "mmsc": "http://mms.example:8080/x",
			"user": "a=b, c", "password": "p:w", "authtype": "-1", "proxy": ""},
		{"_id": "18", "name": "EE", "apn": "everywhere", "type": "default", "mmsc": "", "user": "", "password": "",
			"authtype": "0", "proxy": ""},
	}
	if !reflect.DeepEqual(rows, want) {
		t.Fatalf("rows\n got %v\nwant %v", rows, want)
	}
	if rows := ParseContentRows("No result found.", cols); len(rows) != 0 {
		t.Fatalf("empty result parsed as %v", rows)
	}
}

// Read back on the SCR01: --bind 'mmsc:s:http\://mms.example\:8080/x' stores http://mms.example:8080/x
func TestBindValue(t *testing.T) {
	if got := BindValue("http://mms.example:8080/x"); got != `http\://mms.example\:8080/x` {
		t.Fatal(got)
	}
	a := &config.APN{Name: "n", APN: "a", AuthType: 1, MMSC: "http://m:1"}
	args := APNBinds(a)
	if !containsStr(args, `mmsc:s:http\://m\:1`) || !containsStr(args, "authtype:i:1") || !containsStr(args, "edited:i:1") || !containsStr(args, "proxy:s:") {
		t.Fatalf("binds %v", args)
	}
}

func containsStr(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}
