// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).

package services

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/AndroidWrt/core/reborn/internal/config"
)

// The worked example of Alibaba Cloud DNS's "signature mechanism" document (AccessKeySecret testsecret)
func TestAliyunSignatureVector(t *testing.T) {
	p := map[string]string{
		"Format": "XML", "AccessKeyId": "testid", "Action": "DescribeDomainRecords", "SignatureMethod": "HMAC-SHA1",
		"DomainName": "example.com", "SignatureNonce": "f59ed6a9-83fc-473b-9cc6-99c95df3856e", "SignatureVersion": "1.0",
		"Version": "2015-01-09", "Timestamp": "2016-03-24T16:41:54Z",
	}
	if got := aliSign(p, "testsecret"); got != "uRpHwaSEt3J+6KQD//svCh/x+pI=" {
		t.Errorf("signature %s", got)
	}
	// RFC 3986 rules of the signature: space is %20 (not +), * is %2A, ~ stays
	if got := aliEscape("a b*c~d:/"); got != "a%20b%2Ac~d%3A%2F" {
		t.Errorf("escape %s", got)
	}
}

func TestSplitDomain(t *testing.T) {
	for _, c := range [][4]string{
		{"home.example.com", "", "home", "example.com"},
		{"example.com", "", "@", "example.com"},
		{"a.b.example.com.cn", "example.com.cn", "a.b", "example.com.cn"},
		{"example.com.cn", "example.com.cn", "@", "example.com.cn"},
	} {
		if rr, z := splitDomain(c[0], c[1]); rr != c[2] || z != c[3] {
			t.Errorf("splitDomain(%q, %q) = %q %q", c[0], c[1], rr, z)
		}
	}
}

func TestFirstIP(t *testing.T) {
	if ip := firstIP("<html>\u5f53\u524d IP\uff1a203.0.113.9 \u6765\u81ea\u4e8e\uff1a\u2026</html>", false); ip == nil || ip.String() != "203.0.113.9" {
		t.Errorf("v4 from html: %v", ip)
	}
	if ip := firstIP("2001:db8:1::5\n", true); ip == nil || ip.String() != "2001:db8:1::5" {
		t.Errorf("v6: %v", ip)
	}
	if ip := firstIP("127.0.0.1 0.0.0.0", false); ip != nil {
		t.Errorf("non-global address accepted: %v", ip)
	}
}

func TestDDNSCloudflare(t *testing.T) {
	var calls []string
	content := "198.51.100.1"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" {
			w.Write([]byte(`{"success":false,"errors":[{"code":10000,"message":"Authentication error"}]}`))
			return
		}
		calls = append(calls, r.Method+" "+r.URL.Path+"?"+r.URL.RawQuery)
		switch {
		case r.URL.Path == "/zones" && r.URL.Query().Get("name") == "example.com":
			w.Write([]byte(`{"success":true,"result":[{"id":"z1"}]}`))
		case r.URL.Path == "/zones":
			w.Write([]byte(`{"success":true,"result":[]}`))
		case r.Method == "GET" && r.URL.Path == "/zones/z1/dns_records":
			w.Write([]byte(`{"success":true,"result":[{"id":"r1","content":"` + content + `"}]}`))
		case r.Method == "PATCH" && r.URL.Path == "/zones/z1/dns_records/r1":
			var b map[string]string
			json.NewDecoder(r.Body).Decode(&b)
			content = b["content"]
			w.Write([]byte(`{"success":true,"result":{}}`))
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	cfAPI = srv.URL
	s := config.DDNSService{Provider: "cloudflare", Domain: "home.lab.example.com", Password: "tok"}
	changed, err := ddnsCloudflare(srv.Client(), s, "203.0.113.5")
	if err != nil || !changed || content != "203.0.113.5" {
		t.Fatalf("update: %v %v %s", changed, err, content)
	}
	// The zone is the longest suffix the account has: lab.example.com is tried first, then example.com
	if !strings.Contains(calls[0], "name=home.lab.example.com") || !strings.Contains(calls[2], "name=example.com") {
		t.Errorf("zone lookup order: %v", calls)
	}
	calls = nil
	if changed, err := ddnsCloudflare(srv.Client(), s, "203.0.113.5"); err != nil || changed {
		t.Errorf("up-to-date record was touched: %v %v", changed, err)
	}
	for _, c := range calls {
		if strings.HasPrefix(c, "PATCH") {
			t.Errorf("PATCH for an up-to-date record")
		}
	}
	s.Password = "wrong"
	if _, err := ddnsCloudflare(srv.Client(), s, "203.0.113.6"); err == nil || !strings.Contains(err.Error(), "Authentication error") {
		t.Errorf("bad token: %v", err)
	}
}

