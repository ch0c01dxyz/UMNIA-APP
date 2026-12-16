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
	otherSessions(context.Context, [32]byte, []byte) (*int, error)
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
	if r.URL.Path == "/console" || (r.Method == "GET" && (r.URL.Path == "/auth/console/backups" || r.URL.Path == "/auth/console/health")) {
		identity, err := s.db.whoami(r.Context(), digest)
		if err != nil {
			unavailable(w)
			return
		}
		if identity == nil {
			if r.URL.Path != "/console" {
				http.Error(w, "Unauthorized", 401)
				return
			}
			http.Redirect(w, r, "/", http.StatusSeeOther)
			return
		}
		if !normal() {
			return
		}
		if identity.Role == "BILLING_STAFF" && r.URL.Path != "/console" {
			denied(w)
			return
		}
		if r.URL.Path == "/auth/console/health" {
			serveHealth(w, s.backupDir)
			return
		}
		if r.URL.Path == "/auth/console/backups" {
			serveBackupHistory(w, s.backupDir)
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
		if !audit {
			var settings map[string]json.RawMessage
			if json.Unmarshal(raw, &settings) != nil || settings == nil {
				unavailable(w)
				return
			}
			settings["ai_sync"], _ = json.Marshal(s.policyStatus(settings["ai_router"]))
			json.NewEncoder(w).Encode(settings)
			return
		}
		w.Write(raw)
		return
	}
	sessions := r.URL.Path == "/auth/console/other-sessions"
	if !(sessions && (r.Method == "GET" || r.Method == "POST")) && !(r.Method == "POST" && (r.URL.Path == "/auth/console/settings" || r.URL.Path == "/auth/console/manage")) {
		http.NotFound(w, r)
		return
	}
	var proof []byte
	if r.Method == "POST" {
		csrf := r.Header.Get(csrfHeader)
		if len(r.Header.Values(csrfHeader)) != 1 || !canonicalToken(csrf) || subtle.ConstantTimeCompare([]byte(csrf), []byte(csrfToken(token))) != 1 {
			denied(w)
			return
		}
		hashed := sha256.Sum256([]byte(csrf))
		proof = hashed[:]
	}
	if r.URL.Path == "/auth/console/manage" {
		identity, err := s.db.whoami(r.Context(), digest)
		if err != nil {
			unavailable(w)
			return
		}
		if identity == nil {
			http.Error(w, "Unauthorized", 401)
			return
		}
		if (identity.Role != "PLATFORM_OWNER" && identity.Role != "BILLING_STAFF") || !managementID.MatchString(identity.PrincipalID) {
			denied(w)
			return
		}
		if !normal() {
			return
		}
		serveManagement(w, r, s.managementDir, identity.PrincipalID, identity.Role)
		return
	}
	if sessions {
		count, err := store.otherSessions(r.Context(), digest, proof)
		if err != nil {
			unavailable(w)
			return
		}
		if count == nil {
			http.Error(w, "Unauthorized", 401)
			return
		}
		json.NewEncoder(w).Encode(map[string]int{"count": *count})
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
	if body.Key == "ai_router" && s.policyDir != "" {
		s.policyMu.Lock()
		defer s.policyMu.Unlock()
		if r.Context().Err() != nil {
			unavailable(w)
			return
		}
	}
	saved, err := store.setConsoleSetting(r.Context(), digest, proof, body.Key, body.Value)
	if err != nil {
		unavailable(w)
		return
	}
	if !saved {
		denied(w)
		return
	}
	result := map[string]any{"saved": true}
	if body.Key == "ai_router" {
		result["ai_sync"] = s.publishPolicy(r.Context(), store, digest)
	}
	json.NewEncoder(w).Encode(result)
}
