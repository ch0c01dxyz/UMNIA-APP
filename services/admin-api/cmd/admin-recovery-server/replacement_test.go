package main

// Contract for replacement.go. Each store method maps 1:1 to a migration 017 function:
//
//	const replacementCookie = "__Host-umnia_admin_replacement"
//	type replacementRequest struct{ session, csrf, challenge [32]byte }
//	type replacementCredential struct {
//		key, handle []byte
//		version     int64
//	}
//	type replacementStore interface {
//		// begin_key_replacement(s,c,ch): survivor ID, empty when refused.
//		beginReplacement(context.Context, replacementRequest) ([]byte, error)
//		// replacement_key(s,c,ch,id): target key of the open row, zero value on no rows.
//		replacementKey(context.Context, replacementRequest, []byte) (replacementCredential, error)
//		// authorize_key_replacement(s,c,ch,id,key,version,count,next): user handle and
//		// exclude IDs, empty handle when refused.
//		authorizeReplacement(context.Context, replacementRequest, []byte, *replacementCredential, uint32, []byte) ([]byte, [][]byte, error)
//		// register_key_replacement(s,c,ch,reg.id,reg.publicKey,reg.counter,next).
//		registerReplacement(context.Context, replacementRequest, *registration, []byte) (bool, error)
//		// finish_key_replacement(s,c,ch,id,key,version,count).
//		finishReplacement(context.Context, replacementRequest, []byte, *replacementCredential, uint32) (bool, error)
//	}
//
// signinStore embeds replacementStore and signinFixture embeds it as a field. Routes are
// POST /auth/replacement/{options,authorize,register,finish}. options, authorize and
// register set replacementCookie (Max-Age 300) to the challenge whose digest the store
// received; `next` is the SHA-256 digest of that challenge. Once a step has read the
// cookie, any rejection calls that step's function with a nil credential or registration,
// a zero count and a nil next, so SQL consumes the row and audits the failure.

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
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-webauthn/webauthn/protocol/webauthncbor"
)

type replacementFixture struct {
	session, csrf     [32]byte
	pending           replacementRequest
	purpose           string
	survivor, fresh   replacementCredential
	exclude           [][]byte
	locked            bool
	closeGate, closed bool
	failAt, rejected  string
	calls             int
	committed         bool
}

func (f *replacementFixture) enter(step string) error {
	f.calls++
	if !f.locked {
		return errors.New("missing transition guard")
	}
	if f.failAt == step {
		return errors.New("offline")
	}
	f.closed = f.closeGate
	return nil
}

// reject records a step that received only nil arguments, as the reject path must send.
func (f *replacementFixture) reject(step string, missing, clean bool) bool {
	if missing && clean {
		f.rejected = step
	}
	return missing
}
func (f *replacementFixture) consume(p replacementRequest, purpose string) bool {
	if p != f.pending || f.purpose != purpose {
		return false
	}
	f.pending, f.purpose = replacementRequest{}, ""
	return true
}
func (f *replacementFixture) issue(p replacementRequest, next []byte, purpose string) bool {
	if len(next) != 32 || bytes.Equal(next, p.challenge[:]) {
		return false
	}
	f.pending, f.purpose = replacementRequest{session: p.session, csrf: p.csrf, challenge: [32]byte(next)}, purpose
	return true
}
func (f *replacementFixture) beginReplacement(_ context.Context, p replacementRequest) ([]byte, error) {
	if err := f.enter("options"); err != nil {
		return nil, err
	}
	if p.session != f.session || p.csrf != f.csrf || f.committed {
		return nil, nil
	}
	f.pending, f.purpose = p, "authorize"
	return []byte("survivor"), nil
}
func (f *replacementFixture) replacementKey(_ context.Context, p replacementRequest, id []byte) (replacementCredential, error) {
	if err := f.enter("key"); err != nil {
		return replacementCredential{}, err
	}
	switch {
	case p == f.pending && f.purpose == "authorize" && string(id) == "survivor":
		return f.survivor, nil
	case p == f.pending && f.purpose == "prove" && string(id) == "replacement":
		return f.fresh, nil
	}
	return replacementCredential{}, nil
}
func (f *replacementFixture) authorizeReplacement(_ context.Context, p replacementRequest, id []byte, k *replacementCredential, count uint32, next []byte) ([]byte, [][]byte, error) {
	if err := f.enter("authorize"); err != nil {
		return nil, nil, err
	}
	if !f.consume(p, "authorize") || f.reject("authorize", k == nil, count == 0 && next == nil) {
		return nil, nil, nil
	}
	if string(id) != "survivor" || !bytes.Equal(k.key, f.survivor.key) || k.version != f.survivor.version || count != 1 || !f.issue(p, next, "register") {
		return nil, nil, nil
	}
	return f.survivor.handle, f.exclude, nil
}
func (f *replacementFixture) registerReplacement(_ context.Context, p replacementRequest, reg *registration, next []byte) (bool, error) {
	if err := f.enter("register"); err != nil {
		return false, err
	}
	if !f.consume(p, "register") || f.reject("register", reg == nil, next == nil) {
		return false, nil
	}
	if string(reg.id) != "replacement" || reg.challenge != p.challenge || !bytes.Equal(reg.publicKey, f.fresh.key) || reg.counter != 0 {
		return false, nil
	}
	return f.issue(p, next, "prove"), nil
}
func (f *replacementFixture) finishReplacement(_ context.Context, p replacementRequest, id []byte, k *replacementCredential, count uint32) (bool, error) {
	if err := f.enter("finish"); err != nil {
		return false, err
	}
	if !f.consume(p, "prove") || f.reject("finish", k == nil, count == 0) {
		return false, nil
	}
	if string(id) != "replacement" || !bytes.Equal(k.key, f.fresh.key) || k.version != f.fresh.version || count != 1 {
		return false, nil
	}
	f.committed = true
	return true, nil
}

