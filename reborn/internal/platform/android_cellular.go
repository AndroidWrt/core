// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).

package platform

import (
	"encoding/json"
	"fmt"
	"log"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/AndroidWrt/core/reborn/internal/config"
	"github.com/AndroidWrt/core/reborn/internal/sys"
)

var simCache struct {
	sync.Mutex
	at   time.Time
	info *config.SIMInfo
	err  error
}

// CachedSIMs returns the SIM list no older than maxAge (0 = always ask); every helper call starts a Java VM
func CachedSIMs(maxAge time.Duration) (*config.SIMInfo, error) {
	simCache.Lock()
	defer simCache.Unlock()
	if maxAge > 0 && !simCache.at.IsZero() && time.Since(simCache.at) < maxAge {
		return simCache.info, simCache.err
	}
	simCache.info, simCache.err = Current.SIMs()
	simCache.at = time.Now()
	return simCache.info, simCache.err
}

func DropSIMCache() {
	simCache.Lock()
	simCache.at = time.Time{}
	simCache.Unlock()
}

// ---- AndroidRoot: SIMs and switches through the helper ----

func (p *AndroidRoot) SIMs() (*config.SIMInfo, error) {
	res, err := RunHelper(p.apk(), nil, "sim-list")
	if err != nil {
		return nil, err
	}
	var s config.SIMInfo
	if err := json.Unmarshal(res, &s); err != nil {
		return nil, sys.Cerr("agent_failed", err.Error())
	}
	if s.SIMs == nil {
		s.SIMs = []config.SIMCard{}
	}
	return &s, nil
}

func (p *AndroidRoot) SetDataSIM(subID int) error {
	return p.helperSet("sim-set-data", map[string]int{"subId": subID})
}

func (p *AndroidRoot) SetMobileData(subID int, on bool) error {
	return p.helperSet("data-set", map[string]interface{}{"subId": subID, "enabled": on})
}

func (p *AndroidRoot) SetDataRoaming(subID int, on bool) error {
	return p.helperSet("roaming-set", map[string]interface{}{"subId": subID, "enabled": on})
}

// Notify shows a data plan alert on the device through the Lite app (AlertReceiver); best effort
func (p *AndroidRoot) Notify(kind, sim string, used, limit int64) {
	if !p.Agent().Installed {
		return
	}
	if out, err := sys.Run("/system/bin/am", "broadcast", "-n", AlertComponent, "--es", "kind", kind, "--es", "sim", sim,
		"--el", "used", strconv.FormatInt(used, 10), "--el", "limit", strconv.FormatInt(limit, 10)); err != nil {
		log.Printf("cellular: notification failed: %v %s", err, out)
	}
}

// ---- AndroidRoot: APNs through the content tool ----

const carriersURI = "content://telephony/carriers"

// apnCols is the projection read from the carriers table, in the order ParseContentRows expects
var apnCols = []string{"_id", "name", "apn", "user", "password", "authtype", "type", "protocol", "roaming_protocol",
	"proxy", "port", "mmsc", "mmsproxy", "mmsport", "server", "mvno_type", "mvno_match_data"}

var reNumeric = regexp.MustCompile(`^\d{5,6}$`)

// Content runs Android's content tool; it reports bad arguments on stdout with exit status 0
func Content(args ...string) (string, error) {
	out, err := sys.Run("/system/bin/content", args...)
	if err == nil && (strings.Contains(out, "[ERROR]") || strings.HasPrefix(out, "usage:") || strings.HasPrefix(out, "Error")) {
		err = fmt.Errorf("%s", sys.FirstLine(out))
	}
	if err != nil {
		return out, sys.Cerr("apply_failed", strings.TrimSpace(err.Error()+" "+sys.FirstLine(out)))
	}
	return out, nil
}

// ParseContentRows reads `content query` output for a known projection: "Row: 0 _id=1, name=a, b, apn=x".
// A value ends where ", <next column>=" begins, so commas inside values survive. NULL reads as "".
func ParseContentRows(out string, cols []string) []map[string]string {
	var rows []map[string]string
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimRight(line, "\r")
		if !strings.HasPrefix(line, "Row: ") {
			continue
		}
		sp := strings.IndexByte(line[5:], ' ')
		if sp < 0 {
			continue
		}
		rest := line[5+sp+1:]
		row := map[string]string{}
		for i, col := range cols {
			if !strings.HasPrefix(rest, col+"=") {
				row = nil
				break
			}
			rest = rest[len(col)+1:]
			v := rest
			if i+1 < len(cols) {
				end := strings.Index(rest, ", "+cols[i+1]+"=")
				if end < 0 {
					row = nil
					break
				}
				v, rest = rest[:end], rest[end+2:]
			}
			if v == "NULL" {
				v = ""
			}
			row[col] = v
		}
		if row != nil {
			rows = append(rows, row)
		}
	}
	return rows
}

// BindValue escapes a string for --bind name:s:value (the tool splits on unescaped colons)
func BindValue(v string) string { return strings.ReplaceAll(v, ":", `\:`) }

func apnFromRow(r map[string]string) config.APN {
	id, _ := strconv.ParseInt(r["_id"], 10, 64)
	auth, err := strconv.Atoi(r["authtype"])
	if err != nil {
		auth = -1
	}
	return config.APN{ID: id, Name: r["name"], APN: r["apn"], User: r["user"], Password: r["password"], AuthType: auth,
		Type: r["type"], Protocol: r["protocol"], RoamingProtocol: r["roaming_protocol"], Proxy: r["proxy"], Port: r["port"],
		MMSC: r["mmsc"], MMSProxy: r["mmsproxy"], MMSPort: r["mmsport"], Server: r["server"], MVNOType: r["mvno_type"],
		MVNOMatch: r["mvno_match_data"]}
}

