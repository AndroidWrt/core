package main

import (
	"bufio"
	"encoding/binary"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// geoCodes reads the category codes actually present in geoip.dat / geosite.dat.
// xray refuses to start on a code that doesn't exist (e.g. the v2fly geosite has no gfw), so check before generating the config.
// The file format is protobuf: field 1 of the list is the entry, field 1 of the entry is country_code.
var geoCache = struct {
	sync.Mutex
	m map[string]geoEntry
}{m: map[string]geoEntry{}}

type geoEntry struct {
	mod   time.Time
	size  int64
	codes map[string]bool
}

func geoCodes(file string) map[string]bool {
	path := filepath.Join(ShareDir, file)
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
	// Streaming read: only the leading country_code of each entry is read and the rest is skipped, to avoid loading a file of tens of MB into memory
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

// geoAvailable reports whether geosite:xx / geoip:xx is available; other forms (domain:, CIDR, ext:) are not checked
func geoAvailable(v string) bool {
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
	codes := geoCodes(file)
	return codes != nil && codes[strings.ToUpper(code)]
}
