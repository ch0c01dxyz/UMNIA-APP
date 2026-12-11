package main

import (
	"crypto/sha256"
	"encoding/base64"
	"io"
	"net/http"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/protocol/webauthncbor"
	"github.com/go-webauthn/webauthn/protocol/webauthncose"
)

type registration struct {
	challenge     [32]byte
	id, publicKey []byte
	counter       uint32
}

func parseRegistration(body []byte) *registration {
	return parseRegistrationUV(body, true)
}

func parseRegistrationUV(body []byte, requireUV bool) *registration {
	p, err := protocol.ParseCredentialCreationResponseBytes(body)
	if err != nil {
		return nil
	}
	client := p.Response.CollectedClientData
	att := p.Response.AttestationObject
	auth := att.AuthData
	if client.Origin != origin || client.CrossOrigin || client.TopOrigin != "" || att.Format != "none" || att.AttStatement == nil ||
		auth.Flags&(protocol.FlagBackupEligible|protocol.FlagBackupState) != 0 ||
		p.ID != base64.RawURLEncoding.EncodeToString(p.RawID) || !validToken(client.Challenge) {
		return nil
	}
	challenge, err := base64.RawURLEncoding.Strict().DecodeString(client.Challenge)
	if err != nil || len(challenge) != 32 {
		return nil
	}
	params := []protocol.CredentialParameter{{Type: protocol.PublicKeyCredentialType, Algorithm: webauthncose.AlgES256}}
	// Only the challenge digest is retained. finish_registration compares it to
	// the issued digest while consuming the challenge and storing the credential.
	if _, err := p.Verify(client.Challenge, rpID, []string{origin}, nil, nil, protocol.TopOriginExplicitVerificationMode,
		false, requireUV, true, nil, params, protocol.AttestationPolicy{}, protocol.SignaturePolicy{}); err != nil {
		return nil
	}
	key, err := webauthncose.ParsePublicKey(auth.AttData.CredentialPublicKey)
	if err != nil {
		return nil
	}
	ec, ok := key.(webauthncose.EC2PublicKeyData)
	if !ok || ec.Algorithm != int64(webauthncose.AlgES256) || ec.Curve != 1 || len(ec.XCoord) != 32 || len(ec.YCoord) != 32 {
		return nil
	}
	// The validated EC2 struct encodes just the five public key fields in
	// canonical CTAP2 order, making equivalent keys identical across devices.
	cose, err := webauthncbor.Marshal(ec)
	if err != nil {
		return nil
	}
	return &registration{challenge: sha256.Sum256(challenge), id: p.RawID, publicKey: cose, counter: auth.Counter}
}

func (h *handler) finishRegistration(w http.ResponseWriter, r *http.Request, c string) {
	session, ok := sessionDigest(r)
	single, valid := h.store.passwordProfile(r.Context(), c, session)
	if !ok || r.Header.Get("Origin") != origin || r.Header.Get("Content-Type") != "application/json" ||
		!valid {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 64<<10))
	if err != nil {
		http.Error(w, "Invalid registration", http.StatusBadRequest)
		return
	}
	reg := parseRegistrationUV(body, !single)
	if reg == nil {
		http.Error(w, "Invalid registration", http.StatusBadRequest)
		return
	}
	if !h.store.finishRegistration(r.Context(), c, session, reg) {
		http.Error(w, "Recovery denied", http.StatusForbidden)
		return
	}
	if current, err := h.current(); err != nil || current != c {
		http.Error(w, "Recovery unavailable", http.StatusServiceUnavailable)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
