package main

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
)

var moduleBearer = regexp.MustCompile("^Bearer um_mod_[0-9a-f]{64}$")

func moduleUnavailable(w http.ResponseWriter) {
	writeError(w, 503, "Layanan integrasi belum tersedia. Muat ulang untuk memeriksa status kunci.")
}

func (s *server) handleModuleKey(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	if r.URL.RawQuery != "" || r.URL.ForceQuery || r.Method == http.MethodHead {
		writeError(w, 400, "Gunakan alamat pengaturan kunci tanpa parameter.")
		return
	}
	tx, ws, subject := s.workspaceAccessTx(w, r, false)
	if tx == nil {
		return
	}
	defer tx.Rollback()
	ctx := r.Context()
	var owner bool
	if tx.QueryRowContext(ctx, "SELECT app.is_workspace_owner($1)", ws).Scan(&owner) != nil {
		moduleUnavailable(w)
		return
	}
	if !owner {
		writeError(w, 403, "Hanya Pemilik yang dapat mengatur kunci API.")
		return
	}
	var input struct {
		Action   string `json:"action"`
		Revision string `json:"revision"`
		Days     int    `json:"days"`
	}
	var token, digest string
	if r.Method == http.MethodGet {
		input.Action = "status"
	} else {
		if decodeBoundedJSON(w, r, &input, 1024) != nil ||
			!(input.Action == "issue" && input.Revision == "" || (input.Action == "rotate" || input.Action == "revoke") && isValidUUID(input.Revision)) ||
			!(input.Action == "revoke" && input.Days == 0 || input.Action != "revoke" && (input.Days == 7 || input.Days == 30 || input.Days == 90)) {
			writeError(w, 400, "Periksa tindakan dan masa berlaku kunci.")
			return
		}
		if input.Action != "revoke" {
			raw, err := newToken()
			if err != nil {
				moduleUnavailable(w)
				return
			}
			token = "um_mod_" + raw
			digest = hashToken(token)
		}
	}
	var raw sql.NullString
	if tx.QueryRowContext(ctx, "SELECT app.owner_module_key($1,$2,NULLIF($3,'')::uuid,NULLIF($4,''),$5)", ws, input.Action, input.Revision, digest, input.Days).Scan(&raw) != nil {
		moduleUnavailable(w)
		return
	}
	if !raw.Valid {
		writeError(w, 409, "Status kunci berubah. Muat ulang sebelum melanjutkan.")
		return
	}
	var status struct {
		Revision string `json:"revision,omitempty"`
		Expires  string `json:"expires_at,omitempty"`
		Active   bool   `json:"active"`
		Token    string `json:"token,omitempty"`
	}
	if json.Unmarshal([]byte(raw.String), &status) != nil {
		moduleUnavailable(w)
		return
	}
	if input.Action != "status" {
		id := status.Revision
		if input.Action == "revoke" {
			id = input.Revision
		}
		if writeBusinessAudit(tx, ws, subject, "module_key_"+input.Action, "module_key", id, "{}") != nil {
			moduleUnavailable(w)
			return
		}
		status.Token = token
	}
	if tx.Commit() != nil {
		moduleUnavailable(w)
		return
	}
	writeJSON(w, 200, status)
}

func (s *server) handleExternalModules(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	ws := r.PathValue("id")
	if r.Method != http.MethodGet || !isValidUUID(ws) || r.URL.RawQuery != "" || r.URL.ForceQuery {
		writeError(w, 400, "Gunakan alamat status modul tanpa parameter.")
		return
	}
	deny := func() { writeError(w, 401, "Kunci API tidak berlaku untuk Usaha ini.") }
	auth := r.Header.Values("Authorization")
	if len(auth) != 1 || !moduleBearer.MatchString(auth[0]) {
		deny()
		return
	}
	if !s.requireDB(w) {
		return
	}
	tx, err := beginTenant(s.db, "", ws)
	if err != nil {
		moduleUnavailable(w)
		return
	}
	defer tx.Rollback()
	var result sql.NullString
	if tx.QueryRowContext(r.Context(), "SELECT app.external_modules($1,$2)", ws, hashToken(strings.TrimPrefix(auth[0], "Bearer "))).Scan(&result) != nil {
		moduleUnavailable(w)
		return
	}
	if !result.Valid {
		deny()
		return
	}
	var response struct {
		Modules []struct {
			ID     string `json:"module_id"`
			Status string `json:"status"`
		} `json:"modules"`
		Limited bool `json:"limited,omitempty"`
	}
	if json.Unmarshal([]byte(result.String), &response) != nil || tx.Commit() != nil {
		moduleUnavailable(w)
		return
	}
	if response.Limited {
		writeError(w, 429, "Batas 60 permintaan per menit tercapai.")
		return
	}
	writeJSON(w, 200, response)
}
