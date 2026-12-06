package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type testStore struct {
	code, session [32]byte
	caseID        string
	used          bool
	afterCommit   func()
}

func (s *testStore) redeem(_ context.Context, c string, grant, session [32]byte) bool {
	if c != s.caseID || s.code != grant || s.used {
		return false
	}
	s.session, s.used = session, true
	if s.afterCommit != nil {
		s.afterCommit()
	}
	return true
}
func (s *testStore) valid(_ context.Context, c string, session [32]byte) bool {
	return s.used && s.caseID == c && s.session == session
}

func post(code string) *http.Request {
	r := httptest.NewRequest("POST", origin+"/redeem", strings.NewReader("code="+code))
	r.Header.Set("Origin", origin)
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.RemoteAddr = "[::1]:18500"
	return r
}

func call(h *handler, r *http.Request) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestRecoverySession(t *testing.T) {
	code := randomToken()
	c := "current"
	s := &testStore{caseID: c, code: sha256.Sum256([]byte(code))}
	h := &handler{current: func() (string, error) { return c, nil }, store: s}
	w := call(h, post(code))
	bearer := w.Body.String()
	if w.Code != 200 || w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("Set-Cookie") != "" || !validToken(bearer) || bearer == code || s.session != sha256.Sum256([]byte(bearer)) {
		t.Fatal("restricted bearer was not issued correctly")
	}
	r := httptest.NewRequest("GET", origin+"/session", nil)
	r.RemoteAddr = "127.0.0.1:18501"
	if w := call(h, r); w.Code != 403 {
		t.Fatal("missing bearer authorized")
	}
	r.Header.Set("Authorization", "Bearer "+bearer)
	if w := call(h, r); w.Code != 204 {
		t.Fatal("active bearer rejected")
	}
	if w := call(h, post(code)); w.Code != 429 {
		t.Fatal("repeated attempt not throttled")
	}
	c = "replacement"
	if w := call(h, r); w.Code != 403 {
		t.Fatal("changed host case authorized old bearer")
	}
	h.current = func() (string, error) { return "", errors.New("gate unavailable") }
	if w := call(h, r); w.Code != 503 {
		t.Fatal("unverified gate authorized bearer")
	}
}
func TestRejectInvalidRecoveryRequest(t *testing.T) {
	for name, alter := range map[string]func(*http.Request){
		"outside host":       func(r *http.Request) { r.RemoteAddr = "192.0.2.1:18502" },
		"plaintext":          func(r *http.Request) { r.TLS = nil },
		"other port":         func(r *http.Request) { r.Host = "rootumnia.localhost:8000" },
		"foreign origin":     func(r *http.Request) { r.Header.Set("Origin", "https://business.example") },
		"missing origin":     func(r *http.Request) { r.Header.Del("Origin") },
		"query string":       func(r *http.Request) { r.URL.RawQuery = "code=test" },
		"wrong method":       func(r *http.Request) { r.Method = "GET" },
		"wrong content type": func(r *http.Request) { r.Header.Set("Content-Type", "text/plain") },
	} {
		t.Run(name, func(t *testing.T) {
			code := randomToken()
			s := &testStore{caseID: "case", code: sha256.Sum256([]byte(code))}
			h := &handler{current: func() (string, error) { return "case", nil }, store: s}
			r := post(code)
			alter(r)
			if w := call(h, r); w.Code < 400 || s.used || strings.Contains(w.Body.String(), code) {
				t.Fatal("request escaped recovery boundary")
			}
		})
	}
}
func TestWithholdBearerWhenCaseRotatesAtCommit(t *testing.T) {
	code := randomToken()
	c := "case"
	s := &testStore{caseID: c, code: sha256.Sum256([]byte(code)), afterCommit: func() { c = "new" }}
	h := &handler{current: func() (string, error) { return c, nil }, store: s}
	if w := call(h, post(code)); w.Code != 503 || !s.used || validToken(w.Body.String()) {
		t.Fatal("case changed during redemption")
	}
}
