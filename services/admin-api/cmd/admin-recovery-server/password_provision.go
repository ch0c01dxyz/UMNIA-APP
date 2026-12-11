package main

import (
	"context"
	"io"
	"net/http"
	"time"

	"github.com/ch0c01dxyz/umnia/services/admin-api/internal/adminpassword"
)

func (db database) passwordProfile(ctx context.Context, c string, session [32]byte) (bool, bool) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var single bool
	err := db.keyQuery(ctx, c, "SELECT admin_redemption.password_profile($1::text::uuid,$2)", "SELECT admin_initial.password_profile($1)", "SELECT true WHERE admin_account_recovery.principal($1) IS NOT NULL", session[:]).Scan(&single)
	return single, err == nil
}

func (db database) setPassword(ctx context.Context, c string, session [32]byte, encoded string) bool {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var accepted bool
	err := db.keyQuery(ctx, c, "SELECT admin_redemption.set_password_key($1::text::uuid,$2,$3)", "SELECT admin_initial.activate_password_key($1,$2)", "SELECT admin_account_recovery.activate($1,$2)", session[:], encoded).Scan(&accepted)
	return err == nil && accepted
}

func (h *handler) setPassword(w http.ResponseWriter, r *http.Request, c string) {
	session, ok := sessionDigest(r)
	if !ok || len(r.Header.Values("Authorization")) != 1 || len(r.Header.Values("Origin")) != 1 || r.Header.Get("Origin") != origin || len(r.Header.Values("Content-Type")) != 1 || r.Header.Get("Content-Type") != "text/plain" {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}
	single, valid := h.store.passwordProfile(r.Context(), c, session)
	if !valid || !single {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 512))
	if err != nil {
		http.Error(w, "Invalid password", http.StatusBadRequest)
		return
	}
	select {
	case passwordWork <- struct{}{}:
		defer func() { <-passwordWork }()
	default:
		w.Header().Set("Retry-After", "1")
		http.Error(w, "Please retry", http.StatusTooManyRequests)
		return
	}
	encoded, err := adminpassword.Hash(string(body))
	clear(body)
	if err != nil {
		http.Error(w, "Password could not be set", http.StatusBadRequest)
		return
	}
	if !h.store.setPassword(r.Context(), c, session, encoded) {
		http.Error(w, "Setup denied", http.StatusForbidden)
		return
	}
	if after, err := h.current(); err != nil || after != c {
		http.Error(w, "Setup unconfirmed", http.StatusServiceUnavailable)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