type replacementCeremony struct {
	t               *testing.T
	h               *handler
	f               *replacementFixture
	session         *http.Cookie
	csrf            string
	survivor, fresh *ecdsa.PrivateKey
}
type replacementCredentialList []struct{ Type, ID string }

// must panics, failing the test, when fixture encoding or key generation fails.
func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}
func coseKey(private *ecdsa.PrivateKey) []byte {
	return must(webauthncbor.Marshal(map[int]any{1: 2, 3: -7, -1: 1, -2: private.X.FillBytes(make([]byte, 32)), -3: private.Y.FillBytes(make([]byte, 32))}))
}
func newReplacementCeremony(t *testing.T) *replacementCeremony {
	t.Helper()
	c := &replacementCeremony{t: t, session: &http.Cookie{Name: sessionCookie, Value: randomToken()}}
	c.survivor = must(ecdsa.GenerateKey(elliptic.P256(), rand.Reader))
	c.fresh = must(ecdsa.GenerateKey(elliptic.P256(), rand.Reader))
	c.csrf = csrfToken(c.session.Value)
	handle := sha256.Sum256([]byte("fixture user"))
	c.f = &replacementFixture{session: sha256.Sum256([]byte(c.session.Value)), csrf: sha256.Sum256([]byte(c.csrf)),
		survivor: replacementCredential{key: coseKey(c.survivor), handle: handle[:], version: 4},
		fresh:    replacementCredential{key: coseKey(c.fresh), handle: handle[:], version: 4},
		exclude:  [][]byte{[]byte("revoked primary"), []byte("survivor")}}
	c.h = &handler{signin: &signinService{db: &signinFixture{replacementStore: c.f}}, readNormal: func() (io.Closer, error) {
		c.f.locked = true
		return closeFunc(func() error { c.f.locked = false; return nil }), nil
	}, current: func() (string, error) {
		if c.f.closed {
			return "", errors.New("restore")
		}
		return "", nil
	}}
	return c
}
func (c *replacementCeremony) request(route string, cookie *http.Cookie, body []byte) *http.Request {
	r := signinRequest("POST", "/auth/replacement/"+route, body, c.session)
	if cookie != nil {
		r.AddCookie(cookie)
	}
	r.Header.Set(csrfHeader, c.csrf)
	if body != nil {
		r.Header.Set("Content-Type", "application/json")
	}
	return r
}
func replacementAssertion(t *testing.T, private *ecdsa.PrivateKey, challenge, id string, handle []byte) []byte {
	t.Helper()
	var v map[string]any
	if err := json.Unmarshal(assertionForLogin(t, private, challenge, 5, handle), &v); err != nil {
		t.Fatal(err)
	}
	encoded := base64.RawURLEncoding.EncodeToString([]byte(id))
	v["id"], v["rawId"] = encoded, encoded
	return must(json.Marshal(v))
}
func replacementRegistration(t *testing.T, private *ecdsa.PrivateKey, challenge string, flags byte) []byte {
	t.Helper()
	b64 := base64.RawURLEncoding.EncodeToString
	id := []byte("replacement")
	rp := sha256.Sum256([]byte(rpID))
	auth := binary.BigEndian.AppendUint32(append(rp[:], flags), 0)
	auth = binary.BigEndian.AppendUint16(append(auth, make([]byte, 16)...), uint16(len(id)))
	auth = append(append(auth, id...), coseKey(private)...)
	obj := must(webauthncbor.Marshal(map[string]any{"fmt": "none", "authData": auth, "attStmt": map[string]any{}}))
	client := must(json.Marshal(map[string]any{"origin": origin, "challenge": challenge, "type": "webauthn.create"}))
	return must(json.Marshal(map[string]any{"type": "public-key", "id": b64(id), "rawId": b64(id), "response": map[string]string{"clientDataJSON": b64(client), "attestationObject": b64(obj)}}))
}
func (c *replacementCeremony) body(route, challenge string, tampered bool) []byte {
	switch route {
	case "authorize":
		signer := c.survivor
		if tampered {
			signer = c.fresh
		}
		return replacementAssertion(c.t, signer, challenge, "survivor", c.f.survivor.handle)
	case "register":
		flags := byte(0x45)
		if tampered {
			flags |= 8
		}
		return replacementRegistration(c.t, c.fresh, challenge, flags)
	}
	signer := c.fresh
	if tampered {
		signer = c.survivor
	}
	return replacementAssertion(c.t, signer, challenge, "replacement", c.f.fresh.handle)
}
func (l replacementCredentialList) only(ids ...string) bool {
	if len(l) != len(ids) {
		return false
	}
	for i, id := range ids {
		if l[i].Type != "public-key" || l[i].ID != base64.RawURLEncoding.EncodeToString([]byte(id)) {
			return false
		}
	}
	return true
}

