//go:build linux && umnia_vm_pin

package main

import (
	"context"
	"crypto/sha256"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/ch0c01dxyz/umnia/services/admin-api/internal/vmpin"
)

// Return configured DB decisions; the SQL suite exercises its persistent state.
type pinDBCalls struct {
	requestOK, redeemOK     bool
	requests, redemptions   int
	caseID                  string
	binding, grant, session [32]byte
}

func (s *pinDBCalls) pinRequest(_ context.Context, c string, b [32]byte) bool {
	s.requests++
	s.caseID, s.binding = c, b
	return s.requestOK
}
func (s *pinDBCalls) pinRedeem(_ context.Context, c string, b, g, session [32]byte) bool {
	s.redemptions++
	s.caseID, s.binding, s.grant, s.session = c, b, g, session
	return s.redeemOK
}
func TestVMRequestAndRedeem(t *testing.T) {
	const caseID = "a6c15234-eab4-49bc-9791-56f0bfb30ebc"
	store := &pinDBCalls{}
	key := make([]byte, 32)
	// Leaving the legacy store unset also detects calls on the wrong store.
	h := &handler{current: func() (string, error) { return caseID, nil }, vm: &vmPIN{db: store, key: key}}
	get := httptest.NewRequest("GET", origin+"/", nil)
	get.RemoteAddr = "[::1]:6500"
	response := call(h, get)
	if response.Code != 200 || len(response.Result().Cookies()) != 1 {
		t.Fatal("missing recovery page or cookie")
	}
	cookie := response.Result().Cookies()[0]
	if cookie.Name != vmCookie || cookie.Path != "/" || cookie.Domain != "" || !validToken(cookie.Value) || !cookie.Secure || !cookie.HttpOnly || cookie.SameSite != http.SameSiteStrictMode {
		t.Fatal("incorrect cookie scope")
	}
	tab := randomToken()
	req := httptest.NewRequest("POST", origin+"/vm-pin-request", nil)
	req.RemoteAddr = get.RemoteAddr
	req.Header.Set("Origin", origin)
	req.Header.Set(vmTabHeader, tab)
	req.AddCookie(cookie)
	if w := call(h, req); w.Code != 403 {
		t.Fatal("accepted request when DB denied")
	}
	store.requestOK = true
	if w := call(h, req); w.Code != 204 {
		t.Fatal("approved request denied")
	}
	binding := sha256.Sum256([]byte(cookie.Value + tab))
	if store.binding != binding || store.caseID != caseID || store.requests != 2 {
		t.Fatal("DB request binding mismatch")
	}
	for name, modify := range map[string]func(*http.Request){
		"other tab": func(r *http.Request) { r.Header.Set(vmTabHeader, randomToken()) },
		"other browser": func(r *http.Request) {
			r.Header.Del("Cookie")
			r.AddCookie(&http.Cookie{Name: vmCookie, Value: randomToken()})
		},
	} {
		t.Run(name, func(t *testing.T) {
			r := req.Clone(req.Context())
			modify(r)
			other, ok := vmBrowserBinding(r)
			if !ok || other == binding {
				t.Fatal("binding unexpectedly shared")
			}
		})
	}
	redeem := func(pin string) *httptest.ResponseRecorder {
		h.next = time.Time{}
		r := post(url.QueryEscape(pin))
		r.Header.Set(vmTabHeader, tab)
		r.AddCookie(cookie)
		return call(h, r)
	}
	for _, bad := range []string{"1234", "0123-4567", "0123  4567", randomToken()} {
		if w := redeem(bad); w.Code != 403 || store.redemptions != 0 {
			t.Fatal("invalid code reached store")
		}
	}
	if w := redeem("0123 4567"); w.Code != 403 || validToken(strings.TrimSpace(w.Body.String())) {
		t.Fatal("denied or expired grant returned a bearer")
	}
	store.redeemOK = true
	w := redeem("01234567")
	if w.Code != 200 || !validToken(w.Body.String()) || store.grant != vmpin.Digest(key, caseID, binding[:], "01234567") || store.binding != binding || store.session != sha256.Sum256(w.Body.Bytes()) {
		t.Fatal("PIN redemption failed to bind case, browser or bearer")
	}
}
func TestVMAmbiguousOrMissingHeaders(t *testing.T) {
	cookie := &http.Cookie{Name: vmCookie, Value: randomToken()}
	tab := randomToken()
	for _, path := range []string{"/vm-pin-request", "/redeem"} {
		for name, modify := range map[string]func(*http.Request){
			"missing tab":      func(r *http.Request) { r.Header.Del(vmTabHeader) },
			"duplicate tab":    func(r *http.Request) { r.Header.Add(vmTabHeader, tab) },
			"missing cookie":   func(r *http.Request) { r.Header.Del("Cookie") },
			"duplicate cookie": func(r *http.Request) { r.AddCookie(cookie) },
			"multiple origins": func(r *http.Request) { r.Header.Add("Origin", origin) },
			"other origin":     func(r *http.Request) { r.Header.Set("Origin", "https://example.invalid") },
		} {
			t.Run(path+name, func(t *testing.T) {
				db := &pinDBCalls{requestOK: true, redeemOK: true}
				h := &handler{current: func() (string, error) { return "case", nil }, vm: &vmPIN{db: db}}
				r := post("01234567")
				if path != "/redeem" {
					r = httptest.NewRequest("POST", origin+path, nil)
					r.RemoteAddr = "127.0.0.1:6500"
					r.Header.Set("Origin", origin)
				}
				r.Header.Set(vmTabHeader, tab)
				r.AddCookie(cookie)
				modify(r)
				if w := call(h, r); w.Code != 403 || db.requests != 0 || db.redemptions != 0 {
					t.Fatal("invalid browser identity reached store")
				}
			})
		}
	}
}
