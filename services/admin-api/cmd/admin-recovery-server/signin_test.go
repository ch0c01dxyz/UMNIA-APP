package main

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"github.com/ch0c01dxyz/umnia/services/admin-api/internal/adminpassword"
	"github.com/go-webauthn/webauthn/protocol/webauthncbor"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type signinFixture struct {
	passwordKeyStore
	keyLossStore
	replacementStore
	retentionDays int32
	active        signinChallenge
	k             signinCredential
	handle        [32]byte
	session, csrf [32]byte
	previous      []byte
	offline       bool
	failures      int
}

func (f *signinFixture) begin(_ context.Context, c signinChallenge) (bool, error) {
	f.active = c
	return true, nil
}
func (f *signinFixture) key(_ context.Context, c signinChallenge, id, handle []byte) (signinCredential, error) {
	if c == f.active && string(id) == "primary" && bytes.Equal(handle, f.handle[:]) {
		return f.k, nil
	}
	return signinCredential{}, nil
}
func (f *signinFixture) finish(_ context.Context, c signinChallenge, id, handle []byte, k signinCredential, count uint32, session, csrf [32]byte, previous []byte) (bool, error) {
	if c != f.active || !bytes.Equal(f.k.key, k.key) || f.k.version != k.version || count != 1 {
		return false, nil
	}
	f.active = signinChallenge{}
	f.session = session
	f.csrf = csrf
	f.previous = previous
	return true, nil
}
func (f *signinFixture) fail(_ context.Context, c signinChallenge) error {
	f.failures++
	if c == f.active {
		f.active = signinChallenge{}
	}
	return nil
}
func (f *signinFixture) whoami(_ context.Context, s [32]byte) (*signinIdentity, error) {
	if f.offline {
		return nil, errors.New("offline")
	}
	if s != f.session {
		return nil, nil
	}
	return &signinIdentity{Label: "Operator uji"}, nil
}
func (f *signinFixture) logout(_ context.Context, s [32]byte, csrf []byte) (bool, error) {
	if f.offline {
		return false, errors.New("offline")
	}
	if s != f.session {
		return true, nil
	}
	if !bytes.Equal(f.csrf[:], csrf) {
		return false, nil
	}
	f.session = [32]byte{}
	return true, nil
}
func signinRequest(method, path string, data []byte, cookies ...*http.Cookie) *http.Request {
	r := httptest.NewRequest(method, origin+path, bytes.NewReader(data))
	r.RemoteAddr = "127.0.0.1:1234"
	if method == "POST" {
		r.Header.Set("Origin", origin)
	}
	if path == "/auth/login/finish" {
		r.Header.Set("Content-Type", "application/json")
	}
	for _, c := range cookies {
		r.AddCookie(c)
	}
	return r
}
func assertionForLogin(t *testing.T, private *ecdsa.PrivateKey, challenge string, flags byte, handle []byte) []byte {
	t.Helper()
	b64 := base64.RawURLEncoding.EncodeToString
	client, _ := json.Marshal(map[string]string{"challenge": challenge, "type": "webauthn.get", "origin": origin})
	rp := sha256.Sum256([]byte(rpID))
	auth := binary.BigEndian.AppendUint32(append(rp[:], flags), 1)
	cd := sha256.Sum256(client)
	msg := sha256.Sum256(append(bytes.Clone(auth), cd[:]...))
	sig, err := ecdsa.SignASN1(rand.Reader, private, msg[:])
	if err != nil {
		t.Fatal(err)
	}
	resp := map[string]string{"authenticatorData": b64(auth), "clientDataJSON": b64(client), "signature": b64(sig)}
	if handle != nil {
		resp["userHandle"] = b64(handle)
	}
	body, err := json.Marshal(map[string]any{"type": "public-key", "id": b64([]byte("primary")), "rawId": b64([]byte("primary")), "response": resp})
	if err != nil {
		t.Fatal(err)
	}
	return body
}
func TestSigninCookieCeremony(t *testing.T) {
	private, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	key, err := webauthncbor.Marshal(map[int]any{1: 2, 3: -7, -1: 1, -2: private.X.FillBytes(make([]byte, 32)), -3: private.Y.FillBytes(make([]byte, 32))})
	if err != nil {
		t.Fatal(err)
	}
	db := &signinFixture{k: signinCredential{key: key, version: 3}, handle: sha256.Sum256([]byte("fixture user"))}
	normal := true
	held := false
	h := &handler{signin: &signinService{db: db}, readNormal: func() (io.Closer, error) {
		if !normal {
			return nil, errors.New("locked")
		}
		held = true
		return closeFunc(func() error { held = false; return nil }), nil
	}, current: func() (string, error) {
		if !held {
			t.Fatal("normal gate unguarded")
		}
		return "", nil
	}}
	attempt := func(cookies ...*http.Cookie) (string, *http.Cookie) {
		t.Helper()
		w := call(h, signinRequest("POST", "/auth/login/options", nil, cookies...))
		var opts map[string]any
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &opts) != nil || opts["allowCredentials"] != nil || opts["userVerification"] != "required" || opts["rpId"] != rpID {
			t.Fatal("invalid discoverable options")
		}
		c := w.Result().Cookies()[0]
		if c.Name != challengeCookie || c.Path != "/" || !c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteLaxMode || c.Domain != "" || c.MaxAge != 300 {
			t.Fatal("invalid challenge cookie policy")
		}
		return opts["challenge"].(string), c
	}
	oldChallenge, oldCookie := attempt()
	oldBrowser := db.active.browser
	challenge, c := attempt(oldCookie)
	if oldChallenge == challenge || oldCookie.Value == c.Value || oldBrowser != db.active.browser {
		t.Fatal("lost browser binding or reused challenge")
	}
	if w := call(h, signinRequest("POST", "/auth/login/options", nil, c, c)); w.Code != 403 {
		t.Fatal("duplicate cookies accepted")
	}
	stale := assertionForLogin(t, private, oldChallenge, 5, db.handle[:])
	if w := call(h, signinRequest("POST", "/auth/login/finish", stale, oldCookie)); w.Code != 403 {
		t.Fatal("stale challenge accepted")
	}
	for _, tc := range []struct {
		flags  byte
		handle []byte
	}{{13, db.handle[:]}, {1, db.handle[:]}, {5, nil}, {5, make([]byte, 32)}} {
		challenge, c = attempt(c)
		body := assertionForLogin(t, private, challenge, tc.flags, tc.handle)
		before := db.failures
		if w := call(h, signinRequest("POST", "/auth/login/finish", body, c)); w.Code != 403 || db.failures != before+1 || db.active != (signinChallenge{}) {
			t.Fatal("invalid assertion not denied and consumed")
		}
	}
	challenge, c = attempt(c)
	body := assertionForLogin(t, private, challenge, 5, db.handle[:])
	previous := &http.Cookie{Name: sessionCookie, Value: randomToken()}
	w := call(h, signinRequest("POST", "/auth/login/finish", body, c, previous))
	if w.Code != 204 || w.Body.Len() != 0 {
		t.Fatal("valid login denied")
	}
	var session *http.Cookie
	for _, v := range w.Result().Cookies() {
		if v.Name == sessionCookie {
			session = v
		}
	}
	prev := sha256.Sum256([]byte(previous.Value))
	if session == nil || !canonicalToken(session.Value) || !bytes.Equal(db.previous, prev[:]) || session.Value == previous.Value || !session.HttpOnly || !session.Secure || session.Path != "/" || session.Domain != "" || session.SameSite != http.SameSiteLaxMode {
		t.Fatal("invalid rotated session cookie")
	}
	if w := call(h, signinRequest("POST", "/auth/login/finish", body, c)); w.Code != 403 {
		t.Fatal("replayed assertion")
	}
	w = call(h, signinRequest("GET", "/auth/session", nil, session))
	csrf := w.Header().Get(csrfHeader)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "Operator uji") || !canonicalToken(csrf) || csrf == session.Value || sha256.Sum256([]byte(csrf)) != db.csrf {
		t.Fatal("invalid identity/CSRF")
	}
	for _, path := range []string{"/enrollment.js", "/key-ceremony.js", "/recovery.js"} {
		if w := call(h, signinRequest("GET", path, nil)); w.Code != 404 {
			t.Fatal("another mode exposed")
		}
	}
	r := signinRequest("POST", "/auth/logout", nil, session)
	if w := call(h, r); w.Code != 403 {
		t.Fatal("accepted logout without CSRF")
	}
	r.Header.Set(csrfHeader, csrf)
	r.Header.Set("Origin", "https://other.localhost")
	if w := call(h, r); w.Code != 403 {
		t.Fatal("accepted foreign origin")
	}
	r.Header.Set("Origin", origin)
	db.offline = true
	if w := call(h, r); w.Code != 503 || len(w.Result().Cookies()) != 0 {
		t.Fatal("cleared cookie with unconfirmed revocation")
	}
	db.offline = false
	for range 2 {
		if w := call(h, r); w.Code != 204 || w.Result().Cookies()[0].MaxAge != -1 {
			t.Fatal("logout not idempotent")
		}
	}
	if w := call(h, signinRequest("GET", "/auth/session", nil, session)); w.Code != 401 {
		t.Fatal("revoked cookie accepted")
	}
	normal = false
	for _, path := range []string{"/", "/signin.js", "/signin.css", "/auth/session"} {
		if w := call(h, signinRequest("GET", path, nil, session)); w.Code != 503 {
			t.Fatal("served while locked")
		}
	}
}