func APNBinds(a *config.APN) []string {
	fields := [][2]string{{"name", a.Name}, {"apn", a.APN}, {"user", a.User}, {"password", a.Password}, {"type", a.Type},
		{"protocol", a.Protocol}, {"roaming_protocol", a.RoamingProtocol}, {"proxy", a.Proxy}, {"port", a.Port},
		{"mmsc", a.MMSC}, {"mmsproxy", a.MMSProxy}, {"mmsport", a.MMSPort}, {"server", a.Server},
		{"mvno_type", a.MVNOType}, {"mvno_match_data", a.MVNOMatch}}
	var args []string
	for _, f := range fields {
		args = append(args, "--bind", f[0]+":s:"+BindValue(f[1]))
	}
	return append(args, "--bind", fmt.Sprintf("authtype:i:%d", a.AuthType), "--bind", "edited:i:1") // USER_EDITED
}

// simNumeric is the mcc+mnc of an active SIM, which selects its APNs
func (p *AndroidRoot) simNumeric(subID int) (string, error) {
	s, err := CachedSIMs(10 * time.Second) // one APN action asks several times
	if err != nil {
		return "", err
	}
	for _, c := range s.SIMs {
		if c.SubID == subID && c.SubID >= 0 {
			if !reNumeric.MatchString(c.Numeric) {
				return "", sys.Cerr("sim_not_ready", c.State)
			}
			return c.Numeric, nil
		}
	}
	return "", sys.Cerr("bad_request", "no SIM with this subscription")
}

func (p *AndroidRoot) APNs(subID int) (*config.APNList, error) {
	num, err := p.simNumeric(subID)
	if err != nil {
		return nil, err
	}
	proj := strings.Join(apnCols, ":")
	// Settings hides user_visible=0 rows (carrier-internal APNs); the column exists from Android 9
	out, err := Content("query", "--uri", carriersURI, "--projection", proj,
		"--where", "numeric='"+num+"' AND (user_visible IS NULL OR user_visible!=0)", "--sort", "name ASC")
	if err != nil {
		if out, err = Content("query", "--uri", carriersURI, "--projection", proj, "--where", "numeric='"+num+"'", "--sort", "name ASC"); err != nil {
			return nil, err
		}
	}
	l := &config.APNList{Numeric: num, Preferred: -1, APNs: []config.APN{}}
	for _, r := range ParseContentRows(out, apnCols) {
		l.APNs = append(l.APNs, apnFromRow(r))
	}
	if out, err := Content("query", "--uri", fmt.Sprintf("%s/preferapn/subId/%d", carriersURI, subID), "--projection", "_id"); err == nil {
		if rows := ParseContentRows(out, []string{"_id"}); len(rows) > 0 {
			l.Preferred, _ = strconv.ParseInt(rows[0]["_id"], 10, 64)
		}
	}
	return l, nil
}

// ownAPN checks that an APN id belongs to this SIM's list, so a request cannot touch another operator's rows
func (p *AndroidRoot) ownAPN(subID int, id int64) (*config.APNList, error) {
	l, err := p.APNs(subID)
	if err != nil {
		return nil, err
	}
	for _, a := range l.APNs {
		if a.ID == id {
			return l, nil
		}
	}
	return nil, sys.Cerr("bad_request", "unknown APN")
}

func (p *AndroidRoot) SaveAPN(subID int, a *config.APN) (int64, error) {
	num, err := p.simNumeric(subID)
	if err != nil {
		return 0, err
	}
	if a.ID > 0 {
		if _, err := p.ownAPN(subID, a.ID); err != nil {
			return 0, err
		}
		_, err := Content(append([]string{"update", "--uri", fmt.Sprintf("%s/%d", carriersURI, a.ID)}, APNBinds(a)...)...)
		return a.ID, err
	}
	args := append([]string{"insert", "--uri", carriersURI, "--bind", "numeric:s:" + num, "--bind", "mcc:s:" + num[:3],
		"--bind", "mnc:s:" + num[3:], "--bind", "carrier_enabled:i:1"}, APNBinds(a)...)
	if _, err := Content(args...); err != nil {
		return 0, err
	}
	// insert prints no id: the newest row of this operator is the one just added
	out, err := Content("query", "--uri", carriersURI, "--projection", "_id", "--where", "numeric='"+num+"'", "--sort", "_id DESC")
	if err != nil {
		return 0, err
	}
	rows := ParseContentRows(out, []string{"_id"})
	if len(rows) == 0 {
		return 0, sys.Cerr("apply_failed", "inserted APN not found")
	}
	id, _ := strconv.ParseInt(rows[0]["_id"], 10, 64)
	return id, nil
}

func (p *AndroidRoot) DeleteAPN(subID int, id int64) error {
	if _, err := p.ownAPN(subID, id); err != nil {
		return err
	}
	_, err := Content("delete", "--uri", fmt.Sprintf("%s/%d", carriersURI, id))
	return err
}

func (p *AndroidRoot) PreferAPN(subID int, id int64) error {
	if _, err := p.ownAPN(subID, id); err != nil {
		return err
	}
	_, err := Content("update", "--uri", fmt.Sprintf("%s/preferapn/subId/%d", carriersURI, subID), "--bind", fmt.Sprintf("apn_id:l:%d", id))
	return err
}

// ResetAPNs restores the carrier's APNs of this SIM and drops the user's, like "Reset to default" in Settings
func (p *AndroidRoot) ResetAPNs(subID int) error {
	if _, err := p.simNumeric(subID); err != nil {
		return err
	}
	_, err := Content("delete", "--uri", fmt.Sprintf("%s/restore/subId/%d", carriersURI, subID))
	return err
}
