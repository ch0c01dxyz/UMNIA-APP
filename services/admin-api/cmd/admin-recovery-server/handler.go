package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

const host = "rootumnia.localhost:8443"
const origin = "https://" + host

type recoveryStore interface {
	redeem(context.Context, string, [32]byte, [32]byte) bool
	valid(context.Context, string, [32]byte) bool
}
type handler struct {
	current func() (string, error)
	store   recoveryStore
	mu      sync.Mutex
	next    time.Time
}

func (h *handler) allowAttempt() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	now := time.Now()
	if now.Before(h.next) {
		return false
	}
	h.next = now.Add(time.Second)
	return true
}

func randomToken() string {
	var raw [32]byte
	rand.Read(raw[:])
	return base64.RawURLEncoding.EncodeToString(raw[:])
}
func validToken(s string) bool {
	if len(s) != 43 {
		return false
	}
	_, err := base64.RawURLEncoding.Strict().DecodeString(s)
	return err == nil
}
func (h *handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	headers := w.Header()
	headers.Set("Cache-Control", "no-store")
	headers.Set("Referrer-Policy", "no-referrer")
	headers.Set("X-Content-Type-Options", "nosniff")
	headers.Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; connect-src 'self'; frame-ancestors 'none'; form-action 'none'; base-uri 'none'")
	peer, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil || !net.ParseIP(peer).IsLoopback() || r.TLS == nil || r.Host != host || r.URL.RawQuery != "" || r.URL.ForceQuery {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}
	c, err := h.current()
	if err != nil {
		http.Error(w, "Recovery unavailable", http.StatusServiceUnavailable)
		return
	}
	switch {
	case r.Method == "GET" && r.URL.Path == "/":
		headers.Set("Content-Type", "text/html; charset=utf-8")
		io.WriteString(w, page)
	case r.Method == "GET" && r.URL.Path == "/recovery.js":
		headers.Set("Content-Type", "text/javascript; charset=utf-8")
		io.WriteString(w, script)
	case r.Method == "POST" && r.URL.Path == "/redeem":
		if r.Header.Get("Origin") != origin || r.Header.Get("Content-Type") != "application/x-www-form-urlencoded" {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 128))
		fields, parseErr := url.ParseQuery(string(body))
		if err != nil || parseErr != nil || len(fields) != 1 || len(fields["code"]) != 1 || !validToken(fields.Get("code")) {
			http.Error(w, "Invalid code", http.StatusBadRequest)
			return
		}
		if !h.allowAttempt() {
			headers.Set("Retry-After", "1")
			http.Error(w, "Please retry", http.StatusTooManyRequests)
			return
		}
		session := randomToken()
		if !h.store.redeem(r.Context(), c, sha256.Sum256([]byte(fields.Get("code"))), sha256.Sum256([]byte(session))) {
			http.Error(w, "Recovery denied", http.StatusForbidden)
			return
		}
		if after, err := h.current(); err != nil || after != c {
			http.Error(w, "Recovery unavailable", http.StatusServiceUnavailable)
			return
		}
		headers.Set("Content-Type", "text/plain; charset=utf-8")
		io.WriteString(w, session)
	case r.Method == "GET" && r.URL.Path == "/session":
		bearer, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok || !validToken(bearer) || !h.store.valid(r.Context(), c, sha256.Sum256([]byte(bearer))) {
			http.Error(w, "Recovery denied", http.StatusForbidden)
			return
		}
		if after, err := h.current(); err != nil || after != c {
			http.Error(w, "Recovery unavailable", http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	default:
		http.NotFound(w, r)
	}
}

//go:embed page.html
var page string

//go:embed recovery.js
var script string
