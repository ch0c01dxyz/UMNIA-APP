package main

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"embed"
	"encoding/json"
	"io"
	"net/http"
)

//go:embed admin-console.html admin-console.css admin-console.js
var consoleFiles embed.FS

type consoleStore interface {
	consoleRead(context.Context, [32]byte, bool) (json.RawMessage, error)
	setConsoleSetting(context.Context, [32]byte, []byte, string, json.RawMessage) (bool, error)
}

func (s *signinService) serveConsole(w http.ResponseWriter, r *http.Request, normal func() bool) {
	token := cookieValue(r, sessionCookie)
	if token == "" {
		if r.URL.Path == "/console" {
			http.Redirect(w, r, "/", http.StatusSeeOther)
		} else {
			http.Error(w, "Unauthorized", 401)
		}
		return
	}
	digest := sha256.Sum256([]byte(token))
	if r.URL.Path == "/console" {
		identity, err := s.db.whoami(r.Context(), digest)
		if err != nil {
			unavailable(w)
			return
		}
		if identity == nil {
			http.Redirect(w, r, "/", http.StatusSeeOther)
			return
		}
		if !normal() {
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		data, _ := consoleFiles.ReadFile("admin-console.html")
		w.Write(data)
		return
	}
	store, ok := s.db.(consoleStore)
	if !ok {
		unavailable(w)
		return
	}
	if !normal() {
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	audit := r.URL.Path == "/auth/console/audit"
	if r.Method == "GET" && (audit || r.URL.Path == "/auth/console/settings") {
		raw, err := store.consoleRead(r.Context(), digest, audit)
		if err != nil {
			unavailable(w)
			return
		}
		if len(raw) == 0 {
			http.Error(w, "Unauthorized", 401)
			return
		}
		w.Write(raw)
		return
	}
	if r.Method != "POST" || r.URL.Path != "/auth/console/settings" {
		http.NotFound(w, r)
		return
	}
	csrf := r.Header.Get(csrfHeader)
	if len(r.Header.Values(csrfHeader)) != 1 || !canonicalToken(csrf) || subtle.ConstantTimeCompare([]byte(csrf), []byte(csrfToken(token))) != 1 {
		denied(w)
		return
	}
	var body struct {
		Key   string          `json:"key"`
		Value json.RawMessage `json:"value"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192))
	dec.DisallowUnknownFields()
	if len(r.Header.Values("Content-Type")) != 1 || r.Header.Get("Content-Type") != "application/json" || dec.Decode(&body) != nil || len(body.Value) == 0 || dec.Decode(new(any)) != io.EOF {
		http.Error(w, "Invalid setting", 400)
		return
	}
	csrfDigest := sha256.Sum256([]byte(csrf))
	saved, err := store.setConsoleSetting(r.Context(), digest, csrfDigest[:], body.Key, body.Value)
	if err != nil {
		unavailable(w)
		return
	}
	if !saved {
		denied(w)
		return
	}
	json.NewEncoder(w).Encode(map[string]bool{"saved": true})
}
