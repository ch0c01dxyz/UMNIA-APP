package main

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"github.com/ch0c01dxyz/umnia/services/admin-api/internal/adminpassword"
	"io"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"
)

const sessionCookie = "__Host-umnia_admin"
const challengeCookie = "__Host-umnia_admin_challenge"
const csrfHeader = "X-CSRF-Token"

//go:embed signin.html
var signinPage string

//go:embed signin.css
var signinStyle string

//go:embed signin.js
var signinScript string

var passwordWork = make(chan struct{}, 2)
var accountNamePattern = regexp.MustCompile(`^[a-z][a-z0-9._-]{2,63}$`)

type signinService struct {
	policyDir     string
	managementDir string
	backupDir     string
	policyMu      sync.Mutex
	db            signinStore
	mu            sync.Mutex
	window        time.Time
	attempts      int
}

// Bound unauthenticated work per listener. PostgreSQL enforces the shared limit.
func (s *signinService) allow(now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !now.Before(s.window) {
		s.window = now.Add(time.Minute)
		s.attempts = 0
	}
	if s.attempts >= 40 {
		return false
	}
	s.attempts++
	return true
}

func derive(secret, purpose string) []byte {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(purpose))
	return mac.Sum(nil)
}
func csrfToken(session string) string {
	return base64.RawURLEncoding.EncodeToString(derive(session, "UMNIA Admin logout CSRF v1"))
}
func preauth(r *http.Request) (browser, challenge string, valid bool) {
	sessions := r.CookiesNamed(sessionCookie)
	if len(sessions) > 1 || len(sessions) == 1 && !canonicalToken(sessions[0].Value) {
		return "", "", false
	}
	cookies := r.CookiesNamed(challengeCookie)
	if len(cookies) == 0 {
		return "", "", true
	}
	if len(cookies) != 1 {
		return "", "", false
	}
	browser, challenge, found := strings.Cut(cookies[0].Value, ".")
	return browser, challenge, found && browser != challenge && canonicalToken(browser) && canonicalToken(challenge) && (len(sessions) == 0 || (browser != sessions[0].Value && challenge != sessions[0].Value))
}
func challengeFor(browser, challenge string) ([]byte, signinChallenge) {
	raw, _ := base64.RawURLEncoding.DecodeString(challenge) // caller checks canonical form
	return raw, signinChallenge{challenge: sha256.Sum256(raw), browser: sha256.Sum256([]byte(browser))}
}
func canonicalToken(value string) bool {
	decoded, err := base64.RawURLEncoding.Strict().DecodeString(value)
	return len(value) == 43 && err == nil && len(decoded) == 32 && base64.RawURLEncoding.EncodeToString(decoded) == value
}
func cookieValue(r *http.Request, name string) string {
	cookies := r.CookiesNamed(name)
	if len(cookies) != 1 || !canonicalToken(cookies[0].Value) {
		return ""
	}
	return cookies[0].Value
}
func setSecureCookie(w http.ResponseWriter, name, value string, maxAge int) {
	http.SetCookie(w, &http.Cookie{Name: name, Value: value, MaxAge: maxAge, Path: "/", Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode})
}
func unavailable(w http.ResponseWriter) { http.Error(w, "Unavailable", http.StatusServiceUnavailable) }
func denied(w http.ResponseWriter)      { http.Error(w, "Forbidden", http.StatusForbidden) }
func (s *signinService) serve(w http.ResponseWriter, r *http.Request, current func() (string, error)) {
	w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; connect-src 'self'; frame-ancestors 'none'; form-action 'none'; base-uri 'none'")
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	normal := func() bool {
		_, err := current()
		if err != nil {
			unavailable(w)
		}
		return err == nil
	}
	if r.Method == "POST" {
		if len(r.Header.Values("Origin")) != 1 || r.Header.Get("Origin") != origin {
			denied(w)
			return
		}
		if r.URL.Path != "/auth/backup-retention" && r.URL.Path != "/auth/console/settings" && r.URL.Path != "/auth/console/manage" && r.URL.Path != "/auth/password-key/options" && r.URL.Path != "/auth/password-key/finish" && r.URL.Path != "/auth/login/finish" && r.URL.Path != "/auth/key-loss/finish" && r.URL.Path != "/auth/replacement/authorize" && r.URL.Path != "/auth/replacement/register" && r.URL.Path != "/auth/replacement/finish" && (r.ContentLength != 0 || len(r.TransferEncoding) != 0) {
			http.Error(w, "Unexpected body", 400)
			return
		}
	}
	switch {
	case r.Method == "GET" && r.URL.Path == "/":
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		io.WriteString(w, signinPage)
	case r.Method == "GET" && r.URL.Path == "/signin.css":
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
		io.WriteString(w, signinStyle)
	case r.Method == "GET" && r.URL.Path == "/signin.js":
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		io.WriteString(w, signinScript)
	case r.Method == "GET" && r.URL.Path == "/console":
		s.serveConsole(w, r.WithContext(ctx), normal)
	case r.Method == "GET" && r.URL.Path == "/admin-console.css":
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
		data, _ := consoleFiles.ReadFile("admin-console.css")
		w.Write(data)
	case r.Method == "GET" && r.URL.Path == "/admin-console.js":
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		data, _ := consoleFiles.ReadFile("admin-console.js")
		w.Write(data)
	case r.Method == "POST" && (r.URL.Path == "/auth/login/options" || r.URL.Path == "/auth/login/finish" || r.URL.Path == "/auth/password-key/options" || r.URL.Path == "/auth/password-key/finish"):
		if !s.allow(time.Now()) {
			w.Header().Set("Retry-After", "60")
			http.Error(w, "Please retry", 429)
			return
		}
		passwordKey := strings.HasPrefix(r.URL.Path, "/auth/password-key/")
		if strings.HasSuffix(r.URL.Path, "/finish") {
			s.finishLogin(ctx, w, r, normal, passwordKey)
			return
		}
		browser, _, valid := preauth(r)
		if !valid {
			denied(w)
			return
		}
		if browser == "" {
			browser = randomToken()
		}
		next := randomToken()
		raw, c := challengeFor(browser, next)
		options := map[string]any{"challenge": base64.RawURLEncoding.EncodeToString(raw), "rpId": rpID, "timeout": 300000, "userVerification": "required"}
		if passwordKey {
			id, ok := s.passwordOptions(ctx, w, r, c)
			if !ok {
				return
			}
			options["userVerification"] = "discouraged"
			options["allowCredentials"] = []map[string]string{{"type": "public-key", "id": base64.RawURLEncoding.EncodeToString(id)}}
		} else {
			ok, err := s.db.begin(ctx, c)
			if err != nil {
				unavailable(w)
				return
			}
			if !ok {
				w.Header().Set("Retry-After", "60")
				http.Error(w, "Please retry", 429)
				return
			}
		}
		if !normal() {
			return
		}
		setSecureCookie(w, challengeCookie, browser+"."+next, 300)
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(options)
	case (r.Method == "GET" || r.Method == "POST") && r.URL.Path == "/auth/backup-retention":
		token := cookieValue(r, sessionCookie)
		if token == "" {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}
		if !normal() {
			return
		}
		var input struct {
			Days int32 `json:"days"`
		}
		var csrf []byte
		if r.Method == "POST" {
			value := r.Header.Get(csrfHeader)
			if len(r.Header.Values(csrfHeader)) != 1 || !canonicalToken(value) {
				denied(w)
				return
			}
			digest := sha256.Sum256([]byte(value))
			csrf = digest[:]
			dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256))
			dec.DisallowUnknownFields()
			if len(r.Header.Values("Content-Type")) != 1 || r.Header.Get("Content-Type") != "application/json" || dec.Decode(&input) != nil || dec.Decode(&struct{}{}) != io.EOF || input.Days < 1 {
				http.Error(w, "Invalid retention days", http.StatusBadRequest)
				return
			}
		}
		days, err := s.db.backupRetention(ctx, sha256.Sum256([]byte(token)), csrf, input.Days)
		if err != nil {
			unavailable(w)
			return
		}
		if days == nil {
			denied(w)
			return
		}
		input.Days = *days
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(input)
	case strings.HasPrefix(r.URL.Path, "/auth/console/"):
		s.serveConsole(w, r.WithContext(ctx), normal)
	case r.Method == "GET" && r.URL.Path == "/auth/session":
		token := cookieValue(r, sessionCookie)
		if token == "" {
			http.Error(w, "Unauthorized", 401)
			return
		}
		i, err := s.db.whoami(ctx, sha256.Sum256([]byte(token)))
		if err != nil {
			unavailable(w)
			return
		}
		if i == nil {
			http.Error(w, "Unauthorized", 401)
			return
		}
		if !normal() {
			return
		}
		w.Header().Set(csrfHeader, csrfToken(token))
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(i)
	case r.Method == "POST" && (r.URL.Path == "/auth/key-loss/options" || r.URL.Path == "/auth/key-loss/finish"):
		s.keyLoss(ctx, w, r, normal)
	case r.Method == "POST" && (r.URL.Path == "/auth/replacement/options" || r.URL.Path == "/auth/replacement/authorize" || r.URL.Path == "/auth/replacement/register" || r.URL.Path == "/auth/replacement/finish"):
		s.replacement(ctx, w, r, normal)
	case r.Method == "POST" && r.URL.Path == "/auth/logout":
		token := cookieValue(r, sessionCookie)
		if token == "" && len(r.CookiesNamed(sessionCookie)) != 0 {
			denied(w)
			return
		}
		if token != "" {
			var csrf []byte
			if value := r.Header.Get(csrfHeader); len(r.Header.Values(csrfHeader)) == 1 && canonicalToken(value) {
				digest := sha256.Sum256([]byte(value))
				csrf = digest[:]
			}
			ok, err := s.db.logout(ctx, sha256.Sum256([]byte(token)), csrf)
			if err != nil {
				unavailable(w)
				return
			}
			if !ok {
				denied(w)
				return
			}
		}
		if !normal() {
			return
		}
		setSecureCookie(w, sessionCookie, "", -1)
		w.WriteHeader(http.StatusNoContent)
	default:
		http.NotFound(w, r)
	}
}
func (s *signinService) passwordOptions(ctx context.Context, w http.ResponseWriter, r *http.Request, c signinChallenge) ([]byte, bool) {
	var input struct {
		Account  string `json:"account"`
		Password string `json:"password"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	dec.DisallowUnknownFields()
	if len(r.Header.Values("Content-Type")) != 1 || r.Header.Get("Content-Type") != "application/json" || dec.Decode(&input) != nil || dec.Decode(&struct{}{}) != io.EOF || !accountNamePattern.MatchString(input.Account) {
		denied(w)
		return nil, false
	}
	select {
	case passwordWork <- struct{}{}:
		defer func() { <-passwordWork }()
	default:
		w.Header().Set("Retry-After", "1")
		http.Error(w, "Please retry", 429)
		return nil, false
	}
	hash, id, err := s.db.passwordOptions(ctx, c, input.Account)
	if err != nil {
		unavailable(w)
		return nil, false
	}
	if !adminpassword.Verify(hash, input.Password) || len(id) == 0 || len(id) > 1023 {
		if err := s.db.fail(ctx, c); err != nil {
			unavailable(w)
			return nil, false
		}
		denied(w)
		return nil, false
	}
	return id, true
}

func (s *signinService) finishLogin(ctx context.Context, w http.ResponseWriter, r *http.Request, normal func() bool, passwordKey bool) {
	browser, challengeToken, valid := preauth(r)
	if !valid || browser == "" {
		denied(w)
		return
	}
	raw, c := challengeFor(browser, challengeToken)
	reject := func() {
		if err := s.db.fail(ctx, c); err != nil {
			unavailable(w)
			return
		}
		setSecureCookie(w, challengeCookie, "", -1)
		denied(w)
	}
	if len(r.Header.Values("Content-Type")) != 1 || r.Header.Get("Content-Type") != "application/json" {
		reject()
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 64<<10))
	if err != nil {
		reject()
		return
	}
	assertion, challenge := parseAssertion(body)
	if assertion == nil || !bytes.Equal(raw, challenge) || (!passwordKey && len(assertion.Response.UserHandle) != 32) {
		reject()
		return
	}
	id, handle := assertion.RawID, assertion.Response.UserHandle
	var k signinCredential
	finish := s.db.finish
	if passwordKey {
		var boundHandle []byte
		k, boundHandle, err = s.db.passwordKey(ctx, c, id)
		if err == nil && (len(boundHandle) != 32 || (len(handle) > 0 && !bytes.Equal(handle, boundHandle))) {
			reject()
			return
		}
		handle = boundHandle
		finish = s.db.finishPassword
	} else {
		k, err = s.db.key(ctx, c, id, handle)
	}
	if err != nil {
		unavailable(w)
		return
	}
	if len(k.key) == 0 || verifyAssertionUV(assertion, base64.RawURLEncoding.EncodeToString(raw), k.key, !passwordKey) != nil {
		reject()
		return
	}
	var previous []byte
	if old := cookieValue(r, sessionCookie); old != "" {
		d := sha256.Sum256([]byte(old))
		previous = d[:]
	}
	session := randomToken()
	ok, err := finish(ctx, c, id, handle, k, assertion.Response.AuthenticatorData.Counter, sha256.Sum256([]byte(session)), sha256.Sum256([]byte(csrfToken(session))), previous)
	if err != nil {
		unavailable(w)
		return
	}
	if !ok {
		setSecureCookie(w, challengeCookie, "", -1)
		denied(w)
		return
	}
	if !normal() {
		return
	}
	setSecureCookie(w, challengeCookie, "", -1)
	setSecureCookie(w, sessionCookie, session, 8*60*60)
	w.WriteHeader(http.StatusNoContent)
}
