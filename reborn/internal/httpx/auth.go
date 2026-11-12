// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).

package httpx

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/AndroidWrt/core/reborn/internal/config"
	"github.com/AndroidWrt/core/reborn/internal/sys"
)

var (
	sessMu   sync.Mutex
	sessions = map[string]time.Time{} // token -> expiry time
)

const sessionTTL = 7 * 24 * time.Hour

// Sessions are persisted to disk: logged-in browsers stay logged in after rebornd restarts (upgrade, redeploy)
func sessionsFile() string { return filepath.Join(sys.RunDir, "sessions.json") }

func LoadSessions() {
	b, err := os.ReadFile(sessionsFile())
	if err != nil {
		return
	}
	m := map[string]time.Time{}
	if json.Unmarshal(b, &m) != nil {
		return
	}
	now := time.Now()
	sessMu.Lock()
	for k, v := range m {
		if v.After(now) {
			sessions[k] = v
		}
	}
	sessMu.Unlock()
}

func ClearSessions() {
	sessMu.Lock()
	sessions = map[string]time.Time{}
	saveSessionsLocked()
	sessMu.Unlock()
}

// saveSessionsLocked must be called with sessMu held
func saveSessionsLocked() {
	if b, err := json.Marshal(sessions); err == nil {
		os.WriteFile(sessionsFile(), b, 0600)
	}
}

func newSession() string {
	tok := sys.RandHex(24)
	sessMu.Lock()
	sessions[tok] = time.Now().Add(sessionTTL)
	saveSessionsLocked()
	sessMu.Unlock()
	return tok
}

func validSession(tok string) bool {
	if tok == "" {
		return false
	}
	sessMu.Lock()
	defer sessMu.Unlock()
	exp, ok := sessions[tok]
	if !ok {
		return false
	}
	if time.Now().After(exp) {
		delete(sessions, tok)
		return false
	}
	return true
}

func dropSession(tok string) {
	sessMu.Lock()
	delete(sessions, tok)
	saveSessionsLocked()
	sessMu.Unlock()
}

func tokenFromReq(r *http.Request) string {
	h := r.Header.Get("Authorization")
	if strings.HasPrefix(h, "Bearer ") {
		return strings.TrimPrefix(h, "Bearer ")
	}
	if c, err := r.Cookie("awrt_token"); err == nil {
		return c.Value
	}
	return ""
}

// Middleware protects /api/* (except login, session check and GET /api/ui)
func Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		if p == "/api/login" || p == "/api/auth/check" || (p == "/api/ui" && r.Method == http.MethodGet) {
			next.ServeHTTP(w, r)
			return
		}
		if strings.HasPrefix(p, "/api/") {
			if !validSession(tokenFromReq(r)) {
				FailCode(w, 401, "unauthorized", "")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func HLogin(w http.ResponseWriter, r *http.Request) {
	var in struct {
		User string `json:"user"`
		Pass string `json:"pass"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		FailCode(w, 400, "bad_request", "")
		return
	}
	c := config.Get()
	if !c.Auth.CheckPass(in.User, in.Pass) {
		FailCode(w, 401, "bad_credentials", "")
		return
	}
	tok := newSession()
	http.SetCookie(w, &http.Cookie{Name: "awrt_token", Value: tok, Path: "/", MaxAge: int(sessionTTL.Seconds())})
	OK(w, map[string]string{"token": tok, "user": c.Auth.Username})
}

func HLogout(w http.ResponseWriter, r *http.Request) {
	dropSession(tokenFromReq(r))
	OK(w, map[string]string{"status": "ok"})
}

func HAuthCheck(w http.ResponseWriter, r *http.Request) {
	OK(w, map[string]bool{"authed": validSession(tokenFromReq(r))})
}

// HPassword changes the username/password
func HPassword(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Username string `json:"username"`
		OldPass  string `json:"oldPass"`
		NewPass  string `json:"newPass"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		FailCode(w, 400, "bad_request", "")
		return
	}
	c := config.Get()
	if !c.Auth.CheckPass(c.Auth.Username, in.OldPass) {
		FailCode(w, 403, "wrong_old_password", "")
		return
	}
	if in.Username != "" {
		c.Auth.Username = in.Username
	}
	if in.NewPass != "" {
		c.Auth.SetPassword(in.NewPass)
	}
	if err := config.Save(c); err != nil {
		FailCode(w, 500, "save_failed", err.Error())
		return
	}
	OK(w, map[string]string{"status": "ok"})
}
