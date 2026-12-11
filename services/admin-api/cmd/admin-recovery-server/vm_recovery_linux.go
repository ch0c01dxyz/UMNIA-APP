//go:build linux && umnia_vm_pin

package main

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"io"
	"net/http"
	"time"

	"github.com/ch0c01dxyz/umnia/services/admin-api/internal/vmpin"
)

const vmCookie = "__Host-umnia_vm_recovery"
const vmTabHeader = "X-Umnia-Recovery-Tab"

//go:embed vm_recovery.js
var vmScript string

type vmPINStore interface {
	pinRequest(context.Context, string, [32]byte) bool
	pinRedeem(context.Context, string, [32]byte, [32]byte, [32]byte) bool
}

type vmPIN struct {
	db  vmPINStore
	key []byte
}

func configureVMRecovery(db database) (vmRecovery, error) {
	key, err := vmpin.LoadKey()
	if err != nil {
		return nil, err
	}
	return &vmPIN{db: db, key: key}, nil
}

func (db database) pinRequest(ctx context.Context, caseID string, binding [32]byte) bool {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var accepted bool
	err := db.pool.QueryRow(ctx, "SELECT admin_redemption.vm_pin_request($1::text::uuid,$2)", caseID, binding[:]).Scan(&accepted)
	return err == nil && accepted
}
func (db database) pinRedeem(ctx context.Context, caseID string, binding, grant, session [32]byte) bool {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var accepted bool
	err := db.pool.QueryRow(ctx, "SELECT admin_redemption.vm_pin_redeem($1::text::uuid,$2,$3,$4)", caseID, binding[:], grant[:], session[:]).Scan(&accepted)
	return err == nil && accepted
}

// Cookies are shared between tabs and also between ports on the same host.
// Require an independent secret kept by this recovery page as well.
func vmBrowserBinding(r *http.Request) ([32]byte, bool) {
	cookies := r.CookiesNamed(vmCookie)
	tabs := r.Header.Values(vmTabHeader)
	if len(cookies) != 1 || !validToken(cookies[0].Value) || len(tabs) != 1 || !validToken(tabs[0]) {
		return [32]byte{}, false
	}
	return sha256.Sum256([]byte(cookies[0].Value + tabs[0])), true
}

func (p *vmPIN) serve(w http.ResponseWriter, r *http.Request, caseID string) bool {
	switch {
	case r.Method == "GET" && r.URL.Path == "/":
		cookies := r.CookiesNamed(vmCookie)
		if len(cookies) > 1 {
			http.Error(w, "Ambiguous browser binding", http.StatusBadRequest)
			return true
		}
		if len(cookies) == 0 || !validToken(cookies[0].Value) {
			http.SetCookie(w, &http.Cookie{Name: vmCookie, Value: randomToken(), Path: "/", HttpOnly: true, Secure: true, SameSite: http.SameSiteStrictMode})
		}
		return false // Serve the common key-registration page.
	case r.Method == "GET" && r.URL.Path == "/recovery.js":
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		io.WriteString(w, script+"\n"+vmScript)
		return true
	case r.Method == "POST" && r.URL.Path == "/vm-pin-request":
		if len(r.Header.Values("Origin")) != 1 || r.Header.Get("Origin") != origin || r.ContentLength != 0 || len(r.TransferEncoding) != 0 {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return true
		}
		binding, ok := vmBrowserBinding(r)
		if !ok || !p.db.pinRequest(r.Context(), caseID, binding) {
			http.Error(w, "Request unavailable", http.StatusForbidden)
			return true
		}
		w.WriteHeader(http.StatusNoContent)
		return true
	default:
		return false
	}
}

func (p *vmPIN) redeem(r *http.Request, caseID, code string, session [32]byte) bool {
	pin, ok := vmpin.Normalize(code)
	if !ok {
		return false
	}
	binding, ok := vmBrowserBinding(r)
	if !ok {
		return false
	}
	grant := vmpin.Digest(p.key, caseID, binding[:], pin)
	return p.db.pinRedeem(r.Context(), caseID, binding, grant, session)
}
