// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).

package services

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/AndroidWrt/core/reborn/internal/config"
	"github.com/AndroidWrt/core/reborn/internal/firewall"
	"github.com/AndroidWrt/core/reborn/internal/httpx"
	"github.com/AndroidWrt/core/reborn/internal/netutil"
	"github.com/AndroidWrt/core/reborn/internal/sys"
)

// Dynamic DNS (mirrors luci-app-ddns / ddns-scripts, "Services → Dynamic DNS"): keeps a host name pointing at the
// uplink's address, which pairs with port forwards and UPnP. A record is only touched when the address changed
// (or the forced interval passed), and providers that can read the record first leave an up-to-date one alone.

type DDNSStatus struct {
	IP         string   `json:"ip"` // address last confirmed at the provider
	LastCheck  int64    `json:"lastCheck"`
	LastUpdate int64    `json:"lastUpdate"`
	NextCheck  int64    `json:"nextCheck"`
	Error      string   `json:"error"`
	Log        []string `json:"log"`
}

var ddns struct {
	sync.Mutex
	status map[string]*DDNSStatus
}

// Provider endpoints (replaced in tests)
var (
	cfAPI   = "https://api.cloudflare.com/client/v4"
	aliAPI  = "https://alidns.aliyuncs.com/"
	tcAPI   = "https://dnspod.tencentcloudapi.com"
	duckAPI = "https://www.duckdns.org/update"
	ipEcho4 = []string{"https://api.ipify.org", "https://4.ipw.cn", "https://api-ipv4.ip.sb/ip"}
	ipEcho6 = []string{"https://api6.ipify.org", "https://6.ipw.cn", "https://api-ipv6.ip.sb/ip"}
)

// dnspodDefaultLine is the name of DNSPod's default resolution line; the API only accepts its Chinese name
const dnspodDefaultLine = "\u9ed8\u8ba4"

func ddnsStatusPath() string { return filepath.Join(sys.RunDir, "ddns.json") }

func ddnsRtype(s config.DDNSService) string {
	if s.IPv6 {
		return "AAAA"
	}
	return "A"
}

// splitDomain returns the record name relative to the zone ("@" for the apex) and the zone
func splitDomain(domain, zone string) (string, string) {
	domain = strings.TrimSuffix(strings.ToLower(domain), ".")
	if zone == "" {
		labels := strings.Split(domain, ".")
		if len(labels) <= 2 {
			return "@", domain
		}
		zone = strings.Join(labels[len(labels)-2:], ".")
	}
	zone = strings.TrimSuffix(strings.ToLower(zone), ".")
	if domain == zone {
		return "@", zone
	}
	return strings.TrimSuffix(domain, "."+zone), zone
}

// ---- Address detection ----

var reIPToken = regexp.MustCompile(`[0-9a-fA-F:.]{7,45}`)

// firstIP finds the first address of the wanted family in an echo service's answer (plain text or HTML)
func firstIP(body string, v6 bool) net.IP {
	for _, tok := range reIPToken.FindAllString(body, -1) {
		if ip := net.ParseIP(tok); ip != nil && (ip.To4() == nil) == v6 && ip.IsGlobalUnicast() {
			return ip
		}
	}
	return nil
}

func ddnsDetect(s config.DDNSService, cl *http.Client) (net.IP, error) {
	if s.IPSource == "interface" {
		name := s.Interface
		if name == "" || name == "auto" {
			name, _ = netutil.DetectUplink()
		}
		in, err := net.InterfaceByName(name)
		if err != nil {
			return nil, fmt.Errorf("interface %q: %v", name, err)
		}
		addrs, _ := in.Addrs()
		for _, a := range addrs {
			if n, ok := a.(*net.IPNet); ok && (n.IP.To4() == nil) == s.IPv6 && n.IP.IsGlobalUnicast() && !n.IP.IsPrivate() {
				return n.IP, nil
			}
		}
		return nil, fmt.Errorf("interface %q has no public address", name)
	}
	urls := ipEcho4
	if s.IPv6 {
		urls = ipEcho6
	}
	if s.IPURL != "" {
		urls = []string{s.IPURL}
	}
	var errs []string
	for _, u := range urls {
		resp, err := cl.Get(u)
		if err != nil {
			errs = append(errs, err.Error())
			continue
		}
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		resp.Body.Close()
		if ip := firstIP(string(b), s.IPv6); ip != nil {
			return ip, nil
		}
		errs = append(errs, u+": no address in the answer")
	}
	return nil, fmt.Errorf("%s", strings.Join(errs, "; "))
}