func TestDDNSAliyun(t *testing.T) {
	var actions []string
	value, recID := "", ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		p := map[string]string{}
		for k := range q {
			if k != "Signature" {
				p[k] = q.Get(k)
			}
		}
		if q.Get("AccessKeyId") != "kid" || aliSign(p, "ksecret") != q.Get("Signature") {
			w.WriteHeader(400)
			w.Write([]byte(`{"Code":"SignatureDoesNotMatch","Message":"bad signature"}`))
			return
		}
		actions = append(actions, q.Get("Action"))
		switch q.Get("Action") {
		case "DescribeSubDomainRecords":
			if q.Get("SubDomain") != "home.example.com" || q.Get("Type") != "A" {
				w.WriteHeader(400)
				return
			}
			if recID == "" {
				w.Write([]byte(`{"DomainRecords":{"Record":[]}}`))
			} else {
				w.Write([]byte(`{"DomainRecords":{"Record":[{"RecordId":"` + recID + `","RR":"home","Value":"` + value + `"}]}}`))
			}
		case "AddDomainRecord":
			if q.Get("DomainName") != "example.com" || q.Get("RR") != "home" {
				w.WriteHeader(400)
				return
			}
			recID, value = "42", q.Get("Value")
			w.Write([]byte(`{"RecordId":"42"}`))
		case "UpdateDomainRecord":
			if q.Get("RecordId") != recID {
				w.WriteHeader(400)
				return
			}
			value = q.Get("Value")
			w.Write([]byte(`{"RecordId":"42"}`))
		}
	}))
	defer srv.Close()
	aliAPI = srv.URL + "/"
	s := config.DDNSService{Provider: "aliyun", Domain: "home.example.com", Username: "kid", Password: "ksecret"}
	for _, step := range []struct {
		ip      string
		changed bool
	}{{"203.0.113.5", true}, {"203.0.113.5", false}, {"203.0.113.6", true}} {
		changed, err := ddnsAliyun(srv.Client(), s, step.ip)
		if err != nil || changed != step.changed || value != step.ip {
			t.Fatalf("ip %s: changed %v err %v value %s (actions %v)", step.ip, changed, err, value, actions)
		}
	}
	if strings.Join(actions, ",") != "DescribeSubDomainRecords,AddDomainRecord,DescribeSubDomainRecords,DescribeSubDomainRecords,UpdateDomainRecord" {
		t.Errorf("actions %v", actions)
	}
	s.Password = "wrong"
	if _, err := ddnsAliyun(srv.Client(), s, "203.0.113.7"); err == nil || !strings.Contains(err.Error(), "SignatureDoesNotMatch") {
		t.Errorf("bad secret: %v", err)
	}
}

func TestDDNSDNSPod(t *testing.T) {
	var actions []string
	value := ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		ts, _ := strconv.ParseInt(r.Header.Get("X-TC-Timestamp"), 10, 64)
		action := r.Header.Get("X-TC-Action")
		if r.Header.Get("Authorization") != tc3Auth("sid", "skey", r.Host, "dnspod", action, string(body), ts) || r.Header.Get("X-TC-Version") != "2021-03-23" {
			w.Write([]byte(`{"Response":{"Error":{"Code":"AuthFailure.SignatureFailure","Message":"bad"}}}`))
			return
		}
		actions = append(actions, action)
		var a map[string]interface{}
		json.Unmarshal(body, &a)
		if a["Domain"] != "example.com" || (a["Subdomain"] != "home" && a["SubDomain"] != "home") {
			w.Write([]byte(`{"Response":{"Error":{"Code":"InvalidParameter","Message":"domain"}}}`))
			return
		}
		switch action {
		case "DescribeRecordList":
			if value == "" {
				w.Write([]byte(`{"Response":{"Error":{"Code":"ResourceNotFound.NoDataOfRecord","Message":"none"}}}`))
			} else {
				w.Write([]byte(`{"Response":{"RecordList":[{"RecordId":7,"Value":"` + value + `","Line":"\u9ed8\u8ba4"}]}}`))
			}
		case "CreateRecord", "ModifyRecord":
			value = a["Value"].(string)
			w.Write([]byte(`{"Response":{"RecordId":7}}`))
		}
	}))
	defer srv.Close()
	tcAPI = srv.URL
	s := config.DDNSService{Provider: "dnspod", Domain: "home.example.com", Username: "sid", Password: "skey"}
	if changed, err := ddnsDNSPod(srv.Client(), s, "203.0.113.5"); err != nil || !changed || value != "203.0.113.5" {
		t.Fatalf("create: %v %v", changed, err)
	}
	if changed, err := ddnsDNSPod(srv.Client(), s, "203.0.113.5"); err != nil || changed {
		t.Errorf("unchanged: %v %v", changed, err)
	}
	if changed, err := ddnsDNSPod(srv.Client(), s, "203.0.113.9"); err != nil || !changed || value != "203.0.113.9" {
		t.Errorf("modify: %v %v", changed, err)
	}
	if strings.Join(actions, ",") != "DescribeRecordList,CreateRecord,DescribeRecordList,DescribeRecordList,ModifyRecord" {
		t.Errorf("actions %v", actions)
	}
	s.Password = "nope"
	if _, err := ddnsDNSPod(srv.Client(), s, "203.0.113.9"); err == nil || !strings.Contains(err.Error(), "SignatureFailure") {
		t.Errorf("bad key: %v", err)
	}
}

