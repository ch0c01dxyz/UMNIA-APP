package main

import (
	"crypto/sha256"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestScopedAccountRecoveryRoutes(t *testing.T) {
	code := randomToken()
	s := &testStore{single: true, code: sha256.Sum256([]byte(code))}
	normal := true
	current := func() (string, error) {
		if !normal {
			return "", errors.New("restore in progress")
		}
		return "", nil
	}
	activeGuards := 0
	h := &handler{current: current, signin: &signinService{}, readNormal: func() (io.Closer, error) { activeGuards++; return releaseGuard(func() { activeGuards-- }), nil }}
	request := func(method, path string) *http.Request {
		r := httptest.NewRequest(method, origin+path, nil)
		r.RemoteAddr = "[::1]:3200"
		return r
	}
	if w := call(h, request("GET", "/recover-account/")); w.Code != 404 {
		t.Fatalf("Recovery route enabled without configuration: %d", w.Code)
	}
	scoped := &handler{current: current, store: s, accountMode: true}
	h.accountRoutes = http.StripPrefix("/recover-account", scoped)
	for _, path := range []string{"/recover-account/enrollment/activate", "/recover-account/recovery.js", "/redeem", "/recover-account/auth/session"} {
		if w := call(h, request("GET", path)); w.Code != 404 {
			t.Fatalf("Unexpected route %s: %d", path, w.Code)
		}
	}
	if w := call(h, request("GET", "/")); w.Code != 200 || w.Body.String() != signinPage {
		t.Fatal("Normal sign-in page unavailable")
	}
	if w := call(h, request("GET", "/recover-account/")); w.Code != 200 || w.Body.String() != accountRecoveryPage {
		t.Fatal("Scoped recovery page unavailable")
	}
	s.afterCommit = func() {
		if activeGuards != 1 {
			t.Fatal("Normal transition guard missing during scoped recovery")
		}
	}
	r := post(code)
	r.URL.Path = "/recover-account/redeem"
	w := call(h, r)
	if w.Code != 200 || !validToken(w.Body.String()) {
		t.Fatalf("Scoped grant redemption failed: %d", w.Code)
	}
	r = request("GET", "/recover-account/session")
	r.AddCookie(&http.Cookie{Name: sessionCookie, Value: w.Body.String()})
	if w := call(h, r); w.Code != 403 {
		t.Fatal("Recovery accepted cookie without bearer")
	}
	r.Header.Set("Authorization", "Bearer "+strings.TrimSpace(w.Body.String()))
	if w := call(h, r); w.Code != 204 || w.Header().Get("X-UMNIA-Admin-Profile") != "password-key" {
		t.Fatal("Scoped bearer rejected")
	}
	normal = false
	if w := call(h, r); w.Code != 503 {
		t.Fatal("Scoped recovery survived restore gate")
	}
}

type releaseGuard func()

func (release releaseGuard) Close() error { release(); return nil }
