// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).

package proxy

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/AndroidWrt/core/reborn/internal/config"
	"github.com/AndroidWrt/core/reborn/internal/sys"
)

// ParseLinks parses multi-line share links / base64 subscriptions, returning nodes and error messages.
func ParseLinks(text string) ([]config.Node, []string) {
	text = strings.TrimSpace(text)
	if decoded, ok := tryBase64(text); ok && strings.Contains(decoded, "://") {
		text = decoded
	}
	var nodes []config.Node
	var errs []string
	for _, raw := range strings.FieldsFunc(text, func(r rune) bool { return r == '\n' || r == '\r' }) {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		n, err := parseOne(line)
		if err != nil {
			errs = append(errs, err.Error())
			continue
		}
		n.ID = fmt.Sprintf("n%d", time.Now().UnixNano())
		time.Sleep(time.Microsecond)
		nodes = append(nodes, *n)
	}
	return nodes, errs
}

func tryBase64(s string) (string, bool) {
	s = strings.TrimSpace(s)
	for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding} {
		if b, err := enc.DecodeString(s); err == nil {
			return string(b), true
		}
	}
	return "", false
}

func parseOne(link string) (*config.Node, error) {
	switch {
	case strings.HasPrefix(link, "vmess://"):
		return parseVmess(link)
	case strings.HasPrefix(link, "vless://"):
		return parseVless(link)
	case strings.HasPrefix(link, "trojan://"):
		return parseTrojan(link)
	case strings.HasPrefix(link, "ss://"):
		return parseSS(link)
	}
	return nil, fmt.Errorf("unsupported link: %.20s", link)
}

func parseVmess(link string) (*config.Node, error) {
	raw := strings.TrimPrefix(link, "vmess://")
	dec, ok := tryBase64(raw)
	if !ok {
		return nil, fmt.Errorf("vmess: base64 decode failed")
	}
	var m map[string]interface{}
	if err := json.Unmarshal([]byte(dec), &m); err != nil {
		return nil, fmt.Errorf("vmess: invalid json")
	}
	gs := func(k string) string {
		switch v := m[k].(type) {
		case string:
			return v
		case float64:
			return strconv.Itoa(int(v))
		}
		return ""
	}
	n := &config.Node{
		Type:     "vmess",
		Name:     sys.OrDefault(gs("ps"), gs("add")),
		Address:  gs("add"),
		Port:     atoi(gs("port")),
		UUID:     gs("id"),
		AlterID:  atoi(gs("aid")),
		Network:  sys.OrDefault(gs("net"), "tcp"),
		Host:     gs("host"),
		Path:     gs("path"),
		SNI:      gs("sni"),
		Security: tlsSec(gs("tls")),
	}
	if n.Network == "grpc" {
		n.Path = sys.OrDefault(gs("path"), gs("serviceName"))
	}
	return n, nil
}

func parseVless(link string) (*config.Node, error) {
	u, err := url.Parse(link)
	if err != nil {
		return nil, err
	}
	q := u.Query()
	n := &config.Node{
		Type:     "vless",
		Name:     decodeFrag(u.Fragment),
		Address:  u.Hostname(),
		Port:     atoi(u.Port()),
		UUID:     u.User.Username(),
		Flow:     q.Get("flow"),
		Network:  sys.OrDefault(q.Get("type"), "tcp"),
		Security: sys.OrDefault(q.Get("security"), "none"),
		SNI:      q.Get("sni"),
		Host:     q.Get("host"),
		Path:     q.Get("path"),
		FP:       q.Get("fp"),
		PbK:      q.Get("pbk"),
		SID:      q.Get("sid"),
	}
	if n.Network == "grpc" {
		n.Path = q.Get("serviceName")
	}
	if n.Name == "" {
		n.Name = n.Address
	}
	return n, nil
}

func parseTrojan(link string) (*config.Node, error) {
	u, err := url.Parse(link)
	if err != nil {
		return nil, err
	}
	q := u.Query()
	n := &config.Node{
		Type:     "trojan",
		Name:     decodeFrag(u.Fragment),
		Address:  u.Hostname(),
		Port:     atoi(u.Port()),
		Password: u.User.Username(),
		Network:  sys.OrDefault(q.Get("type"), "tcp"),
		Security: sys.OrDefault(q.Get("security"), "tls"),
		SNI:      sys.OrDefault(q.Get("sni"), q.Get("peer")),
		Host:     q.Get("host"),
		Path:     q.Get("path"),
		FP:       q.Get("fp"),
	}
	if n.Network == "grpc" {
		n.Path = q.Get("serviceName")
	}
	if n.Name == "" {
		n.Name = n.Address
	}
	return n, nil
}

func parseSS(link string) (*config.Node, error) {
	body := strings.TrimPrefix(link, "ss://")
	name := ""
	if i := strings.Index(body, "#"); i >= 0 {
		name = decodeFrag(body[i+1:])
		body = body[:i]
	}
	if i := strings.Index(body, "?"); i >= 0 {
		body = body[:i]
	}
	var method, pass, host string
	var port int
	if at := strings.LastIndex(body, "@"); at >= 0 {
		userPart := body[:at]
		hostPart := body[at+1:]
		if dec, ok := tryBase64(userPart); ok {
			userPart = dec
		}
		mp := strings.SplitN(userPart, ":", 2)
		if len(mp) == 2 {
			method, pass = mp[0], mp[1]
		}
		hp := strings.SplitN(hostPart, ":", 2)
		if len(hp) == 2 {
			host = hp[0]
			port = atoi(hp[1])
		}
	} else {
		dec, ok := tryBase64(body)
		if !ok {
			return nil, fmt.Errorf("ss: base64 decode failed")
		}
		at := strings.LastIndex(dec, "@")
		if at < 0 {
			return nil, fmt.Errorf("ss: malformed link")
		}
		mp := strings.SplitN(dec[:at], ":", 2)
		if len(mp) == 2 {
			method, pass = mp[0], mp[1]
		}
		hp := strings.SplitN(dec[at+1:], ":", 2)
		if len(hp) == 2 {
			host = hp[0]
			port = atoi(hp[1])
		}
	}
	if host == "" || port == 0 {
		return nil, fmt.Errorf("ss: missing server address")
	}
	return &config.Node{
		Type:     "shadowsocks",
		Name:     sys.OrDefault(name, host),
		Address:  host,
		Port:     port,
		Method:   method,
		Password: pass,
	}, nil
}

func decodeFrag(s string) string {
	if d, err := url.QueryUnescape(s); err == nil {
		return d
	}
	return s
}

func tlsSec(v string) string {
	if v == "tls" || v == "1" || v == "true" {
		return "tls"
	}
	return "none"
}

func atoi(s string) int {
	n, _ := strconv.Atoi(strings.TrimSpace(s))
	return n
}
