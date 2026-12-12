package main

import (
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"unicode/utf8"
)

func staffRole(role string) bool {
	switch role {
	case "manager", "cashier", "operations", "auditor":
		return true
	}
	return false
}

func (s *server) handleUpdateMember(w http.ResponseWriter, r *http.Request) {
	actor, ok := s.authedSubject(w, r)
	if !ok || !s.requireDB(w) {
		return
	}
	ws, member := r.PathValue("id"), r.PathValue("member")
	var body struct {
		Name     string `json:"display_name"`
		Role     string `json:"role"`
		Status   string `json:"status"`
		Revision *int64 `json:"revision"`
	}
	if !isValidUUID(ws) || !isValidUUID(member) || decodeJSON(r, &body) != nil || !staffRole(body.Role) ||
		(body.Status != "active" && body.Status != "suspended") || body.Revision == nil || *body.Revision < 0 {
		writeError(w, 400, "Periksa peran dan status anggota.")
		return
	}
	body.Name = strings.TrimSpace(body.Name)
	if utf8.RuneCountInString(body.Name) > 120 {
		writeError(w, 400, "Nama anggota maksimal 120 karakter.")
		return
	}
	tx, err := beginTenant(s.db, actor, ws)
	if err != nil {
		writeError(w, 500, "Perubahan anggota gagal dimulai.")
		return
	}
	defer tx.Rollback()
	var owner bool
	err = tx.QueryRowContext(r.Context(), `SELECT EXISTS (SELECT 1 FROM workspaces WHERE id=$1 AND owner_subject_id=$2 AND app.is_member(id,$2))`, ws, actor).Scan(&owner)
	if err != nil {
		writeError(w, 500, "Hak akses gagal diperiksa.")
		return
	}
	if !owner || strings.EqualFold(member, actor) {
		writeError(w, 403, "Hanya Pemilik yang dapat mengubah akses staf di workspace ini.")
		return
	}
	var revision int64
	err = tx.QueryRowContext(r.Context(), `SELECT revision FROM workspace_memberships WHERE workspace_id=$1 AND subject_id=$2 FOR UPDATE`, ws, member).Scan(&revision)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, 404, "Anggota tidak ditemukan.")
		return
	}
	if err != nil {
		writeError(w, 500, "Data anggota gagal dibaca.")
		return
	}
	if revision != *body.Revision {
		writeError(w, 409, "Data anggota telah berubah. Muat ulang daftar sebelum menyunting kembali.")
		return
	}
	if _, err = tx.ExecContext(r.Context(), `UPDATE workspace_memberships SET display_name=$3,status=$4,revision=revision+1 WHERE workspace_id=$1 AND subject_id=$2`, ws, member, body.Name, body.Status); err == nil {
		_, err = tx.ExecContext(r.Context(), `DELETE FROM membership_roles WHERE workspace_id=$1 AND subject_id=$2`, ws, member)
	}
	if err == nil {
		_, err = tx.ExecContext(r.Context(), `INSERT INTO membership_roles(workspace_id,subject_id,role) VALUES($1,$2,$3)`, ws, member, body.Role)
	}
	if err == nil {
		_, err = tx.ExecContext(r.Context(), `INSERT INTO audit_events(workspace_id,actor_subject_id,action,entity_type,entity_id,details)
            VALUES ($1,$2,'staff_updated','membership',$3,jsonb_build_object('role',$4::text,'status',$5::text,'revision',$6::bigint))`, ws, actor, member, body.Role, body.Status, revision+1)
	}
	if err != nil || tx.Commit() != nil {
		writeError(w, 500, "Perubahan anggota gagal disimpan.")
		return
	}
	writeJSON(w, 200, map[string]int64{"revision": revision + 1})
}