// ---- Providers ----
// Each returns whether the record was changed; an up-to-date record is left alone.

func readJSON(resp *http.Response, v interface{}) error {
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}
	if err := json.Unmarshal(b, v); err != nil {
		return fmt.Errorf("HTTP %d: %s", resp.StatusCode, sys.Truncate(strings.TrimSpace(string(b)), 200))
	}
	return nil
}

type cfResp struct {
	Success bool `json:"success"`
	Errors  []struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"errors"`
	Result json.RawMessage `json:"result"`
}

func (r *cfResp) err() error {
	if r.Success {
		return nil
	}
	var m []string
	for _, e := range r.Errors {
		m = append(m, fmt.Sprintf("%d %s", e.Code, e.Message))
	}
	return fmt.Errorf("cloudflare: %s", strings.Join(m, "; "))
}

func cfCall(cl *http.Client, token, method, path string, body interface{}, out interface{}) error {
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, cfAPI+path, rd)
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := cl.Do(req)
	if err != nil {
		return err
	}
	var r cfResp
	if err := readJSON(resp, &r); err != nil {
		return err
	}
	if err := r.err(); err != nil {
		return err
	}
	if out != nil {
		return json.Unmarshal(r.Result, out)
	}
	return nil
}

// cfZone finds the zone id: the configured zone, or the longest suffix of the host name that is a zone in the account
func cfZone(cl *http.Client, s config.DDNSService) (string, error) {
	cands := []string{}
	if s.Zone != "" {
		cands = append(cands, s.Zone)
	} else {
		labels := strings.Split(strings.TrimSuffix(s.Domain, "."), ".")
		for i := 0; i+2 <= len(labels); i++ {
			cands = append(cands, strings.Join(labels[i:], "."))
		}
	}
	for _, z := range cands {
		var zones []struct {
			ID string `json:"id"`
		}
		if err := cfCall(cl, s.Password, "GET", "/zones?name="+url.QueryEscape(z), nil, &zones); err != nil {
			return "", err
		}
		if len(zones) > 0 {
			return zones[0].ID, nil
		}
	}
	return "", fmt.Errorf("cloudflare: no zone for %s in this account", s.Domain)
}

func ddnsCloudflare(cl *http.Client, s config.DDNSService, ip string) (bool, error) {
	zid, err := cfZone(cl, s)
	if err != nil {
		return false, err
	}
	var recs []struct {
		ID      string `json:"id"`
		Content string `json:"content"`
	}
	q := fmt.Sprintf("/zones/%s/dns_records?type=%s&name=%s", zid, ddnsRtype(s), url.QueryEscape(s.Domain))
	if err := cfCall(cl, s.Password, "GET", q, nil, &recs); err != nil {
		return false, err
	}
	if len(recs) == 0 {
		return true, cfCall(cl, s.Password, "POST", "/zones/"+zid+"/dns_records",
			map[string]interface{}{"type": ddnsRtype(s), "name": s.Domain, "content": ip, "ttl": 1, "proxied": false}, nil)
	}
	if recs[0].Content == ip {
		return false, nil
	}
	return true, cfCall(cl, s.Password, "PATCH", "/zones/"+zid+"/dns_records/"+recs[0].ID, map[string]string{"content": ip}, nil)
}

// aliEscape is the percent-encoding of Alibaba Cloud signature v1 (RFC 3986: only A-Z a-z 0-9 - _ . ~ stay)
func aliEscape(s string) string {
	return strings.NewReplacer("+", "%20", "*", "%2A", "%7E", "~").Replace(url.QueryEscape(s))
}

// aliSign signs an Alibaba Cloud RPC request (signature version 1.0, HMAC-SHA1)
func aliSign(params map[string]string, secret string) string {
	keys := make([]string, 0, len(params))
	for k := range params {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var q []string
	for _, k := range keys {
		q = append(q, aliEscape(k)+"="+aliEscape(params[k]))
	}
	sts := "GET&%2F&" + aliEscape(strings.Join(q, "&"))
	m := hmac.New(sha1.New, []byte(secret+"&"))
	m.Write([]byte(sts))
	return base64.StdEncoding.EncodeToString(m.Sum(nil))
}

func aliCall(cl *http.Client, s config.DDNSService, action string, args map[string]string, out interface{}) error {
	p := map[string]string{
		"Format": "JSON", "Version": "2015-01-09", "AccessKeyId": s.Username, "SignatureMethod": "HMAC-SHA1",
		"Timestamp": time.Now().UTC().Format("2006-01-02T15:04:05Z"), "SignatureVersion": "1.0",
		"SignatureNonce": sys.NewUUID(), "Action": action,
	}
	for k, v := range args {
		p[k] = v
	}
	p["Signature"] = aliSign(p, s.Password)
	v := url.Values{}
	for k, val := range p {
		v.Set(k, val)
	}
	resp, err := cl.Get(aliAPI + "?" + v.Encode())
	if err != nil {
		return err
	}
	var raw map[string]json.RawMessage
	status := resp.StatusCode
	if err := readJSON(resp, &raw); err != nil {
		return err
	}
	if status != 200 {
		var e struct{ Code, Message string }
		b, _ := json.Marshal(raw)
		json.Unmarshal(b, &e)
		return fmt.Errorf("aliyun: %s %s", e.Code, e.Message)
	}
	if out != nil {
		b, _ := json.Marshal(raw)
		return json.Unmarshal(b, out)
	}
	return nil
}

func ddnsAliyun(cl *http.Client, s config.DDNSService, ip string) (bool, error) {
	rr, zone := splitDomain(s.Domain, s.Zone)
	var got struct {
		DomainRecords struct {
			Record []struct {
				RecordId, Value, RR string
			}
		}
	}
	if err := aliCall(cl, s, "DescribeSubDomainRecords", map[string]string{"SubDomain": rr + "." + zone, "Type": ddnsRtype(s), "DomainName": zone}, &got); err != nil {
		return false, err
	}
	if rr == "@" {
		got.DomainRecords.Record = filterRR(got.DomainRecords.Record)
	}
	if len(got.DomainRecords.Record) == 0 {
		return true, aliCall(cl, s, "AddDomainRecord", map[string]string{"DomainName": zone, "RR": rr, "Type": ddnsRtype(s), "Value": ip}, nil)
	}
	r := got.DomainRecords.Record[0]
	if r.Value == ip {
		return false, nil
	}
	return true, aliCall(cl, s, "UpdateDomainRecord", map[string]string{"RecordId": r.RecordId, "RR": rr, "Type": ddnsRtype(s), "Value": ip}, nil)
}

// filterRR keeps apex records when the zone itself is updated ("@.example.com" is how the API addresses the apex)
func filterRR(rs []struct{ RecordId, Value, RR string }) []struct{ RecordId, Value, RR string } {
	out := rs[:0]
	for _, r := range rs {
		if r.RR == "@" {
			out = append(out, r)
		}
	}
	return out
}

func hmacSHA256(key []byte, msg string) []byte {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(msg))
	return m.Sum(nil)
}

func sha256hex(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

// tc3Auth builds the Authorization header of Tencent Cloud API 3.0 (TC3-HMAC-SHA256) for a JSON POST to /
func tc3Auth(secretID, secretKey, host, service, action, payload string, ts int64) string {
	date := time.Unix(ts, 0).UTC().Format("2006-01-02")
	canonical := "POST\n/\n\ncontent-type:application/json; charset=utf-8\nhost:" + host + "\nx-tc-action:" + strings.ToLower(action) +
		"\n\ncontent-type;host;x-tc-action\n" + sha256hex(payload)
	scope := date + "/" + service + "/tc3_request"
	sts := fmt.Sprintf("TC3-HMAC-SHA256\n%d\n%s\n%s", ts, scope, sha256hex(canonical))
	k := hmacSHA256([]byte("TC3"+secretKey), date)
	k = hmacSHA256(k, service)
	k = hmacSHA256(k, "tc3_request")
	sig := hex.EncodeToString(hmacSHA256(k, sts))
	return "TC3-HMAC-SHA256 Credential=" + secretID + "/" + scope + ", SignedHeaders=content-type;host;x-tc-action, Signature=" + sig
}

func tcCall(cl *http.Client, s config.DDNSService, action string, args map[string]interface{}, out interface{}) error {
	b, _ := json.Marshal(args)
	u, _ := url.Parse(tcAPI)
	ts := time.Now().Unix()
	req, _ := http.NewRequest("POST", tcAPI+"/", bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	req.Header.Set("X-TC-Action", action)
	req.Header.Set("X-TC-Version", "2021-03-23")
	req.Header.Set("X-TC-Timestamp", fmt.Sprint(ts))
	req.Header.Set("Authorization", tc3Auth(s.Username, s.Password, u.Host, "dnspod", action, string(b), ts))
	resp, err := cl.Do(req)
	if err != nil {
		return err
	}
	var r struct {
		Response json.RawMessage
	}
	if err := readJSON(resp, &r); err != nil {
		return err
	}
	var e struct {
		Error *struct{ Code, Message string }
	}
	json.Unmarshal(r.Response, &e)
	if e.Error != nil {
		return &tcErr{e.Error.Code, e.Error.Message}
	}
	if out != nil {
		return json.Unmarshal(r.Response, out)
	}
	return nil
}

type tcErr struct{ Code, Message string }

func (e *tcErr) Error() string { return "dnspod: " + e.Code + " " + e.Message }

func ddnsDNSPod(cl *http.Client, s config.DDNSService, ip string) (bool, error) {
	rr, zone := splitDomain(s.Domain, s.Zone)
	var got struct {
		RecordList []struct {
			RecordId uint64
			Value    string
			Line     string
		}
	}
	err := tcCall(cl, s, "DescribeRecordList", map[string]interface{}{"Domain": zone, "Subdomain": rr, "RecordType": ddnsRtype(s)}, &got)
	if te, ok := err.(*tcErr); ok && te.Code == "ResourceNotFound.NoDataOfRecord" {
		err = nil
	}
	if err != nil {
		return false, err
	}
	if len(got.RecordList) == 0 {
		return true, tcCall(cl, s, "CreateRecord", map[string]interface{}{"Domain": zone, "SubDomain": rr, "RecordType": ddnsRtype(s), "RecordLine": dnspodDefaultLine, "Value": ip}, nil)
	}
	r := got.RecordList[0]
	if r.Value == ip {
		return false, nil
	}
	line := r.Line
	if line == "" {
		line = dnspodDefaultLine
	}
	return true, tcCall(cl, s, "ModifyRecord", map[string]interface{}{"Domain": zone, "SubDomain": rr, "RecordType": ddnsRtype(s), "RecordLine": line, "Value": ip, "RecordId": r.RecordId}, nil)
}

func ddnsDuck(cl *http.Client, s config.DDNSService, ip string) (bool, error) {
	name := strings.TrimSuffix(strings.TrimSuffix(s.Domain, "."), ".duckdns.org")
	v := url.Values{"domains": {name}, "token": {s.Password}}
	if s.IPv6 {
		v.Set("ipv6", ip)
	} else {
		v.Set("ip", ip)
	}
	resp, err := cl.Get(duckAPI + "?" + v.Encode())
	if err != nil {
		return false, err
	}
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	resp.Body.Close()
	if strings.TrimSpace(string(b)) != "OK" {
		return false, fmt.Errorf("duckdns: %s", strings.TrimSpace(string(b)))
	}
	return true, nil
}

// dyndns2 error answers (No-IP, Dynu, … and most "update URL" services)
var reDyndnsErr = regexp.MustCompile(`(?i)^\s*(badauth|nohost|notfqdn|abuse|badagent|!donator|911|dnserr|KO)\b`)

// ddnsCustom calls an update URL with ddns-scripts' placeholders [USERNAME] [PASSWORD] [DOMAIN] [IP]
func ddnsCustom(cl *http.Client, s config.DDNSService, ip string) (bool, error) {
	u := strings.NewReplacer("[USERNAME]", url.QueryEscape(s.Username), "[PASSWORD]", url.QueryEscape(s.Password),
		"[DOMAIN]", url.QueryEscape(s.Domain), "[IP]", url.QueryEscape(ip)).Replace(s.UpdateURL)
	resp, err := cl.Get(u)
	if err != nil {
		return false, fmt.Errorf("%s", strings.ReplaceAll(err.Error(), s.Password, "***"))
	}
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	resp.Body.Close()
	body := strings.TrimSpace(string(b))
	if resp.StatusCode/100 != 2 || reDyndnsErr.MatchString(body) {
		return false, fmt.Errorf("HTTP %d: %s", resp.StatusCode, sys.Truncate(body, 200))
	}
	return true, nil
}

var ddnsProviders = map[string]func(*http.Client, config.DDNSService, string) (bool, error){
	"cloudflare": ddnsCloudflare, "aliyun": ddnsAliyun, "dnspod": ddnsDNSPod, "duckdns": ddnsDuck, "custom": ddnsCustom,
}

// ---- Scheduling ----

func ddnsStatusOf(id string) *DDNSStatus {
	if ddns.status == nil {
		ddns.status = map[string]*DDNSStatus{}
		if b, err := os.ReadFile(ddnsStatusPath()); err == nil {
			json.Unmarshal(b, &ddns.status)
		}
	}
	st := ddns.status[id]
	if st == nil {
		st = &DDNSStatus{Log: []string{}}
		ddns.status[id] = st
	}
	return st
}

func (st *DDNSStatus) logf(format string, a ...interface{}) {
	line := time.Now().Format("2006-01-02 15:04:05 ") + fmt.Sprintf(format, a...)
	st.Log = append(st.Log, line)
	if len(st.Log) > 50 {
		st.Log = st.Log[len(st.Log)-50:]
	}
}

// ddnsRun checks one service now: detect the address, push it when it changed or the forced interval passed
func ddnsRun(s config.DDNSService, force bool) *DDNSStatus {
	cl := netutil.HTTPClientMaybeProxy(s.ViaProxy)
	cl.Timeout = 20 * time.Second
	now := time.Now()
	ddns.Lock()
	st := ddnsStatusOf(s.ID)
	prevIP, lastUpdate := st.IP, st.LastUpdate
	ddns.Unlock()

	ip, err := ddnsDetect(s, cl)
	changed := false
	if err == nil {
		due := force || ip.String() != prevIP || (s.ForceInterval > 0 && now.Unix()-lastUpdate >= int64(s.ForceInterval)*3600)
		if due {
			changed, err = ddnsProviders[s.Provider](cl, s, ip.String())
		}
	}

	ddns.Lock()
	defer ddns.Unlock()
	st.LastCheck = now.Unix()
	if err != nil {
		st.Error = err.Error()
		st.NextCheck = now.Add(time.Minute).Unix() // retry soon, like ddns-scripts' retry_interval
		st.logf("error: %v", err)
		log.Printf("ddns %s: %v", s.Name, err)
	} else {
		st.Error = ""
		st.NextCheck = now.Add(time.Duration(s.CheckInterval) * time.Minute).Unix()
		if ip.String() != prevIP || changed {
			st.LastUpdate = now.Unix()
			if changed {
				st.logf("updated %s %s → %s", s.Domain, ddnsRtype(s), ip)
			} else {
				st.logf("%s already points at %s", s.Domain, ip)
			}
		}
		st.IP = ip.String()
	}
	b, _ := json.Marshal(ddns.status)
	sys.WriteAtomic(ddnsStatusPath(), b, 0600)
	cp := *st
	return &cp
}

// DDNSWatch runs due checks; services are independent, one slow provider does not hold up the others
func DDNSWatch() {
	running := map[string]bool{}
	var mu sync.Mutex
	for range time.Tick(30 * time.Second) {
		for _, s := range config.Get().DDNS {
			if !s.Enabled {
				continue
			}
			ddns.Lock()
			due := time.Now().Unix() >= ddnsStatusOf(s.ID).NextCheck
			ddns.Unlock()
			mu.Lock()
			if due && !running[s.ID] {
				running[s.ID] = true
				go func(s config.DDNSService) {
					ddnsRun(s, false)
					mu.Lock()
					delete(running, s.ID)
					mu.Unlock()
				}(s)
			}
			mu.Unlock()
		}
	}
}

// ---- Validation & HTTP ----

var (
	reHostname = regexp.MustCompile(`^(?i)([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z0-9-]{2,63}\.?$`)
	reDuckName = regexp.MustCompile(`^[a-z0-9-]+$`)
)

func ValidateDDNS(list []config.DDNSService) error {
	seen := map[string]bool{}
	for _, s := range list {
		if !firewall.ReFwName.MatchString(s.Name) || seen[s.ID] {
			return fmt.Errorf("service %q", s.Name)
		}
		seen[s.ID] = true
		if ddnsProviders[s.Provider] == nil {
			return fmt.Errorf("service %q: provider %q", s.Name, s.Provider)
		}
		if !reHostname.MatchString(s.Domain) && !(s.Provider == "duckdns" && reDuckName.MatchString(s.Domain)) {
			return fmt.Errorf("service %q: domain %q", s.Name, s.Domain)
		}
		if s.Zone != "" && !reHostname.MatchString(s.Zone) {
			return fmt.Errorf("service %q: zone %q", s.Name, s.Zone)
		}
		if s.Zone != "" && s.Domain != s.Zone && !strings.HasSuffix(strings.ToLower(s.Domain), "."+strings.ToLower(s.Zone)) {
			return fmt.Errorf("service %q: %q is not inside %q", s.Name, s.Domain, s.Zone)
		}
		switch s.Provider {
		case "aliyun", "dnspod":
			if s.Username == "" || s.Password == "" {
				return fmt.Errorf("service %q: key id and secret are required", s.Name)
			}
		case "cloudflare", "duckdns":
			if s.Password == "" {
				return fmt.Errorf("service %q: token is required", s.Name)
			}
		case "custom":
			if u, err := url.Parse(s.UpdateURL); err != nil || (u.Scheme != "http" && u.Scheme != "https") {
				return fmt.Errorf("service %q: update URL", s.Name)
			}
		}
		if s.IPSource != "web" && s.IPSource != "interface" {
			return fmt.Errorf("service %q: address source", s.Name)
		}
		if s.IPURL != "" {
			if u, err := url.Parse(s.IPURL); err != nil || (u.Scheme != "http" && u.Scheme != "https") {
				return fmt.Errorf("service %q: address URL", s.Name)
			}
		}
		if s.CheckInterval < 1 || s.CheckInterval > 1440 || s.ForceInterval < 0 || s.ForceInterval > 720 {
			return fmt.Errorf("service %q: intervals", s.Name)
		}
	}
	return nil
}

func HDDNS(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost {
		var in []config.DDNSService
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			httpx.FailCode(w, 400, "bad_request", err.Error())
			return
		}
		for i := range in {
			if in[i].ID == "" {
				in[i].ID = fmt.Sprintf("%s%d", sys.NewID("d"), i)
			}
		}
		if err := ValidateDDNS(in); err != nil {
			httpx.FailErr(w, 400, "bad_request", err)
			return
		}
		c := config.Get()
		c.DDNS = in
		if err := config.Save(c); err != nil {
			httpx.FailCode(w, 500, "save_failed", err.Error())
			return
		}
		ddns.Lock()
		for _, s := range in {
			ddnsStatusOf(s.ID).NextCheck = 0 // check edited services right away
		}
		ddns.Unlock()
		httpx.Result(w, "saved_applied", nil)
		return
	}
	ddns.Lock()
	st := map[string]DDNSStatus{}
	for _, s := range config.Get().DDNS {
		st[s.ID] = *ddnsStatusOf(s.ID)
	}
	ddns.Unlock()
	httpx.OK(w, map[string]interface{}{"services": config.Get().DDNS, "status": st})
}

// HDDNSUpdate forces one service to update now and returns its new status
func HDDNSUpdate(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ID string `json:"id"`
	}
	json.NewDecoder(r.Body).Decode(&in)
	for _, s := range config.Get().DDNS {
		if s.ID == in.ID {
			httpx.OK(w, ddnsRun(s, true))
			return
		}
	}
	httpx.FailCode(w, 404, "bad_request", "no such service")
}
