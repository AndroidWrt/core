// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).

package httpx

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/AndroidWrt/core/reborn/internal/sys"
)

func WriteJSON(w http.ResponseWriter, code int, v interface{}) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

func OK(w http.ResponseWriter, v interface{}) { WriteJSON(w, 200, v) }

// FailCode returns {error: code, detail}
func FailCode(w http.ResponseWriter, status int, code, detail string) {
	WriteJSON(w, status, map[string]string{"error": code, "detail": detail})
}

// FailErr reuses err's code if it has one, otherwise uses the fallback code, with err's text as detail
func FailErr(w http.ResponseWriter, status int, fallback string, err error) {
	var ce *sys.CodedErr
	if errors.As(err, &ce) {
		FailCode(w, status, ce.Code, ce.Detail)
		return
	}
	FailCode(w, status, fallback, err.Error())
}

// Result returns {result: code, params}
func Result(w http.ResponseWriter, code string, params map[string]interface{}) {
	if params == nil {
		params = map[string]interface{}{}
	}
	OK(w, map[string]interface{}{"result": code, "params": params})
}

func ReadJSON(resp *http.Response, v interface{}) error {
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
