package main

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type testStore struct {
	single         bool
	encodedHash    string
	activate       func([32]byte) (bool, error)
	excludeID      []byte
	code, session  [32]byte
	caseID         string
	used           bool
	afterCommit    func()
	challenge      [32]byte
	proofChallenge [32]byte
	key            []byte
	verified       bool
}

func (s *testStore) passwordProfile(ctx context.Context, c string, session [32]byte) (bool, bool) {
	return s.single, s.valid(ctx, c, session)
}
func (s *testStore) setPassword(ctx context.Context, c string, session [32]byte, hash string) bool {
	if !s.single || !s.verified || !s.valid(ctx, c, session) {
		return false
	}
	s.encodedHash = hash
	return true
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
func (s *testStore) activateEnrollment(_ context.Context, session [32]byte) (bool, error) {
	return s.activate(session)
}

func (s *testStore) valid(_ context.Context, c string, session [32]byte) bool {
	return s.used && s.caseID == c && s.session == session
}

func (s *testStore) finishRegistration(ctx context.Context, c string, session [32]byte, reg *registration) bool {
	if !s.valid(ctx, c, session) || reg.challenge != s.challenge {
		return false
	}
	s.challenge = [32]byte{}
	if s.afterCommit != nil {
		s.afterCommit()
	}
	return true
}

func (s *testStore) beginRegistration(ctx context.Context, c string, session, challenge [32]byte) ([]byte, []byte) {
	if !s.valid(ctx, c, session) {
		return nil, nil
	}
	s.challenge = challenge
	if s.afterCommit != nil {
		s.afterCommit()
	}
	handle := sha256.Sum256([]byte("fixture user"))
	return handle[:], s.excludeID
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

func TestRegistrationOptions(t *testing.T) {
	bearer := randomToken()
	current := "case"
	s := &testStore{used: true, caseID: current, session: sha256.Sum256([]byte(bearer))}
	h := &handler{current: func() (string, error) { return current, nil }, store: s}
	r := httptest.NewRequest("POST", origin+"/registration/options", nil)
	r.RemoteAddr = "127.0.0.1:18501"
	r.Header.Set("Origin", origin)
	r.Header.Set("Authorization", "Bearer "+bearer)
	var previous [32]byte
	for range 2 {
		w := call(h, r)
		if w.Code != 200 || w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("Content-Type") != "application/json" {
			t.Fatal("active session did not receive uncached JSON options")
		}
		var options struct {
			Challenge string
			User      struct{ ID string }
		}
		if err := json.Unmarshal(w.Body.Bytes(), &options); err != nil {
			t.Fatal(err)
		}
		user := sha256.Sum256([]byte("fixture user"))
		raw, err := base64.RawURLEncoding.Strict().DecodeString(options.Challenge)
		if err != nil || len(raw) != 32 || sha256.Sum256(raw) != s.challenge || previous == s.challenge ||
			options.User.ID != base64.RawURLEncoding.EncodeToString(user[:]) {
			t.Fatal("challenge or user binding is incorrect")
		}
		previous = s.challenge
	}
	for name, alter := range map[string]func(*http.Request){
		"foreign origin":  func(r *http.Request) { r.Header.Set("Origin", "https://business.example") },
		"missing origin":  func(r *http.Request) { r.Header.Del("Origin") },
		"unknown session": func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+randomToken()) },
		"missing session": func(r *http.Request) { r.Header.Del("Authorization") },
		"unexpected body": func(r *http.Request) { r.ContentLength = 1 },
	} {
		t.Run(name, func(t *testing.T) {
			req := r.Clone(r.Context())
			alter(req)
			if w := call(h, req); w.Code < 400 || previous != s.challenge {
				t.Fatal("invalid request replaced challenge")
			}
		})
	}
	s.afterCommit = func() { current = "replacement" }
	if w := call(h, r); w.Code != 503 || strings.Contains(w.Body.String(), "challenge") {
		t.Fatal("case rotation failed to withhold options")
	}
}

func TestOrdinaryRecoveryRejectsManualPIN(t *testing.T) {
	h := &handler{current: func() (string, error) { return "case", nil }}
	for _, code := range []string{"01234567", "0123+4567"} {
		if w := call(h, post(code)); w.Code != http.StatusBadRequest {
			t.Fatal("standard recovery accepted a VM-only PIN")
		}
	}
	req := httptest.NewRequest("GET", origin+"/", nil)
	req.RemoteAddr = "[::1]:6500"
	if w := call(h, req); len(w.Result().Cookies()) != 0 {
		t.Fatal("standard recovery set a browser binding")
	}
}
func TestPasswordSetupHashLimit(t *testing.T) {
	token := randomToken()
	s := &testStore{single: true, verified: true, used: true, caseID: "case", session: sha256.Sum256([]byte(token))}
	h := &handler{current: func() (string, error) { return "case", nil }, store: s}
	request := func() *http.Request {
		r := httptest.NewRequest("POST", origin+"/password", strings.NewReader("unit test password phrase"))
		r.RemoteAddr = "127.0.0.1:18200"
		r.Header.Set("Authorization", "Bearer "+token)
		r.Header.Set("Origin", origin)
		r.Header.Set("Content-Type", "text/plain")
		return r
	}
	func() {
		for i := 0; i < cap(passwordWork); i++ {
			passwordWork <- struct{}{}
			defer func() { <-passwordWork }()
		}
		if w := call(h, request()); w.Code != http.StatusTooManyRequests || s.encodedHash != "" {
			t.Fatal("Saturated password setup did not reject before hashing")
		}
	}()
	if w := call(h, request()); w.Code != http.StatusNoContent || !strings.HasPrefix(s.encodedHash, "$argon2id$") {
		t.Fatal("Password setup did not persist a verifier")
	}
}
