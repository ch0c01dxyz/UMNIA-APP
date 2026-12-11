package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"time"

	"github.com/go-webauthn/webauthn/protocol"
)

func (h *handler) proofOptions(w http.ResponseWriter, r *http.Request, c string, session, challenge [32]byte, selection string) {
	id := h.store.beginProof(r.Context(), c, session, sha256.Sum256(challenge[:]))
	if len(id) == 0 || len(id) > 1023 {
		http.Error(w, "Recovery denied", http.StatusForbidden)
		return
	}
	if current, err := h.current(); err != nil || current != c {
		http.Error(w, "Recovery unavailable", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{
		"challenge": base64.RawURLEncoding.EncodeToString(challenge[:]),
		"rpId":      rpID, "userVerification": selection, "timeout": 300000,
		"allowCredentials": []map[string]string{{"type": "public-key", "id": base64.RawURLEncoding.EncodeToString(id)}},
	})
}

func (h *handler) verifyProof(w http.ResponseWriter, r *http.Request, c string) {
	session, ok := sessionDigest(r)
	single, valid := h.store.passwordProfile(r.Context(), c, session)
	if !ok || r.Header.Get("Origin") != origin || r.Header.Get("Content-Type") != "application/json" || !valid {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 64<<10))
	if err != nil {
		http.Error(w, "Invalid assertion", http.StatusBadRequest)
		return
	}
	p, challenge := parseAssertion(body)
	if p == nil {
		http.Error(w, "Invalid assertion", http.StatusBadRequest)
		return
	}
	digest := sha256.Sum256(challenge)
	// SQL selects the exact issued challenge, session and credential, then
	// rechecks all three when it consumes the verified assertion.
	key, handle := h.store.proofKey(r.Context(), c, session, digest, p.RawID)
	if len(key) == 0 || len(handle) != 32 || (p.Response.UserHandle != nil && !bytes.Equal(handle, p.Response.UserHandle)) {
		http.Error(w, "Recovery denied", http.StatusForbidden)
		return
	}
	err = verifyAssertionUV(p, p.Response.CollectedClientData.Challenge, key, !single)
	if err != nil || !h.store.finishProof(r.Context(), c, session, digest, p.RawID, p.Response.AuthenticatorData.Counter) {
		http.Error(w, "Recovery denied", http.StatusForbidden)
		return
	}
	if current, err := h.current(); err != nil || current != c {
		http.Error(w, "Recovery unavailable", http.StatusServiceUnavailable)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (db database) beginProof(ctx context.Context, c string, session, challenge [32]byte) []byte {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var id []byte
	if db.keyQuery(ctx, c, "SELECT admin_redemption.begin_proof($1::text::uuid,$2,$3)", "SELECT admin_initial.begin_proof($1,$2)", "SELECT admin_account_recovery.begin_proof($1,$2)", session[:], challenge[:]).Scan(&id) != nil {
		return nil
	}
	return id
}

func (db database) proofKey(ctx context.Context, c string, session, challenge [32]byte, id []byte) ([]byte, []byte) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var key, handle []byte
	err := db.keyQuery(ctx, c, "SELECT public_key_cose,user_handle FROM admin_redemption.proof_key($1::text::uuid,$2,$3,$4)", "SELECT public_key_cose,user_handle FROM admin_initial.proof_key($1,$2,$3)", "SELECT public_key_cose,user_handle FROM admin_account_recovery.proof_key($1,$2,$3)",
		session[:], challenge[:], id).Scan(&key, &handle)
	if err != nil {
		return nil, nil
	}
	return key, handle
}

func (db database) finishProof(ctx context.Context, c string, session, challenge [32]byte, id []byte, count uint32) bool {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var accepted bool
	err := db.keyQuery(ctx, c, "SELECT admin_redemption.finish_proof($1::text::uuid,$2,$3,$4,$5)", "SELECT admin_initial.finish_proof($1,$2,$3,$4)", "SELECT admin_account_recovery.finish_proof($1,$2,$3,$4)",
		session[:], challenge[:], id, int64(count)).Scan(&accepted)
	return err == nil && accepted
}

func parseAssertion(body []byte) (*protocol.ParsedCredentialAssertionData, []byte) {
	p, err := protocol.ParseCredentialRequestResponseBytes(body)
	if err != nil {
		return nil, nil
	}
	client := p.Response.CollectedClientData
	auth := p.Response.AuthenticatorData
	challenge, err := base64.RawURLEncoding.Strict().DecodeString(client.Challenge)
	if err != nil || len(challenge) != 32 || client.Challenge != base64.RawURLEncoding.EncodeToString(challenge) ||
		len(p.RawID) == 0 || len(p.RawID) > 1023 || p.ID != base64.RawURLEncoding.EncodeToString(p.RawID) ||
		client.Origin != origin || client.CrossOrigin || client.TopOrigin != "" ||
		auth.Flags&(protocol.FlagBackupEligible|protocol.FlagBackupState|protocol.FlagAttestedCredentialData) != 0 {
		return nil, nil
	}
	return p, challenge
}

func verifyAssertion(p *protocol.ParsedCredentialAssertionData, challenge string, key []byte) error {
	return verifyAssertionUV(p, challenge, key, true)
}

func verifyAssertionUV(p *protocol.ParsedCredentialAssertionData, challenge string, key []byte, requireUV bool) error {
	return p.Verify(challenge, rpID, "", []string{origin}, nil, nil, protocol.TopOriginExplicitVerificationMode, false, requireUV, true, key, protocol.SignaturePolicy{})
}
