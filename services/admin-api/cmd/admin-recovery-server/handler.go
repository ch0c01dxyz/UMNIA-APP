package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

const rpID = "rootumnia.localhost"
const host = rpID + ":8443"
const origin = "https://" + host

type recoveryStore interface {
	passwordProfile(context.Context, string, [32]byte) (singleKey bool, valid bool)
	setPassword(context.Context, string, [32]byte, string) bool
	activateEnrollment(context.Context, [32]byte) (bool, error)
	redeem(context.Context, string, [32]byte, [32]byte) bool
	valid(context.Context, string, [32]byte) bool
	beginRegistration(context.Context, string, [32]byte, [32]byte) ([]byte, []byte)
	finishRegistration(context.Context, string, [32]byte, *registration) bool
	beginProof(context.Context, string, [32]byte, [32]byte) []byte
	proofKey(context.Context, string, [32]byte, [32]byte, []byte) ([]byte, []byte)
	finishProof(context.Context, string, [32]byte, [32]byte, []byte, uint32) bool
}

// vmRecovery is installed only in the dedicated QA guest's recovery listener.
type vmRecovery interface {
	serve(http.ResponseWriter, *http.Request, string) bool
	redeem(*http.Request, string, string, [32]byte) bool
}

type handler struct {
	accountMode   bool
	accountRoutes http.Handler
	vm            vmRecovery
	signin        *signinService
	readNormal    func() (io.Closer, error)
	current       func() (string, error)
	store         recoveryStore
	mu            sync.Mutex
	next          time.Time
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

func sessionDigest(r *http.Request) ([32]byte, bool) {
	bearer, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || !validToken(bearer) {
		return [32]byte{}, false
	}
	return sha256.Sum256([]byte(bearer)), true
}

func emptySessionRequest(w http.ResponseWriter, r *http.Request) ([32]byte, bool) {
	session, ok := sessionDigest(r)
	if !ok || len(r.Header.Values("Authorization")) != 1 || len(r.Header.Values("Origin")) != 1 || r.Header.Get("Origin") != origin {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return [32]byte{}, false
	}
	if r.ContentLength != 0 || len(r.TransferEncoding) != 0 {
		http.Error(w, "Unexpected request body", http.StatusBadRequest)
		return [32]byte{}, false
	}
	return session, true
}

func (h *handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	headers := w.Header()
	headers.Set("Cache-Control", "no-store")
	headers.Set("Referrer-Policy", "no-referrer")
	headers.Set("X-Content-Type-Options", "nosniff")
	headers.Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; connect-src 'self'; frame-ancestors 'none'; form-action 'none'; base-uri 'none'")
	peer, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil || !net.ParseIP(peer).IsLoopback() || r.TLS == nil || r.Host != host || r.URL.RawQuery != "" || r.URL.ForceQuery {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}
	keyPrefix := ""
	initial := h.readNormal != nil
	if initial {
		keyPrefix = "/enrollment"
		guard, err := h.readNormal()
		if err != nil {
			http.Error(w, "Enrollment unavailable", http.StatusServiceUnavailable)
			return
		}
		defer guard.Close()
	}
	c, err := h.current()
	if err != nil {
		http.Error(w, "Recovery unavailable", http.StatusServiceUnavailable)
		return
	}
	if r.Method == "GET" && r.URL.Path == "/admin-theme.js" {
		headers.Set("Content-Type", "text/javascript; charset=utf-8")
		io.WriteString(w, adminTheme)
		return
	}
	if h.signin != nil {
		if h.accountRoutes != nil && strings.HasPrefix(r.URL.Path, "/recover-account/") {
			// The outer handler retains its normal-state transition guard for the whole request.
			h.accountRoutes.ServeHTTP(w, r)
			return
		}
		h.signin.serve(w, r, h.current)
		return
	}
	pin := !initial && h.vm != nil
	if pin && h.vm.serve(w, r, c) {
		return
	}
	switch {
	case r.Method == "GET" && r.URL.Path == "/":
		headers.Set("Content-Type", "text/html; charset=utf-8")
		if h.accountMode {
			io.WriteString(w, accountRecoveryPage)
		} else if initial {
			io.WriteString(w, enrollmentPage)
		} else {
			io.WriteString(w, page)
		}
	case r.Method == "GET" && r.URL.Path == "/signin.css":
		headers.Set("Content-Type", "text/css; charset=utf-8")
		io.WriteString(w, signinStyle)
	case r.Method == "GET" && r.URL.Path == "/key-ceremony.js":
		headers.Set("Content-Type", "text/javascript; charset=utf-8")
		io.WriteString(w, keyCeremonyScript)
	case initial && r.Method == "GET" && r.URL.Path == "/enrollment.js":
		headers.Set("Content-Type", "text/javascript; charset=utf-8")
		io.WriteString(w, enrollmentScript)
	case h.accountMode && r.Method == "GET" && r.URL.Path == "/account-recovery.js":
		headers.Set("Content-Type", "text/javascript; charset=utf-8")
		io.WriteString(w, script+"\nstartRecovery({}, \"omit\", undefined, \"/recover-account\");")
	case !initial && !h.accountMode && r.Method == "GET" && r.URL.Path == "/recovery.js":
		headers.Set("Content-Type", "text/javascript; charset=utf-8")
		io.WriteString(w, script+"\nstartRecovery();")
	case r.Method == "POST" && r.URL.Path == "/redeem":
		if r.Header.Get("Origin") != origin || r.Header.Get("Content-Type") != "application/x-www-form-urlencoded" ||
			((pin || h.accountMode) && (len(r.Header.Values("Origin")) != 1 || len(r.Header.Values("Content-Type")) != 1)) {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 128))
		fields, parseErr := url.ParseQuery(string(body))
		if err != nil || parseErr != nil || len(fields) != 1 || len(fields["code"]) != 1 || (!pin && !validToken(fields.Get("code"))) {
			http.Error(w, "Invalid code", http.StatusBadRequest)
			return
		}
		if !h.allowAttempt() {
			headers.Set("Retry-After", "1")
			http.Error(w, "Please retry", http.StatusTooManyRequests)
			return
		}
		session := randomToken()
		sessionHash := sha256.Sum256([]byte(session))
		code := fields.Get("code")
		var accepted bool
		if pin {
			accepted = h.vm.redeem(r, c, code, sessionHash)
		} else {
			accepted = h.store.redeem(r.Context(), c, sha256.Sum256([]byte(code)), sessionHash)
		}
		if !accepted {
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
		session, ok := sessionDigest(r)
		single, valid := h.store.passwordProfile(r.Context(), c, session)
		if !ok || !valid {
			http.Error(w, "Recovery denied", http.StatusForbidden)
			return
		}
		if after, err := h.current(); err != nil || after != c {
			http.Error(w, "Recovery unavailable", http.StatusServiceUnavailable)
			return
		}
		profile := "dual-key"
		if single {
			profile = "password-key"
		}
		headers.Set("X-UMNIA-Admin-Profile", profile)
		w.WriteHeader(http.StatusNoContent)
	case r.Method == "POST" && r.URL.Path == keyPrefix+"/password":
		h.setPassword(w, r, c)
	case initial && r.Method == "POST" && r.URL.Path == "/enrollment/activate":
		session, ok := emptySessionRequest(w, r)
		if !ok {
			return
		}
		// Activation consumes the enrollment session. The database also recognizes
		// its receipt so a lost response can be retried with the same bearer.
		active, err := h.store.activateEnrollment(r.Context(), session)
		after, gateErr := h.current()
		if err != nil || gateErr != nil || after != c {
			http.Error(w, "Activation unconfirmed", http.StatusServiceUnavailable)
			return
		}
		if !active {
			http.Error(w, "Activation denied", http.StatusForbidden)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	case r.Method == "POST" && (r.URL.Path == keyPrefix+"/registration/options" || r.URL.Path == keyPrefix+"/proof/options"):
		session, ok := emptySessionRequest(w, r)
		if !ok {
			return
		}
		single, valid := h.store.passwordProfile(r.Context(), c, session)
		if !valid {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}
		selection := "required"
		if single {
			selection = "discouraged"
		}
		var challenge [32]byte
		rand.Read(challenge[:])
		if r.URL.Path == keyPrefix+"/proof/options" {
			h.proofOptions(w, r, c, session, challenge, selection)
			return
		}
		userHandle, excludeID := h.store.beginRegistration(r.Context(), c, session, sha256.Sum256(challenge[:]))
		if len(userHandle) != 32 {
			http.Error(w, "Recovery denied", http.StatusForbidden)
			return
		}
		if after, err := h.current(); err != nil || after != c {
			http.Error(w, "Recovery unavailable", http.StatusServiceUnavailable)
			return
		}
		userID := base64.RawURLEncoding.EncodeToString(userHandle)
		headers.Set("Content-Type", "application/json")
		options := map[string]any{
			"rp":               map[string]string{"id": rpID, "name": "UMNIA Admin"},
			"user":             map[string]string{"id": userID, "name": userID, "displayName": "UMNIA Admin"},
			"challenge":        base64.RawURLEncoding.EncodeToString(challenge[:]),
			"pubKeyCredParams": []map[string]any{{"type": "public-key", "alg": -7}},
			"timeout":          300000,
			"attestation":      "none",
			"authenticatorSelection": map[string]string{
				"authenticatorAttachment": "cross-platform",
				"residentKey":             selection,
				"userVerification":        selection,
			},
		}
		if len(excludeID) > 0 {
			options["excludeCredentials"] = []map[string]string{{"type": "public-key", "id": base64.RawURLEncoding.EncodeToString(excludeID)}}
		}
		json.NewEncoder(w).Encode(options)
	case r.Method == "POST" && r.URL.Path == keyPrefix+"/registration/finish":
		h.finishRegistration(w, r, c)
	case r.Method == "POST" && r.URL.Path == keyPrefix+"/proof/finish":
		h.verifyProof(w, r, c)
	default:
		http.NotFound(w, r)
	}
}

//go:embed page.html
var page string

//go:embed recovery.js
var script string

//go:embed enrollment.html
var enrollmentPage string

//go:embed enrollment.js
var enrollmentScript string

//go:embed key-ceremony.js
var keyCeremonyScript string

//go:embed account_recovery.html
var accountRecoveryPage string

//go:embed admin-theme.js
var adminTheme string