func TestAdminConsoleAssets(t *testing.T) {
	token := randomToken()
	h := &handler{current: func() (string, error) { return "", nil }, signin: &signinService{db: &signinFixture{session: sha256.Sum256([]byte(token))}}}
	if w := call(h, signinRequest("GET", "/console", nil)); w.Code != 303 {
		t.Fatal("anonymous console")
	}
	for _, path := range []string{"/console", "/admin-console.css", "/admin-console.js"} {
		r := signinRequest("GET", path, nil)
		r.AddCookie(&http.Cookie{Name: sessionCookie, Value: token})
		w := call(h, r)
		if w.Code != http.StatusOK || w.Body.Len() == 0 || path == "/console" && !strings.Contains(w.Body.String(), "UMNIA") {
			t.Fatalf("console asset %s unavailable", path)
		}
	}
}

type passwordFixture struct {
	*signinFixture
	hash string
}

func (f *passwordFixture) passwordOptions(ctx context.Context, c signinChallenge, account string) (string, []byte, error) {
	if account != "local-admin" {
		return "", nil, nil
	}
	f.active = c
	return f.hash, []byte("primary"), nil
}
func (f *passwordFixture) passwordKey(ctx context.Context, c signinChallenge, id []byte) (signinCredential, []byte, error) {
	if c != f.active || string(id) != "primary" {
		return signinCredential{}, nil, nil
	}
	return f.k, f.handle[:], nil
}
func (f *passwordFixture) finishPassword(ctx context.Context, c signinChallenge, id, handle []byte, k signinCredential, count uint32, session, csrf [32]byte, previous []byte) (bool, error) {
	if !bytes.Equal(handle, f.handle[:]) {
		return false, nil
	}
	return f.finish(ctx, c, id, handle, k, count, session, csrf, previous)
}
func TestPasswordKeyLogin(t *testing.T) {
	const password = "local test phrase for authentication"
	hash, err := adminpassword.Hash(password)
	if err != nil {
		t.Fatal(err)
	}
	private, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	key, err := webauthncbor.Marshal(map[int]any{1: 2, 3: -7, -1: 1, -2: private.X.FillBytes(make([]byte, 32)), -3: private.Y.FillBytes(make([]byte, 32))})
	if err != nil {
		t.Fatal(err)
	}
	db := &passwordFixture{&signinFixture{k: signinCredential{key: key, version: 1}, handle: sha256.Sum256([]byte("bound account"))}, hash}
	s := &signinService{db: db}
	post := func(step string, body []byte, cookies ...*http.Cookie) *httptest.ResponseRecorder {
		r := signinRequest("POST", "/auth/password-key/"+step, body, cookies...)
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		s.serve(w, r, func() (string, error) { return "", nil })
		return w
	}
	options := func(name, pw string) *httptest.ResponseRecorder {
		body, _ := json.Marshal(map[string]string{"account": name, "password": pw})
		return post("options", body)
	}
	for _, pair := range [][2]string{{"local-admin", "some other test password"}, {"unknown-admin", password}} {
		w := options(pair[0], pair[1])
		if w.Code != 403 || len(w.Result().Cookies()) != 0 || db.active != (signinChallenge{}) {
			t.Fatal("invalid first factor obtained a challenge")
		}
	}
	for _, test := range []struct {
		flags  byte
		handle []byte
		status int
	}{{0, nil, 403}, {1, make([]byte, 32), 403}, {1, nil, 204}} {
		w := options("local-admin", password)
		var opts struct {
			Challenge        string
			UserVerification string
			AllowCredentials []struct{ ID, Type string }
		}
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &opts) != nil || opts.UserVerification != "discouraged" || len(opts.AllowCredentials) != 1 || opts.AllowCredentials[0].ID != base64.RawURLEncoding.EncodeToString([]byte("primary")) || opts.AllowCredentials[0].Type != "public-key" {
			t.Fatal("invalid bound challenge")
		}
		cookies := w.Result().Cookies()
		if len(cookies) != 1 || cookies[0].Name != challengeCookie || db.session != ([32]byte{}) {
			t.Fatal("password alone issued session")
		}
		body := assertionForLogin(t, private, opts.Challenge, test.flags, test.handle)
		if w = post("finish", body, cookies...); w.Code != test.status {
			t.Fatalf("expected %d got %d", test.status, w.Code)
		}
		if w = post("finish", body, cookies...); w.Code != 403 {
			t.Fatal("replay accepted")
		}
	}
	if db.session == ([32]byte{}) {
		t.Fatal("missing session after successful proof")
	}
}

