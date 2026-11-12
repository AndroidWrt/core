// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).

package ops

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"errors"
	"testing"
)

type tarEntry struct {
	name string
	data string
	typ  byte
}

func mkTar(t *testing.T, entries ...tarEntry) []byte {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, e := range entries {
		h := &tar.Header{Name: e.name, Mode: 0600, Size: int64(len(e.data)), Typeflag: e.typ}
		if e.typ == 0 {
			h.Typeflag = tar.TypeReg
		}
		if h.Typeflag == tar.TypeSymlink {
			h.Size, h.Linkname = 0, "/data/adb"
		}
		if err := tw.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		if h.Typeflag == tar.TypeReg {
			tw.Write([]byte(e.data))
		}
	}
	tw.Close()
	gz.Close()
	return buf.Bytes()
}

func TestReadBackup(t *testing.T) {
	cfg := tarEntry{name: "etc/config.json", data: `{"system":{"hostname":"x"}}`}
	bad := map[string][]byte{
		"not gzip":       []byte("definitely not a tarball"),
		"traversal":      mkTar(t, cfg, tarEntry{name: "etc/../bin/rebornd", data: "evil"}),
		"absolute":       mkTar(t, cfg, tarEntry{name: "/data/androidwrt/bin/x", data: "evil"}),
		"outside etc":    mkTar(t, cfg, tarEntry{name: "bin/rebornd", data: "evil"}),
		"symlink":        mkTar(t, cfg, tarEntry{name: "etc/link", typ: tar.TypeSymlink}),
		"no config":      mkTar(t, tarEntry{name: "etc/profile", data: "x"}),
		"broken config":  mkTar(t, tarEntry{name: "etc/config.json", data: "{oops"}),
		"prefix trick":   mkTar(t, cfg, tarEntry{name: "etcx/evil", data: "evil"}),
		"dot-dot inside": mkTar(t, cfg, tarEntry{name: "etc/ssh/../../run/x", data: "evil"}),
	}
	for name, b := range bad {
		if _, err := readBackup(b); !errors.Is(err, errBackup) {
			t.Errorf("%s: want errBackup, got %v", name, err)
		}
	}
	good := mkTar(t, tarEntry{name: "etc/", typ: tar.TypeDir}, cfg, tarEntry{name: "./etc/ssh/authorized_keys", data: "ssh-ed25519 AAAA"})
	es, err := readBackup(good)
	if err != nil {
		t.Fatalf("valid archive rejected: %v", err)
	}
	if len(es) != 3 || es[2].name != "etc/ssh/authorized_keys" {
		t.Fatalf("unexpected entries: %+v", es)
	}
}
