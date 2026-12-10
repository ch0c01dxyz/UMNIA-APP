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
	"strings"

	"github.com/jackc/pgx/v5"
)

const replacementCookie = "__Host-umnia_admin_replacement"
const replacementPrefix = "/auth/replacement/"
const replacementMaxAge = 300
const replacementBodyLimit = 64 << 10
const maxCredentialID = 1023

type replacementRequest struct{ session, csrf, challenge [32]byte }
type replacementCredential struct {
	key, handle []byte
	version     int64
}
type replacementStore interface {
	beginReplacement(context.Context, replacementRequest) ([]byte, error)
	replacementKey(context.Context, replacementRequest, []byte) (replacementCredential, error)
	authorizeReplacement(context.Context, replacementRequest, []byte, *replacementCredential, uint32, []byte) ([]byte, [][]byte, error)
	registerReplacement(context.Context, replacementRequest, *registration, []byte) (bool, error)
	finishReplacement(context.Context, replacementRequest, []byte, *replacementCredential, uint32) (bool, error)
}

// replacementProof is a verified assertion; id is kept even when verification fails so
// the reject call reports the credential the browser claimed, as key loss does.
type replacementProof struct {
	id    []byte
	key   replacementCredential
	count uint32
}

func (db signinDatabase) beginReplacement(ctx context.Context, p replacementRequest) ([]byte, error) {
	var id []byte
	err := db.pool.QueryRow(ctx, "SELECT admin_signin.begin_key_replacement($1,$2,$3)", p.session[:], p.csrf[:], p.challenge[:]).Scan(&id)
	return id, err
}
func (db signinDatabase) replacementKey(ctx context.Context, p replacementRequest, id []byte) (replacementCredential, error) {
	var k replacementCredential
	err := db.pool.QueryRow(ctx, "SELECT public_key_cose,user_handle,authorization_version FROM admin_signin.replacement_key($1,$2,$3,$4)", p.session[:], p.csrf[:], p.challenge[:], id).Scan(&k.key, &k.handle, &k.version)
	if errors.Is(err, pgx.ErrNoRows) {
		return replacementCredential{}, nil
	}
	return k, err
}

// replacementArgs maps a nil credential to SQL NULLs so the function consumes and audits.
func replacementArgs(k *replacementCredential, count uint32) ([]byte, *int64, *int64) {
	if k == nil {
		return nil, nil, nil
	}
	n := int64(count)
	return k.key, &k.version, &n
}
func (db signinDatabase) authorizeReplacement(ctx context.Context, p replacementRequest, id []byte, k *replacementCredential, count uint32, next []byte) ([]byte, [][]byte, error) {
	key, version, newCount := replacementArgs(k, count)
	var handle []byte
	var exclude [][]byte
	err := db.pool.QueryRow(ctx, "SELECT user_handle,exclude_ids FROM admin_signin.authorize_key_replacement($1,$2,$3,$4,$5,$6,$7,$8)",
		p.session[:], p.csrf[:], p.challenge[:], id, key, version, newCount, next).Scan(&handle, &exclude)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil, nil
	}
	return handle, exclude, err
}
func (db signinDatabase) registerReplacement(ctx context.Context, p replacementRequest, reg *registration, next []byte) (bool, error) {
	var id, key []byte
	var count *int64
	if reg != nil {
		id, key = reg.id, reg.publicKey
		n := int64(reg.counter)
		count = &n
	}
	var ok bool
	err := db.pool.QueryRow(ctx, "SELECT admin_signin.register_key_replacement($1,$2,$3,$4,$5,$6,$7)", p.session[:], p.csrf[:], p.challenge[:], id, key, count, next).Scan(&ok)
	return ok, err
}
func (db signinDatabase) finishReplacement(ctx context.Context, p replacementRequest, id []byte, k *replacementCredential, count uint32) (bool, error) {
	key, version, newCount := replacementArgs(k, count)
	var ok bool
	err := db.pool.QueryRow(ctx, "SELECT admin_signin.finish_key_replacement($1,$2,$3,$4,$5,$6,$7)", p.session[:], p.csrf[:], p.challenge[:], id, key, version, newCount).Scan(&ok)
	return ok, err
}

