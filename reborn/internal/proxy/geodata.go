// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).

package proxy

import (
	"bufio"
	"encoding/binary"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/AndroidWrt/core/reborn/internal/sys"
)

var geoCache = struct {
	sync.Mutex
	m map[string]geoEntry
}{m: map[string]geoEntry{}}

type geoEntry struct {
	mod   time.Time
	size  int64
	codes map[string]bool
}

func GeoCodes(file string) map[string]bool {
	path := filepath.Join(sys.ShareDir, file)
	st, err := os.Stat(path)
	if err != nil {
		return nil
	}
	geoCache.Lock()
	defer geoCache.Unlock()
	if e, ok := geoCache.m[file]; ok && e.mod.Equal(st.ModTime()) && e.size == st.Size() {
		return e.codes
	}
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	r := bufio.NewReaderSize(f, 64<<10)
	codes := map[string]bool{}
	for {
		key, err := binary.ReadUvarint(r)
		if err != nil || key != 1<<3|2 {
			break
		}
		n, err := binary.ReadUvarint(r)
		if err != nil {
			break
		}
		rest := int64(n)
		if k2, err := binary.ReadUvarint(r); err == nil && k2 == 1<<3|2 {
			rest -= int64(uvarintLen(k2))
			if l, err := binary.ReadUvarint(r); err == nil && l < 256 {
				rest -= int64(uvarintLen(l)) + int64(l)
				buf := make([]byte, l)
				if _, err := io.ReadFull(r, buf); err == nil {
					codes[strings.ToUpper(string(buf))] = true
				}
			}
		}
		if rest < 0 {
			break
		}
		if _, err := r.Discard(int(rest)); err != nil {
			break
		}
	}
	geoCache.m[file] = geoEntry{st.ModTime(), st.Size(), codes}
	return codes
}

func uvarintLen(v uint64) int {
	n := 1
	for v >= 0x80 {
		v >>= 7
		n++
	}
	return n
}

func GeoAvailable(v string) bool {
	var file, code string
	switch {
	case strings.HasPrefix(v, "geosite:"):
		file, code = "geosite.dat", strings.TrimPrefix(v, "geosite:")
	case strings.HasPrefix(v, "geoip:"):
		file, code = "geoip.dat", strings.TrimPrefix(v, "geoip:")
	default:
		return true
	}
	code = strings.TrimPrefix(code, "!")
	if i := strings.IndexByte(code, '@'); i >= 0 {
		code = code[:i]
	}
	codes := GeoCodes(file)
	return codes != nil && codes[strings.ToUpper(code)]
}