// issued checks the step cookie and that its digest is the one the store recorded.
func (c *replacementCeremony) issued(w *httptest.ResponseRecorder, challenge string) *http.Cookie {
	c.t.Helper()
	cookies := w.Result().Cookies()
	if w.Code != 200 || len(cookies) != 1 {
		c.t.Fatalf("status %d with %d cookies", w.Code, len(cookies))
	}
	k := cookies[0]
	raw, _ := base64.RawURLEncoding.DecodeString(k.Value)
	if k.Name != replacementCookie || k.MaxAge != 300 || k.Path != "/" || !k.Secure || !k.HttpOnly || k.SameSite != http.SameSiteLaxMode || k.Domain != "" ||
		k.Value != challenge || !canonicalToken(k.Value) || sha256.Sum256(raw) != c.f.pending.challenge || c.f.pending.session != c.f.session {
		c.t.Fatal("challenge cookie does not carry the issued digest")
	}
	return k
}
func (c *replacementCeremony) assertionOptions(w *httptest.ResponseRecorder, id string) *http.Cookie {
	c.t.Helper()
	var o struct {
		Challenge, RpID, UserVerification string
		Timeout                           int
		AllowCredentials                  replacementCredentialList
	}
	if json.Unmarshal(w.Body.Bytes(), &o) != nil || o.RpID != rpID || o.UserVerification != "required" || o.Timeout != 300000 || !o.AllowCredentials.only(id) {
		c.t.Fatalf("unexpected assertion options: %s", w.Body.String())
	}
	return c.issued(w, o.Challenge)
}
func (c *replacementCeremony) options() *http.Cookie {
	c.t.Helper()
	return c.assertionOptions(call(c.h, c.request("options", nil, nil)), "survivor")
}
func (c *replacementCeremony) authorize(cookie *http.Cookie, body []byte) *http.Cookie {
	c.t.Helper()
	w := call(c.h, c.request("authorize", cookie, body))
	var o struct {
		Challenge, Attestation string
		Timeout                int
		Rp                     struct{ ID, Name string }
		User                   struct{ ID string }
		PubKeyCredParams       []struct {
			Type string
			Alg  int
		}
		AuthenticatorSelection struct{ AuthenticatorAttachment, ResidentKey, UserVerification string }
		ExcludeCredentials     replacementCredentialList
	}
	sel := &o.AuthenticatorSelection
	if json.Unmarshal(w.Body.Bytes(), &o) != nil || o.Rp.ID != rpID || o.User.ID != base64.RawURLEncoding.EncodeToString(c.f.survivor.handle) ||
		o.Attestation != "none" || o.Timeout != 300000 || len(o.PubKeyCredParams) != 1 || o.PubKeyCredParams[0].Type != "public-key" || o.PubKeyCredParams[0].Alg != -7 ||
		sel.AuthenticatorAttachment != "cross-platform" || sel.ResidentKey != "required" || sel.UserVerification != "required" ||
		!o.ExcludeCredentials.only("revoked primary", "survivor") {
		c.t.Fatalf("unexpected creation options: %d %s", w.Code, w.Body.String())
	}
	return c.issued(w, o.Challenge)
}
func (c *replacementCeremony) register(cookie *http.Cookie, body []byte) *http.Cookie {
	c.t.Helper()
	return c.assertionOptions(call(c.h, c.request("register", cookie, body)), "replacement")
}