// replacement serves POST /auth/replacement/{options,authorize,register,finish}.
// Session and CSRF are checked before any database call; once a step has read its
// challenge cookie every rejection still reaches SQL so the row is consumed and audited.
func (s *signinService) replacement(ctx context.Context, w http.ResponseWriter, r *http.Request, normal func() bool) {
	step := strings.TrimPrefix(r.URL.Path, replacementPrefix)
	if step != "options" && step != "authorize" && step != "register" && step != "finish" {
		http.NotFound(w, r)
		return
	}
	if step == "options" && (r.ContentLength != 0 || len(r.TransferEncoding) != 0) {
		http.Error(w, "Unexpected body", http.StatusBadRequest)
		return
	}
	p, ok := replacementSession(r)
	if !ok {
		denied(w)
		return
	}
	if step == "options" {
		s.replacementOptions(ctx, w, p, normal)
		return
	}
	token := cookieValue(r, replacementCookie)
	if token == "" {
		denied(w)
		return
	}
	raw, _ := base64.RawURLEncoding.DecodeString(token) // cookieValue checked canonical form
	p.challenge = sha256.Sum256(raw)
	switch step {
	case "authorize":
		s.replacementAuthorize(ctx, w, r, p, raw, normal)
	case "register":
		s.replacementRegister(ctx, w, r, p, normal)
	default:
		s.replacementFinish(ctx, w, r, p, raw, normal)
	}
}
func replacementSession(r *http.Request) (replacementRequest, bool) {
	session := cookieValue(r, sessionCookie)
	csrf := r.Header.Get(csrfHeader)
	if session == "" || len(r.Header.Values(csrfHeader)) != 1 || !canonicalToken(csrf) {
		return replacementRequest{}, false
	}
	return replacementRequest{session: sha256.Sum256([]byte(session)), csrf: sha256.Sum256([]byte(csrf))}, true
}

// nextReplacementChallenge returns the cookie token and the digest the store records.
func nextReplacementChallenge() (string, [32]byte) {
	token := randomToken()
	raw, _ := base64.RawURLEncoding.DecodeString(token)
	return token, sha256.Sum256(raw)
}
func readReplacementBody(w http.ResponseWriter, r *http.Request) ([]byte, bool) {
	if len(r.Header.Values("Content-Type")) != 1 || r.Header.Get("Content-Type") != "application/json" {
		return nil, false
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, replacementBodyLimit))
	return body, err == nil
}

// refuse finishes a reject path once the step's SQL function has consumed the row.
func refuse(w http.ResponseWriter, err error) {
	if err != nil {
		unavailable(w)
		return
	}
	denied(w)
}
func issueReplacement(w http.ResponseWriter, token string, options map[string]any) {
	setSecureCookie(w, replacementCookie, token, replacementMaxAge)
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(options)
}
func replacementAssertionOptions(token string, id []byte) map[string]any {
	return map[string]any{"rpId": rpID, "userVerification": "required", "timeout": 300000, "challenge": token,
		"allowCredentials": []map[string]string{{"type": "public-key", "id": base64.RawURLEncoding.EncodeToString(id)}}}
}
func replacementCreationOptions(token string, handle []byte, exclude [][]byte) map[string]any {
	userID := base64.RawURLEncoding.EncodeToString(handle)
	excluded := make([]map[string]string, 0, len(exclude))
	for _, id := range exclude {
		excluded = append(excluded, map[string]string{"type": "public-key", "id": base64.RawURLEncoding.EncodeToString(id)})
	}
	return map[string]any{
		"rp":               map[string]string{"id": rpID, "name": "UMNIA Admin"},
		"user":             map[string]string{"id": userID, "name": userID, "displayName": "UMNIA Admin"},
		"challenge":        token,
		"pubKeyCredParams": []map[string]any{{"type": "public-key", "alg": -7}},
		"timeout":          300000,
		"attestation":      "none",
		"authenticatorSelection": map[string]string{
			"authenticatorAttachment": "cross-platform",
			"residentKey":             "required",
			"userVerification":        "required",
		},
		"excludeCredentials": excluded,
	}
}
func (s *signinService) replacementOptions(ctx context.Context, w http.ResponseWriter, p replacementRequest, normal func() bool) {
	token, digest := nextReplacementChallenge()
	p.challenge = digest
	id, err := s.db.beginReplacement(ctx, p)
	if err != nil {
		unavailable(w)
		return
	}
	if len(id) == 0 || len(id) > maxCredentialID {
		denied(w)
		return
	}
	if !normal() {
		return
	}
	issueReplacement(w, token, replacementAssertionOptions(token, id))
}

