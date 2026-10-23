package main

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

var (
	sessMu   sync.Mutex
	sessions = map[string]time.Time{} // token -> expiry time
)

const sessionTTL = 7 * 24 * time.Hour

func randHex(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return hex.EncodeToString(b)
}

func hashPass(salt, pass string) string {
	h := sha256.Sum256([]byte(salt + pass))
	return hex.EncodeToString(h[:])
}

func setPassword(a *AuthConfig, pass string) {
	a.Salt = randHex(8)
	a.PassHash = hashPass(a.Salt, pass)
}

func checkPass(a *AuthConfig, user, pass string) bool {
	if user != a.Username {
		return false
	}
	want := a.PassHash
	got := hashPass(a.Salt, pass)
	return subtle.ConstantTimeCompare([]byte(want), []byte(got)) == 1
}

// Sessions are persisted to disk: logged-in browsers stay logged in after rebornd restarts (upgrade, redeploy)
func sessionsFile() string { return filepath.Join(RunDir, "sessions.json") }

func loadSessions() {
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

// saveSessionsLocked must be called with sessMu held
func saveSessionsLocked() {
	if b, err := json.Marshal(sessions); err == nil {
		os.WriteFile(sessionsFile(), b, 0600)
	}
}

func newSession() string {
	tok := randHex(24)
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

// authMiddleware protects /api/* (except login, session check and GET /api/ui)
func authMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		if p == "/api/login" || p == "/api/auth/check" || (p == "/api/ui" && r.Method == http.MethodGet) {
			next.ServeHTTP(w, r)
			return
		}
		if strings.HasPrefix(p, "/api/") {
			if !validSession(tokenFromReq(r)) {
				failCode(w, 401, "unauthorized", "")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func hLogin(w http.ResponseWriter, r *http.Request) {
	var in struct {
		User string `json:"user"`
		Pass string `json:"pass"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		failCode(w, 400, "bad_request", "")
		return
	}
	c := getConfig()
	if !checkPass(&c.Auth, in.User, in.Pass) {
		failCode(w, 401, "bad_credentials", "")
		return
	}
	tok := newSession()
	http.SetCookie(w, &http.Cookie{Name: "awrt_token", Value: tok, Path: "/", MaxAge: int(sessionTTL.Seconds())})
	ok(w, map[string]string{"token": tok, "user": c.Auth.Username})
}

func hLogout(w http.ResponseWriter, r *http.Request) {
	dropSession(tokenFromReq(r))
	ok(w, map[string]string{"status": "ok"})
}

func hAuthCheck(w http.ResponseWriter, r *http.Request) {
	ok(w, map[string]bool{"authed": validSession(tokenFromReq(r))})
}

// hPassword changes the username/password
func hPassword(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Username string `json:"username"`
		OldPass  string `json:"oldPass"`
		NewPass  string `json:"newPass"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		failCode(w, 400, "bad_request", "")
		return
	}
	c := getConfig()
	if !checkPass(&c.Auth, c.Auth.Username, in.OldPass) {
		failCode(w, 403, "wrong_old_password", "")
		return
	}
	if in.Username != "" {
		c.Auth.Username = in.Username
	}
	if in.NewPass != "" {
		setPassword(&c.Auth, in.NewPass)
	}
	if err := saveConfig(c); err != nil {
		failCode(w, 500, "save_failed", err.Error())
		return
	}
	ok(w, map[string]string{"status": "ok"})
}