// reach runs the ceremony until route is the next step and returns its cookie.
func (c *replacementCeremony) reach(route string) *http.Cookie {
	c.t.Helper()
	if route == "options" {
		return nil
	}
	cookie := c.options()
	if route == "authorize" {
		return cookie
	}
	cookie = c.authorize(cookie, c.body("authorize", cookie.Value, false))
	if route == "register" {
		return cookie
	}
	return c.register(cookie, c.body("register", cookie.Value, false))
}
func (c *replacementCeremony) validBody(route string, cookie *http.Cookie) []byte {
	if cookie == nil {
		return nil
	}
	return c.body(route, cookie.Value, false)
}

var replacementRoutes = []string{"options", "authorize", "register", "finish"}

func TestReplacementCeremony(t *testing.T) {
	c := newReplacementCeremony(t)
	refused := c.request("options", nil, nil)
	refused.Header.Set("Cookie", sessionCookie+"="+randomToken())
	if w := call(c.h, refused); w.Code != 403 || len(w.Result().Cookies()) != 0 {
		t.Fatal("options issued for a foreign session")
	}
	first := c.options()
	second := c.authorize(first, c.body("authorize", first.Value, false))
	third := c.register(second, c.body("register", second.Value, false))
	if first.Value == second.Value || second.Value == third.Value || first.Value == third.Value {
		t.Fatal("challenge reused across steps")
	}
	finish := c.body("finish", third.Value, false)
	w := call(c.h, c.request("finish", third, finish))
	if w.Code != 204 || w.Body.Len() != 0 || !c.f.committed || c.f.locked {
		t.Fatalf("finish status %d committed %v", w.Code, c.f.committed)
	}
	cleared := map[string]bool{}
	for _, k := range w.Result().Cookies() {
		cleared[k.Name] = k.MaxAge < 0 && k.Value == "" && k.Path == "/" && k.Secure && k.HttpOnly
	}
	if len(cleared) != 2 || !cleared[replacementCookie] || !cleared[sessionCookie] {
		t.Fatal("replacement and session cookies not cleared")
	}
	for _, replay := range []struct {
		route  string
		cookie *http.Cookie
		body   []byte
	}{{"authorize", first, c.body("authorize", first.Value, false)}, {"register", second, c.body("register", second.Value, false)}, {"finish", third, finish}} {
		if w := call(c.h, c.request(replay.route, replay.cookie, replay.body)); w.Code != 403 || len(w.Result().Cookies()) != 0 {
			t.Fatalf("%s replay accepted", replay.route)
		}
	}
}