// proveReplacement verifies an assertion over the cookie challenge with the key SQL holds
// for the open row. valid false means reject; a non-nil error means the store failed.
func (s *signinService) proveReplacement(ctx context.Context, w http.ResponseWriter, r *http.Request, p replacementRequest, raw []byte) (replacementProof, bool, error) {
	body, ok := readReplacementBody(w, r)
	if !ok {
		return replacementProof{}, false, nil
	}
	assertion, challenge := parseAssertion(body)
	if assertion == nil || !bytes.Equal(raw, challenge) {
		return replacementProof{}, false, nil
	}
	proof := replacementProof{id: assertion.RawID, count: assertion.Response.AuthenticatorData.Counter}
	k, err := s.db.replacementKey(ctx, p, proof.id)
	if err != nil {
		return proof, false, err
	}
	handle := assertion.Response.UserHandle
	if len(k.key) == 0 || len(k.handle) != 32 || (handle != nil && !bytes.Equal(k.handle, handle)) ||
		verifyAssertion(assertion, base64.RawURLEncoding.EncodeToString(raw), k.key) != nil {
		return proof, false, nil
	}
	proof.key = k
	return proof, true, nil
}
func (s *signinService) replacementAuthorize(ctx context.Context, w http.ResponseWriter, r *http.Request, p replacementRequest, raw []byte, normal func() bool) {
	proof, valid, err := s.proveReplacement(ctx, w, r, p, raw)
	if err != nil {
		unavailable(w)
		return
	}
	if !valid {
		_, _, err := s.db.authorizeReplacement(ctx, p, proof.id, nil, 0, nil)
		refuse(w, err)
		return
	}
	token, next := nextReplacementChallenge()
	handle, exclude, err := s.db.authorizeReplacement(ctx, p, proof.id, &proof.key, proof.count, next[:])
	if err != nil {
		unavailable(w)
		return
	}
	if len(handle) != 32 {
		denied(w)
		return
	}
	if !normal() {
		return
	}
	issueReplacement(w, token, replacementCreationOptions(token, handle, exclude))
}
func (s *signinService) replacementRegister(ctx context.Context, w http.ResponseWriter, r *http.Request, p replacementRequest, normal func() bool) {
	var reg *registration
	if body, ok := readReplacementBody(w, r); ok {
		reg = parseRegistration(body)
	}
	// parseRegistration verifies against the client's own challenge; bind it to the cookie here.
	if reg == nil || reg.challenge != p.challenge {
		_, err := s.db.registerReplacement(ctx, p, nil, nil)
		refuse(w, err)
		return
	}
	token, next := nextReplacementChallenge()
	ok, err := s.db.registerReplacement(ctx, p, reg, next[:])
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
	issueReplacement(w, token, replacementAssertionOptions(token, reg.id))
}
func (s *signinService) replacementFinish(ctx context.Context, w http.ResponseWriter, r *http.Request, p replacementRequest, raw []byte, normal func() bool) {
	proof, valid, err := s.proveReplacement(ctx, w, r, p, raw)
	if err != nil {
		unavailable(w)
		return
	}
	if !valid {
		_, err := s.db.finishReplacement(ctx, p, proof.id, nil, 0)
		refuse(w, err)
		return
	}
	ok, err := s.db.finishReplacement(ctx, p, proof.id, &proof.key, proof.count)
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
	setSecureCookie(w, replacementCookie, "", -1)
	setSecureCookie(w, sessionCookie, "", -1)
	w.WriteHeader(http.StatusNoContent)
}
