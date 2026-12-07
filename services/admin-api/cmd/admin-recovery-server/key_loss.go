package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/jackc/pgx/v5"
)

const keyLossCookie = "__Host-umnia_admin_keyloss"

type keyLossRequest struct{ session, csrf, challenge [32]byte }
type keyLossCredential struct {
	key, handle []byte
	version     int64
}
type keyLossStore interface {
	beginKeyLoss(context.Context, keyLossRequest) ([]byte, error)
	keyLossKey(context.Context, keyLossRequest, []byte) (keyLossCredential, error)
	finishKeyLoss(context.Context, keyLossRequest, []byte, *keyLossCredential, uint32) (bool, error)
}

func (db signinDatabase) beginKeyLoss(ctx context.Context, p keyLossRequest) ([]byte, error) {
	var id []byte
	err := db.pool.QueryRow(ctx, "SELECT admin_signin.begin_key_loss($1,$2,$3)", p.session[:], p.csrf[:], p.challenge[:]).Scan(&id)
	return id, err
}
func (db signinDatabase) keyLossKey(ctx context.Context, p keyLossRequest, id []byte) (keyLossCredential, error) {
	var k keyLossCredential
	err := db.pool.QueryRow(ctx, "SELECT public_key_cose,user_handle,authorization_version FROM admin_signin.key_loss_key($1,$2,$3,$4)", p.session[:], p.csrf[:], p.challenge[:], id).Scan(&k.key, &k.handle, &k.version)
	if errors.Is(err, pgx.ErrNoRows) {
		return keyLossCredential{}, nil
	}
	return k, err
}
func (db signinDatabase) finishKeyLoss(ctx context.Context, p keyLossRequest, id []byte, k *keyLossCredential, count uint32) (bool, error) {
	var key []byte
	var version, newCount *int64
	if k != nil {
		key = k.key
		version = &k.version
		n := int64(count)
		newCount = &n
	}
	var ok bool
	err := db.pool.QueryRow(ctx, "SELECT admin_signin.finish_key_loss($1,$2,$3,$4,$5,$6,$7)", p.session[:], p.csrf[:], p.challenge[:], id, key, version, newCount).Scan(&ok)
	return ok, err
}
func (s *signinService) keyLoss(ctx context.Context, w http.ResponseWriter, r *http.Request, normal func() bool) {
	session := cookieValue(r, sessionCookie)
	csrf := r.Header.Get(csrfHeader)
	if session == "" || len(r.Header.Values(csrfHeader)) != 1 || !canonicalToken(csrf) {
		denied(w)
		return
	}
	p := keyLossRequest{session: sha256.Sum256([]byte(session)), csrf: sha256.Sum256([]byte(csrf))}
	if r.URL.Path == "/auth/key-loss/options" {
		token := randomToken()
		raw, _ := base64.RawURLEncoding.DecodeString(token)
		p.challenge = sha256.Sum256(raw)
		id, err := s.db.beginKeyLoss(ctx, p)
		if err != nil {
			unavailable(w)
			return
		}
		if len(id) == 0 || len(id) > 1023 {
			denied(w)
			return
		}
		if !normal() {
			return
		}
		setSecureCookie(w, keyLossCookie, token, 300)
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"rpId": rpID, "userVerification": "required", "timeout": 300000, "challenge": token, "allowCredentials": []map[string]string{{"type": "public-key", "id": base64.RawURLEncoding.EncodeToString(id)}}})
		return
	}
	token := cookieValue(r, keyLossCookie)
	if token == "" {
		denied(w)
		return
	}
	raw, _ := base64.RawURLEncoding.DecodeString(token)
	p.challenge = sha256.Sum256(raw)
	var id []byte
	reject := func() {
		_, err := s.db.finishKeyLoss(ctx, p, id, nil, 0)
		if err != nil {
			unavailable(w)
			return
		}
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
	if assertion == nil || !bytes.Equal(raw, challenge) {
		reject()
		return
	}
	id = assertion.RawID
	k, err := s.db.keyLossKey(ctx, p, id)
	if err != nil {
		unavailable(w)
		return
	}
	if len(k.key) == 0 || len(k.handle) != 32 || (assertion.Response.UserHandle != nil && !bytes.Equal(k.handle, assertion.Response.UserHandle)) || verifyAssertion(assertion, token, k.key) != nil {
		reject()
		return
	}
	ok, err := s.db.finishKeyLoss(ctx, p, id, &k, assertion.Response.AuthenticatorData.Counter)
	if err != nil {
		unavailable(w)
		return
	}
	if !ok {
		denied(w)
		return
	}
	if !normal() {
		return
	}
	setSecureCookie(w, keyLossCookie, "", -1)
	setSecureCookie(w, sessionCookie, "", -1)
	w.WriteHeader(http.StatusNoContent)
}
