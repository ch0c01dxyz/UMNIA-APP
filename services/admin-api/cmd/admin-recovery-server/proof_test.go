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
	"net/http/httptest"
	"testing"

	"github.com/go-webauthn/webauthn/protocol/webauthncbor"
)

func (s *testStore) beginProof(ctx context.Context, c string, session, challenge [32]byte) []byte {
	if !s.valid(ctx, c, session) || s.verified {
		return nil
	}
	s.proofChallenge = challenge
	return []byte("primary")
}
func (s *testStore) proofKey(ctx context.Context, c string, session, challenge [32]byte, id []byte) ([]byte, []byte) {
	if !s.valid(ctx, c, session) || challenge != s.proofChallenge || string(id) != "primary" || s.verified {
		return nil, nil
	}
	handle := sha256.Sum256([]byte("fixture user"))
	return s.key, handle[:]
}
func (s *testStore) finishProof(ctx context.Context, c string, session, challenge [32]byte, id []byte, count uint32) bool {
	key, _ := s.proofKey(ctx, c, session, challenge, id)
	if key == nil || count != 1 {
		return false
	}
	s.verified = true
	if s.afterCommit != nil {
		s.afterCommit()
	}
	return true
}

func TestProof(t *testing.T) {
	private, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	key, err := webauthncbor.Marshal(map[int]any{1: 2, 3: -7, -1: 1, -2: private.X.FillBytes(make([]byte, 32)), -3: private.Y.FillBytes(make([]byte, 32))})
	if err != nil {
		t.Fatal(err)
	}
	b64 := base64.RawURLEncoding.EncodeToString
	for _, tc := range []struct {
		name   string
		status int
	}{
		{"valid", 204}, {"absent handle", 204}, {"wrong handle", 403}, {"unknown key", 403}, {"bad signature", 403},
		{"no UV", 403}, {"no UP", 403}, {"wrong RP", 403}, {"wrong type", 403}, {"foreign origin", 400}, {"backup", 400},
		{"stale", 403}, {"changed case", 503}, {"replay", 403},
	} {
		t.Run(tc.name, func(t *testing.T) {
			token := randomToken()
			s := &testStore{used: true, caseID: "case", session: sha256.Sum256([]byte(token)), key: key}
			h := &handler{current: func() (string, error) { return s.caseID, nil }, store: s}
			post := func(path string, body []byte) *httptest.ResponseRecorder {
				r := httptest.NewRequest("POST", origin+path, bytes.NewReader(body))
				r.RemoteAddr = "127.0.0.1:1234"
				r.Header.Set("Origin", origin)
				r.Header.Set("Authorization", "Bearer "+token)
				r.Header.Set("Content-Type", "application/json")
				return call(h, r)
			}
			options := post("/proof/options", nil)
			var opts struct {
				Challenge, RPID, UserVerification string
				AllowCredentials                  []struct{ Type, ID string }
				Timeout                           int
			}
			if options.Code != 200 || json.Unmarshal(options.Body.Bytes(), &opts) != nil || len(opts.AllowCredentials) != 1 ||
				opts.AllowCredentials[0].Type != "public-key" || opts.AllowCredentials[0].ID != b64([]byte("primary")) || opts.UserVerification != "required" || opts.RPID != rpID || opts.Timeout != 300000 || !validToken(opts.Challenge) {
				t.Fatal("incorrect scoped proof options")
			}
			client := map[string]string{"challenge": opts.Challenge, "type": "webauthn.get", "origin": origin}
			rp, flags, id := rpID, byte(5), "primary"
			handle := sha256.Sum256([]byte("fixture user"))
			switch tc.name {
			case "wrong handle":
				handle[0] ^= 1
			case "unknown key":
				id = "other"
			case "wrong type":
				client["type"] = "webauthn.create"
			case "foreign origin":
				client["origin"] = "https://other.localhost"
			case "wrong RP":
				rp = "other.localhost"
			case "no UV":
				flags &^= 4
			case "no UP":
				flags &^= 1
			case "backup":
				flags |= 8
			case "stale":
				s.proofChallenge = [32]byte{}
			case "changed case":
				s.afterCommit = func() { s.caseID = "next" }
			}
			cd, err := json.Marshal(client)
			if err != nil {
				t.Fatal(err)
			}
			rph := sha256.Sum256([]byte(rp))
			auth := binary.BigEndian.AppendUint32(append(rph[:], flags), 1)
			hash := sha256.Sum256(cd)
			message := sha256.Sum256(append(bytes.Clone(auth), hash[:]...))
			sig, err := ecdsa.SignASN1(rand.Reader, private, message[:])
			if err != nil {
				t.Fatal(err)
			}
			if tc.name == "bad signature" {
				sig[len(sig)-1] ^= 1
			}
			response := map[string]string{"authenticatorData": b64(auth), "clientDataJSON": b64(cd), "signature": b64(sig)}
			if tc.name != "absent handle" {
				response["userHandle"] = b64(handle[:])
			}
			body, err := json.Marshal(map[string]any{"type": "public-key", "id": b64([]byte(id)), "rawId": b64([]byte(id)), "response": response})
			if err != nil {
				t.Fatal(err)
			}
			if tc.name == "replay" && post("/proof/finish", body).Code != 204 {
				t.Fatal("setup assertion failed")
			}
			if got := post("/proof/finish", body).Code; got != tc.status {
				t.Fatalf("got %d, want %d", got, tc.status)
			}
			if tc.status != 204 && tc.name != "changed case" && tc.name != "replay" && s.verified {
				t.Fatal("invalid assertion was committed")
			}
		})
	}
}
