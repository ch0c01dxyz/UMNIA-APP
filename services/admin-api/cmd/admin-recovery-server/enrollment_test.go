package main

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type closeFunc func() error

func (f closeFunc) Close() error { return f() }

func TestInitialRoutesAndGate(t *testing.T) {
	code := randomToken()
	s := &testStore{code: sha256.Sum256([]byte(code))}
	locked, available := false, true
	h := &handler{store: s, readNormal: func() (io.Closer, error) {
		if !available {
			return nil, errors.New("restore in progress")
		}
		locked = true
		return closeFunc(func() error { locked = false; return nil }), nil
	}, current: func() (string, error) {
		if !locked {
			t.Fatal("normal gate checked without transition lock")
		}
		if !available {
			return "", errors.New("state changed")
		}
		return "", nil
	}}
	s.afterCommit = func() {
		if !locked {
			t.Fatal("redeemed outside host transition guard")
		}
	}
	get := func(path string) *http.Request {
		r := httptest.NewRequest("GET", origin+path, nil)
		r.RemoteAddr = "127.0.0.1:1234"
		return r
	}
	w := call(h, get("/"))
	if w.Code != 200 || !strings.Contains(w.Body.String(), "Kode pendaftaran") || strings.Contains(w.Body.String(), "Kode pemulihan") {
		t.Fatal("wrong initial page")
	}
	if w := call(h, get("/enrollment.js")); w.Code != 200 {
		t.Fatal("missing enrollment script")
	}
	for _, path := range []string{"/registration/options", "/registration/finish", "/proof/options", "/proof/finish", "/recovery.js"} {
		r := get(path)
		if path != "/recovery.js" {
			r.Method = "POST"
		}
		if w := call(h, r); w.Code != 404 {
			t.Fatalf("unexpected route %s: %d", path, w.Code)
		}
	}
	w = call(h, post(code))
	token := w.Body.String()
	if w.Code != 200 || !validToken(token) || locked {
		t.Fatal("redemption failed or lock leaked")
	}
	for _, primary := range [][]byte{nil, []byte("primary-id")} {
		s.excludeID = primary
		r := get("/enrollment/registration/options")
		r.Method = "POST"
		r.Header.Set("Origin", origin)
		r.Header.Set("Authorization", "Bearer "+token)
		w = call(h, r)
		var opts struct {
			Exclude []struct{ Type, ID string } `json:"excludeCredentials"`
		}
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &opts) != nil {
			t.Fatal("initial creation options unavailable")
		}
		if len(primary) == 0 && len(opts.Exclude) != 0 {
			t.Fatal("unexpected exclusion on primary registration")
		}
		if len(primary) > 0 && (len(opts.Exclude) != 1 || opts.Exclude[0].ID != base64.RawURLEncoding.EncodeToString(primary) || opts.Exclude[0].Type != "public-key") {
			t.Fatal("missing exact primary exclusion on spare registration")
		}
	}
	for _, path := range []string{"/enrollment/registration/options", "/enrollment/proof/options", "/enrollment/proof/finish", "/enrollment/registration/finish"} {
		r := get(path)
		r.Method = "POST"
		if w := call(h, r); w.Code != http.StatusForbidden {
			t.Fatalf("unguarded initial route %s: %d", path, w.Code)
		}
		recovery := &handler{store: s, current: func() (string, error) { return "case", nil }}
		if w := call(recovery, r); w.Code != http.StatusNotFound {
			t.Fatalf("recovery exposed initial route %s", path)
		}
	}
	request := get("/session")
	request.Header.Set("Authorization", "Bearer "+token)
	if w := call(h, request); w.Code != 204 || locked {
		t.Fatal("enrollment session rejected or lock leaked")
	}
	available = false
	for _, r := range []*http.Request{get("/"), get("/enrollment.js"), request, post(code)} {
		if w := call(h, r); w.Code != 503 {
			t.Fatal("served while restore active")
		}
	}
	available = true
	s.used = false
	h.next = time.Time{}
	s.afterCommit = func() { available = false }
	if w := call(h, post(code)); w.Code != 503 || validToken(w.Body.String()) || locked {
		t.Fatal("released bearer after host changed")
	}
}
