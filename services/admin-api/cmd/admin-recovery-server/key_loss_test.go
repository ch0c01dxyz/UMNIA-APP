package main

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"testing"

	"github.com/go-webauthn/webauthn/protocol/webauthncbor"
)

type keyLossFixture struct {
	session, csrf       [32]byte
	pending             keyLossRequest
	credential          keyLossCredential
	locked              bool
	committed, consumed bool
}

func (f *keyLossFixture) beginKeyLoss(_ context.Context, p keyLossRequest) ([]byte, error) {
	if !f.locked {
		return nil, errors.New("missing transition guard")
	}
	if p.session != f.session || p.csrf != f.csrf || f.committed {
		return nil, nil
	}
	f.pending = p
	return []byte("primary"), nil
}
func (f *keyLossFixture) keyLossKey(_ context.Context, p keyLossRequest, id []byte) (keyLossCredential, error) {
	if !f.locked {
		return keyLossCredential{}, errors.New("missing transition guard")
	}
	if p != f.pending || string(id) != "primary" {
		return keyLossCredential{}, nil
	}
	return f.credential, nil
}
func (f *keyLossFixture) finishKeyLoss(_ context.Context, p keyLossRequest, id []byte, k *keyLossCredential, count uint32) (bool, error) {
	if !f.locked {
		return false, errors.New("missing transition guard")
	}
	if p != f.pending {
		return false, nil
	}
	f.pending = keyLossRequest{}
	f.consumed = true
	if k == nil || k.version != f.credential.version || !bytes.Equal(k.key, f.credential.key) || string(id) != "primary" || count != 1 {
		return false, nil
	}
	f.committed = true
	return true, nil
}

func TestKeyLossRequiresSessionCredential(t *testing.T) {
	private, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	key, err := webauthncbor.Marshal(map[int]any{1: 2, 3: -7, -1: 1, -2: private.X.FillBytes(make([]byte, 32)), -3: private.Y.FillBytes(make([]byte, 32))})
	if err != nil {
		t.Fatal(err)
	}
	handle := sha256.Sum256([]byte("fixture user"))
	for _, tc := range []struct {
		name   string
		status int
	}{
		{"verified", 204}, {"omitted handle", 204}, {"null handle", 204}, {"empty handle", 403}, {"other handle", 403}, {"other credential", 403}, {"missing UV", 403}, {"backup eligible", 403}, {"malformed", 403}, {"bad signature", 403}, {"stale challenge", 403}, {"foreign origin", 403}, {"missing csrf", 403}, {"wrong session", 403}, {"gate closed", 503},
	} {
		t.Run(tc.name, func(t *testing.T) {
			session := &http.Cookie{Name: sessionCookie, Value: randomToken()}
			csrf := csrfToken(session.Value)
			f := &keyLossFixture{session: sha256.Sum256([]byte(session.Value)), csrf: sha256.Sum256([]byte(csrf)), credential: keyLossCredential{key: key, handle: handle[:], version: 2}}
			normal := true
			h := &handler{signin: &signinService{db: &signinFixture{keyLossStore: f}}, readNormal: func() (io.Closer, error) {
				if !normal {
					return nil, errors.New("restore")
				}
				f.locked = true
				return closeFunc(func() error { f.locked = false; return nil }), nil
			}, current: func() (string, error) { return "", nil }}
			options := func() *http.Request {
				r := signinRequest("POST", "/auth/key-loss/options", nil, session)
				r.Header.Set(csrfHeader, csrf)
				return r
			}
			w := call(h, options())
			var o struct {
				Challenge, UserVerification, RpID string
				AllowCredentials                  []struct{ Type, ID string }
			}
			if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &o) != nil || o.UserVerification != "required" || o.RpID != rpID || !canonicalToken(o.Challenge) || len(o.AllowCredentials) != 1 || o.AllowCredentials[0].Type != "public-key" || o.AllowCredentials[0].ID != base64.RawURLEncoding.EncodeToString([]byte("primary")) {
				t.Fatal("unexpected scoped options")
			}
			cookie := w.Result().Cookies()[0]
			if cookie.Name != keyLossCookie || !cookie.Secure || !cookie.HttpOnly || cookie.Path != "/" || cookie.Value != o.Challenge {
				t.Fatal("invalid marker cookie")
			}
			flags := byte(5)
			userHandle := handle[:]
			challenge := o.Challenge
			signer := private
			switch tc.name {
			case "omitted handle", "null handle":
				userHandle = nil
			case "empty handle":
				userHandle = []byte{}
			case "other handle":
				userHandle = make([]byte, 32)
			case "backup eligible":
				flags |= 8
			case "missing UV":
				flags &^= 4
			case "bad signature":
				signer, err = ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
				if err != nil {
					t.Fatal(err)
				}
			case "stale challenge":
				challenge = randomToken()
			}
			body := assertionForLogin(t, signer, challenge, flags, userHandle)
			if tc.name == "other credential" || tc.name == "null handle" {
				var v map[string]any
				if err := json.Unmarshal(body, &v); err != nil {
					t.Fatal(err)
				}
				if tc.name == "other credential" {
					id := base64.RawURLEncoding.EncodeToString([]byte("spare"))
					v["id"], v["rawId"] = id, id
				} else {
					v["response"].(map[string]any)["userHandle"] = nil
				}
				body, err = json.Marshal(v)
				if err != nil {
					t.Fatal(err)
				}
			}
			if tc.name == "malformed" {
				body = []byte("!")
			}
			if tc.name == "wrong session" {
				session = &http.Cookie{Name: sessionCookie, Value: randomToken()}
			}
			r := signinRequest("POST", "/auth/key-loss/finish", body, session, cookie)
			r.Header.Set("Content-Type", "application/json")
			r.Header.Set(csrfHeader, csrf)
			switch tc.name {
			case "missing csrf":
				r.Header.Del(csrfHeader)
			case "foreign origin":
				r.Header.Set("Origin", "https://other.localhost")
			case "gate closed":
				normal = false
			}
			w = call(h, r)
			if w.Code != tc.status || f.committed != (tc.status == 204) || f.locked {
				t.Fatalf("status %d committed %v", w.Code, f.committed)
			}
			if tc.status == 204 {
				cleared := false
				for _, c := range w.Result().Cookies() {
					if c.Name == sessionCookie && c.MaxAge < 0 {
						cleared = true
					}
				}
				if !cleared {
					t.Fatal("session cookie not cleared")
				}
				replay := signinRequest("POST", "/auth/key-loss/finish", body, session, cookie)
				replay.Header = r.Header.Clone()
				if w := call(h, replay); w.Code != 403 {
					t.Fatal("accepted replay")
				}
			} else if len(w.Result().Cookies()) != 0 {
				t.Fatal("cleared live cookie on failure")
			}
			expectConsumption := tc.name != "foreign origin" && tc.name != "missing csrf" && tc.name != "wrong session" && tc.name != "gate closed"
			if f.consumed != expectConsumption {
				t.Fatalf("consumption %v", f.consumed)
			}
		})
	}
}
