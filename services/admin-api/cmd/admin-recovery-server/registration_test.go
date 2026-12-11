package main

import (
	"bytes"
	"crypto/ecdh"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-webauthn/webauthn/protocol/webauthncbor"
)

func TestFinishRegistration(t *testing.T) {
	challenge := make([]byte, 32)
	rand.Read(challenge)
	priv, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	point := priv.PublicKey().Bytes()
	token := randomToken()
	id := []byte("public credential ID")
	b64 := base64.RawURLEncoding.EncodeToString
	for _, tc := range []struct {
		name   string
		status int
	}{
		{"success", 204}, {"replay", 403}, {"changed case", 503}, {"stale challenge", 403}, {"foreign origin", 400}, {"cross-origin", 400},
		{"wrong RP", 400}, {"wrong ceremony", 400}, {"no UV", 400}, {"no UP", 400}, {"CTAP1 presence", 204}, {"CTAP1 missing presence", 400},
		{"backup eligible", 400}, {"backup state", 400}, {"invalid point", 400}, {"wrong algorithm", 400}, {"mismatched ID", 400},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := map[string]any{"origin": origin, "challenge": b64(challenge), "type": "webauthn.create"}
			key := map[int]any{1: 2, 3: -7, -1: 1, -2: point[1:33], -3: point[33:]}
			rp := rpID
			flags := byte(0x45)
			rawID := id
			switch tc.name {
			case "foreign origin":
				client["origin"] = "https://other.localhost"
			case "cross-origin":
				client["crossOrigin"] = true
			case "wrong RP":
				rp = "other.localhost"
			case "wrong ceremony":
				client["type"] = "webauthn.get"
			case "CTAP1 missing presence":
				flags &^= 5
			case "no UV", "CTAP1 presence":
				flags &^= 4
			case "no UP":
				flags &^= 1
			case "backup eligible":
				flags |= 8
			case "backup state":
				flags |= 16
			case "invalid point":
				key[-2] = make([]byte, 32)
				key[-3] = make([]byte, 32)
			case "wrong algorithm":
				key[3] = -35
			case "mismatched ID":
				rawID = []byte("other ID")
			}
			rawKey, err := webauthncbor.Marshal(key)
			if err != nil {
				t.Fatal(err)
			}
			rpHash := sha256.Sum256([]byte(rp))
			auth := append(rpHash[:], flags)
			auth = binary.BigEndian.AppendUint32(auth, 2)
			auth = append(auth, make([]byte, 16)...)
			auth = binary.BigEndian.AppendUint16(auth, uint16(len(id)))
			auth = append(auth, id...)
			auth = append(auth, rawKey...)
			obj, err := webauthncbor.Marshal(map[string]any{"fmt": "none", "authData": auth, "attStmt": map[string]any{}})
			if err != nil {
				t.Fatal(err)
			}
			cd, err := json.Marshal(client)
			if err != nil {
				t.Fatal(err)
			}
			body, err := json.Marshal(map[string]any{"type": "public-key", "id": b64(rawID), "rawId": b64(rawID), "response": map[string]string{"clientDataJSON": b64(cd), "attestationObject": b64(obj)}})
			if err != nil {
				t.Fatal(err)
			}
			s := &testStore{single: strings.HasPrefix(tc.name, "CTAP1"), used: true, caseID: "fixture", session: sha256.Sum256([]byte(token)), challenge: sha256.Sum256(challenge)}
			if tc.name == "stale challenge" {
				s.challenge = [32]byte{}
			}
			h := &handler{current: func() (string, error) { return s.caseID, nil }, store: s}
			if tc.name == "changed case" {
				s.afterCommit = func() { s.caseID = "next" }
			}
			post := func() int {
				r := httptest.NewRequest("POST", origin+"/registration/finish", bytes.NewReader(body))
				r.RemoteAddr = "127.0.0.1:43120"
				r.Header.Set("Authorization", "Bearer "+token)
				r.Header.Set("Content-Type", "application/json")
				r.Header.Set("Origin", origin)
				return call(h, r).Code
			}
			if tc.name == "replay" && post() != 204 {
				t.Fatal("first attempt must succeed")
			}
			if got := post(); got != tc.status {
				t.Fatalf("status %d, want %d", got, tc.status)
			}
			if tc.name == "success" {
				reg := parseRegistration(body)
				if reg == nil || reg.counter != 2 || !bytes.Equal(reg.id, id) || !bytes.Equal(reg.publicKey, rawKey) {
					t.Fatal("incorrect normalized credential")
				}
			}
		})
	}
}