func TestReplacementPreconditionsSkipDatabase(t *testing.T) {
	for _, route := range replacementRoutes {
		for _, name := range []string{"missing csrf", "duplicate csrf", "missing session", "missing origin", "foreign origin", "foreign host", "missing challenge", "options body"} {
			if name == "missing challenge" && route == "options" || name == "options body" && route != "options" {
				continue
			}
			t.Run(route+"/"+name, func(t *testing.T) {
				c := newReplacementCeremony(t)
				cookie := c.reach(route)
				body := c.validBody(route, cookie)
				r := c.request(route, cookie, body)
				status := 403
				switch name {
				case "missing csrf":
					r.Header.Del(csrfHeader)
				case "duplicate csrf":
					r.Header.Add(csrfHeader, c.csrf)
				case "missing session":
					r.Header.Del("Cookie")
					if cookie != nil {
						r.AddCookie(cookie)
					}
				case "missing origin":
					r.Header.Del("Origin")
				case "foreign origin":
					r.Header.Set("Origin", "https://other.localhost")
				case "foreign host":
					r.Host = "other.localhost:8443"
				case "missing challenge":
					r.Header.Del("Cookie")
					r.AddCookie(c.session)
				case "options body":
					r = c.request(route, nil, []byte("{}"))
					status = 400
				}
				before := c.f.calls
				if w := call(c.h, r); w.Code != status || c.f.calls != before || len(w.Result().Cookies()) != 0 {
					t.Fatalf("status %d after %d database calls", w.Code, c.f.calls-before)
				}
				want := 200
				if route == "finish" {
					want = 204
				}
				if w := call(c.h, c.request(route, cookie, body)); w.Code != want {
					t.Fatalf("open challenge lost: %d", w.Code)
				}
			})
		}
	}
}

func TestReplacementRejectConsumesChallenge(t *testing.T) {
	for _, route := range replacementRoutes[1:] {
		for _, name := range []string{"content type", "oversize", "challenge mismatch", "tampered", "other credential", "other handle"} {
			if route == "register" && (name == "other credential" || name == "other handle") {
				continue
			}
			t.Run(route+"/"+name, func(t *testing.T) {
				c := newReplacementCeremony(t)
				cookie := c.reach(route)
				valid := c.validBody(route, cookie)
				body := valid
				switch name {
				case "oversize":
					body = append(bytes.Clone(valid), bytes.Repeat([]byte(" "), 64<<10)...)
				case "challenge mismatch":
					body = c.body(route, randomToken(), false)
				case "tampered":
					body = c.body(route, cookie.Value, true)
				case "other credential", "other handle":
					// Each route's own key signs; only the credential ID or the user handle is foreign.
					ids, signer, handle := []string{"survivor", "replacement"}, c.survivor, make([]byte, 32)
					if route == "finish" {
						ids, signer = []string{"replacement", "survivor"}, c.fresh
					}
					if name == "other credential" {
						ids, handle = ids[1:], c.f.survivor.handle
					}
					body = replacementAssertion(t, signer, cookie.Value, ids[0], handle)
				}
				r := c.request(route, cookie, body)
				if name == "content type" {
					r.Header.Set("Content-Type", "text/plain")
				}
				w := call(c.h, r)
				if w.Code != 403 || c.f.rejected != route || c.f.pending != (replacementRequest{}) || c.f.committed || len(w.Result().Cookies()) != 0 {
					t.Fatalf("status %d rejected %q", w.Code, c.f.rejected)
				}
				if w := call(c.h, c.request(route, cookie, valid)); w.Code != 403 || c.f.committed {
					t.Fatal("consumed challenge accepted")
				}
			})
		}
	}
}

func TestReplacementUnavailable(t *testing.T) {
	for _, tc := range []struct{ route, failAt string }{
		{"options", ""}, {"authorize", ""}, {"register", ""}, {"finish", ""},
		{"options", "options"}, {"authorize", "key"}, {"authorize", "authorize"}, {"register", "register"}, {"finish", "key"}, {"finish", "finish"},
	} {
		t.Run(tc.route+"/"+tc.failAt, func(t *testing.T) {
			c := newReplacementCeremony(t)
			cookie := c.reach(tc.route)
			c.f.failAt, c.f.closeGate = tc.failAt, tc.failAt == ""
			before := c.f.calls
			w := call(c.h, c.request(tc.route, cookie, c.validBody(tc.route, cookie)))
			if w.Code != 503 || c.f.calls == before || len(w.Result().Cookies()) != 0 || c.f.locked {
				t.Fatalf("status %d with %d cookies", w.Code, len(w.Result().Cookies()))
			}
		})
	}
}
