// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).

package platform

import (
	"encoding/base64"
	"encoding/json"
	"strconv"
	"strings"

	"github.com/AndroidWrt/core/reborn/internal/sys"
)

// SMSCapable reports the build's config_sms_capable (the helper's sms-state)
func (p *AndroidRoot) SMSCapable() (bool, error) {
	res, err := RunHelper(p.apk(), nil, "sms-state")
	if err != nil {
		return false, err
	}
	var s struct {
		Capable bool `json:"capable"`
	}
	if err := json.Unmarshal(res, &s); err != nil {
		return false, sys.Cerr("agent_failed", err.Error())
	}
	return s.Capable, nil
}

func (p *AndroidRoot) AllowSMS(allow bool) error {
	return p.helperSet("sms-allow", map[string]bool{"allow": allow})
}

func (p *AndroidRoot) InjectSMS(body string, subID int) error {
	return p.helperSet("sms-inject", map[string]interface{}{"body": body, "subId": subID})
}

// SendSMS hands a message to the app (SmsSender); its results arrive in the spool
func (p *AndroidRoot) SendSMS(id, number, body string, subID int) error {
	out, err := sys.Run("/system/bin/am", "broadcast", "--include-stopped-packages", "-n", SmsSenderComponent,
		"-a", LitePkg+".SMS_SEND", "--es", "id", id, "--es", "to", number,
		"--es", "body64", base64.StdEncoding.EncodeToString([]byte(body)), "--ei", "subId", strconv.Itoa(subID))
	if err != nil || !strings.Contains(out, "Broadcast completed") {
		return sys.Cerr("agent_failed", strings.TrimSpace(sys.FirstLine(out)))
	}
	return nil
}
