package main

import (
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5/pgconn"
)

type damageAssessment struct {
	Amount int64  `json:"amount_minor"`
	Reason string `json:"reason"`
}

func (s *server) handleDamageAssessment(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	var want damageAssessment
	write := r.Method == http.MethodPost
	if write {
		if err := decodeStrictJSON(w, r, &want); err != nil || want.Amount < 1 || want.Amount > 2147483647 ||
			strings.TrimSpace(want.Reason) == "" || utf8.RuneCountInString(want.Reason) > 500 {
			writeError(w, 400, "isi nominal dan alasan penilaian yang valid")
			return
		}
		want.Reason = strings.TrimSpace(want.Reason)
	}
	tx, ws, draft, subject := s.componentTx(w, r, "draft_id")
	if tx == nil {
		return
	}
	defer tx.Rollback()
	if write {
		var allowed bool
		if err := tx.QueryRowContext(r.Context(), "SELECT app.can_assess_damage($1)", ws).Scan(&allowed); err != nil {
			writeError(w, 500, "akses penilaian belum dapat diperiksa")
			return
		}
		if !allowed {
			writeError(w, 403, "penilaian memerlukan akses petugas dan fitur persewaan aktif")
			return
		}
	}
	var have damageAssessment
	err := tx.QueryRowContext(r.Context(), `SELECT amount_minor,reason FROM rental_damage_assessments
        WHERE workspace_id=$1 AND rental_contract_id=$2`, ws, draft).Scan(&have.Amount, &have.Reason)
	if err == sql.ErrNoRows && !write {
		var eligible bool
		err = tx.QueryRowContext(r.Context(), `SELECT app.can_assess_damage($1) AND EXISTS(SELECT 1 FROM rental_custody c
            WHERE c.workspace_id=$1 AND c.rental_contract_id=$2 AND (c.status='damaged' OR
                (c.status='lost' AND EXISTS(SELECT 1 FROM rental_component_receipts e WHERE e.workspace_id=$1 AND e.rental_contract_id=$2 AND e.outcome='damaged'))))`, ws, draft).Scan(&eligible)
		if err != nil {
			writeError(w, 500, "pengembalian belum dapat diperiksa")
			return
		}
		writeJSON(w, 200, map[string]bool{"eligible": eligible})
		return
	}
	if write && err == nil && have != want {
		writeError(w, 409, "denda kerusakan sudah dicatat")
		return
	}
	if write && err == sql.ErrNoRows {
		_, err = tx.ExecContext(r.Context(), `INSERT INTO rental_damage_assessments(workspace_id,rental_contract_id,amount_minor,reason,assessed_by)
            VALUES ($1,$2,$3,$4,$5)`, ws, draft, want.Amount, want.Reason, subject)
		var pg *pgconn.PgError
		if errors.As(err, &pg) && pg.Code == "42501" {
			writeError(w, 403, "penilaian memerlukan pengembalian rusak dan akses petugas")
			return
		}
		have = want
	}
	if err != nil || tx.Commit() != nil {
		writeError(w, 500, "penilaian belum dapat dipastikan")
		return
	}
	writeJSON(w, 200, have)
}