func TestDDNSDuckAndCustom(t *testing.T) {
	var got url.Values
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.URL.Query()
		switch r.URL.Path {
		case "/duck":
			if got.Get("token") == "t" {
				w.Write([]byte("OK"))
			} else {
				w.Write([]byte("KO"))
			}
		case "/nic/update":
			if u, p, _ := r.BasicAuth(); u == "me" && p == "pw" {
				w.Write([]byte("good " + got.Get("myip")))
			} else {
				w.Write([]byte("badauth"))
			}
		}
	}))
	defer srv.Close()
	duckAPI = srv.URL + "/duck"
	if _, err := ddnsDuck(srv.Client(), config.DDNSService{Domain: "myhome.duckdns.org", Password: "t"}, "203.0.113.5"); err != nil || got.Get("domains") != "myhome" || got.Get("ip") != "203.0.113.5" {
		t.Errorf("duckdns: %v %v", err, got)
	}
	if _, err := ddnsDuck(srv.Client(), config.DDNSService{Domain: "myhome", Password: "x"}, "203.0.113.5"); err == nil {
		t.Error("duckdns KO accepted")
	}
	u := strings.Replace(srv.URL, "http://", "http://[USERNAME]:[PASSWORD]@", 1) + "/nic/update?hostname=[DOMAIN]&myip=[IP]"
	s := config.DDNSService{Provider: "custom", Domain: "h.example.net", Username: "me", Password: "pw", UpdateURL: u}
	if _, err := ddnsCustom(srv.Client(), s, "203.0.113.5"); err != nil || got.Get("hostname") != "h.example.net" || got.Get("myip") != "203.0.113.5" {
		t.Errorf("custom: %v %v", err, got)
	}
	s.Password = "wrong"
	if _, err := ddnsCustom(srv.Client(), s, "203.0.113.5"); err == nil || !strings.Contains(err.Error(), "badauth") {
		t.Errorf("dyndns2 badauth accepted: %v", err)
	}
}

func TestValidateDDNS(t *testing.T) {
	good := []config.DDNSService{{ID: "a", Name: "Home", Provider: "cloudflare", Domain: "home.example.com", Password: "t", IPSource: "web", CheckInterval: 10}}
	if err := ValidateDDNS(good); err != nil {
		t.Fatalf("good: %v", err)
	}
	for _, s := range []config.DDNSService{
		{ID: "b", Name: "x", Provider: "nope", Domain: "a.example.com", Password: "t", IPSource: "web", CheckInterval: 10},
		{ID: "b", Name: "x", Provider: "cloudflare", Domain: "not a domain", Password: "t", IPSource: "web", CheckInterval: 10},
		{ID: "b", Name: "x", Provider: "cloudflare", Domain: "a.example.com", IPSource: "web", CheckInterval: 10},
		{ID: "b", Name: "x", Provider: "aliyun", Domain: "a.example.com", Password: "t", IPSource: "web", CheckInterval: 10},
		{ID: "b", Name: "x", Provider: "custom", Domain: "a.example.com", UpdateURL: "file:///etc/passwd", IPSource: "web", CheckInterval: 10},
		{ID: "b", Name: "x", Provider: "cloudflare", Domain: "a.example.com", Zone: "other.org", Password: "t", IPSource: "web", CheckInterval: 10},
		{ID: "b", Name: "x", Provider: "cloudflare", Domain: "a.example.com", Password: "t", IPSource: "web", CheckInterval: 0},
		{ID: "b", Name: "x", Provider: "cloudflare", Domain: "a.example.com", Password: "t", IPSource: "script", CheckInterval: 10},
	} {
		if ValidateDDNS([]config.DDNSService{s}) == nil {
			t.Errorf("accepted %+v", s)
		}
	}
}