func (f *signinFixture) backupRetention(_ context.Context, session [32]byte, csrf []byte, days int32) (*int32, error) {
	if session != f.session || (csrf != nil && !bytes.Equal(csrf, f.csrf[:])) {
		return nil, nil
	}
	if csrf != nil {
		f.retentionDays = days
	}
	return &f.retentionDays, nil
}
func TestBackupRetentionAuthorization(t *testing.T) {
	token := randomToken()
	csrf := csrfToken(token)
	db := &signinFixture{session: sha256.Sum256([]byte(token)), csrf: sha256.Sum256([]byte(csrf)), retentionDays: 7}
	svc := signinService{db: db}
	request := func(method, cookie, proof, body string) *httptest.ResponseRecorder {
		r := signinRequest(method, "/auth/backup-retention", []byte(body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set(csrfHeader, proof)
		r.AddCookie(&http.Cookie{Name: sessionCookie, Value: cookie})
		w := httptest.NewRecorder()
		svc.serve(w, r, func() (string, error) { return "", nil })
		return w
	}
	for _, test := range []struct {
		method, cookie, proof, body string
		status                      int
	}{
		{"GET", "", "", "", 401},
		{"GET", token, "", "", 200},
		{"POST", token, randomToken(), `{"days":30}`, 403},
		{"POST", token, csrf, `{"days":0}`, 400},
		{"POST", token, csrf, `{"days":1.5}`, 400},
		{"POST", token, csrf, `{"days":44}`, 200},
	} {
		if w := request(test.method, test.cookie, test.proof, test.body); w.Code != test.status {
			t.Fatalf("expected %d, got %d", test.status, w.Code)
		}
	}
	if w := request("GET", token, "", ""); strings.TrimSpace(w.Body.String()) != `{"days":44}` {
		t.Fatal("saved duration missing")
	}
}

type consoleFixture struct {
	*signinFixture
	writes int
}

func (f *consoleFixture) otherSessions(_ context.Context, session [32]byte, proof []byte) (*int, error) {
	if session != f.session {
		return nil, nil
	}
	if proof != nil {
		if !bytes.Equal(proof, f.csrf[:]) {
			return nil, nil
		}
		f.writes++
	}
	count := 1
	return &count, nil
}
func TestOtherSessions(t *testing.T) {
	token := randomToken()
	proof := csrfToken(token)
	db := &consoleFixture{signinFixture: &signinFixture{session: sha256.Sum256([]byte(token)), csrf: sha256.Sum256([]byte(proof))}}
	h := &handler{current: func() (string, error) { return "", nil }, signin: &signinService{db: db}}
	for _, tc := range []struct {
		method, token, csrf, body string
		status                    int
	}{
		{"GET", randomToken(), "", "", 401}, {"GET", token, "", "", 200}, {"POST", token, "", "", 403}, {"POST", token, randomToken(), "", 403}, {"POST", token, proof, "{}", 400}, {"POST", token, proof, "", 200},
	} {
		r := signinRequest(tc.method, "/auth/console/other-sessions", []byte(tc.body), &http.Cookie{Name: sessionCookie, Value: tc.token})
		r.Header.Set(csrfHeader, tc.csrf)
		if w := call(h, r); w.Code != tc.status {
			t.Fatalf("expected %d got %d", tc.status, w.Code)
		}
	}
	if db.writes != 1 {
		t.Fatal("unexpected revocation")
	}
}

func (f *consoleFixture) consoleRead(_ context.Context, session [32]byte, _ bool) (json.RawMessage, error) {
	if f.session != session {
		return nil, nil
	}
	return json.RawMessage("{}"), nil
}
func (f *consoleFixture) setConsoleSetting(_ context.Context, session [32]byte, csrf []byte, _ string, _ json.RawMessage) (bool, error) {
	f.writes++
	return f.session == session && bytes.Equal(f.csrf[:], csrf), nil
}
func TestConsoleSessionAndCSRF(t *testing.T) {
	token := randomToken()
	proof := csrfToken(token)
	db := &consoleFixture{signinFixture: &signinFixture{session: sha256.Sum256([]byte(token)), csrf: sha256.Sum256([]byte(proof))}}
	h := &handler{current: func() (string, error) { return "", nil }, signin: &signinService{db: db}}
	const body = `{"key":"ai_router","value":{}}`
	for _, tc := range []struct {
		token, proof, body string
		status             int
	}{
		{"", proof, body, 401}, {token, randomToken(), body, 403}, {token, proof, body + "{}", 400}, {token, proof, body, 200},
	} {
		r := signinRequest("POST", "/auth/console/settings", []byte(tc.body), &http.Cookie{Name: sessionCookie, Value: tc.token})
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set(csrfHeader, tc.proof)
		if w := call(h, r); w.Code != tc.status {
			t.Fatalf("expected %d got %d", tc.status, w.Code)
		}
	}
	if db.writes != 1 {
		t.Fatal("unexpected console write")
	}
}
