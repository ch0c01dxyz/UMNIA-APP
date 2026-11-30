package main

import (
	"database/sql"
	"errors"
	"net/http"

	"github.com/jackc/pgx/v5/pgconn"
)

type lateFeePolicy struct {
	Method          string `json:"method"`
	RateValue       int32  `json:"rate_value"`
	SetRule         string `json:"set_rule"`
	RoundingEnabled bool   `json:"rounding_enabled"`
}

type lateFeeSettings struct {
	WorkspaceID string `json:"workspace_id"`
	Revision    int64  `json:"revision"`
	lateFeePolicy
}

type lateFeeChange struct {
	ExpectedRevision *int64 `json:"expected_revision"`
	Method           string `json:"method"`
	RateValue        *int32 `json:"rate_value"`
	SetRule          string `json:"set_rule"`
	RoundingEnabled  *bool  `json:"rounding_enabled"`
}

func (s *server) handleGetLateFeeSettings(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	s.lateFeeSettings(w, r, nil)
}

func (s *server) handleSaveLateFeeSettings(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	var change lateFeeChange
	if err := decodeStrictJSON(w, r, &change); err != nil ||
		change.ExpectedRevision == nil || *change.ExpectedRevision < 0 ||
		change.RateValue == nil || *change.RateValue < 0 || change.RoundingEnabled == nil ||
		(change.SetRule != "cost_share" && change.SetRule != "whole_set") ||
		(change.Method != "fixed" && change.Method != "asset_percent" && change.Method != "rent_percent") {
		writeError(w, http.StatusBadRequest, "pengaturan denda tidak valid")
		return
	}
	s.lateFeeSettings(w, r, &change)
}

func (s *server) lateFeeSettings(w http.ResponseWriter, r *http.Request, change *lateFeeChange) {
	if !s.requireDB(w) {
		return
	}
	subject, ok := s.authedSubject(w, r)
	if !ok {
		return
	}
	wsID := r.PathValue("id")
	if !isValidUUID(wsID) || r.URL.RawQuery != "" || r.URL.ForceQuery ||
		(change == nil && r.ContentLength != 0) {
		writeError(w, http.StatusBadRequest, "parameter pengaturan denda tidak valid")
		return
	}
	tx, err := beginTenant(s.db, subject, wsID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "transaksi gagal")
		return
	}
	defer tx.Rollback()

	var current lateFeeSettings
	if change != nil {
		// Use the same workspace lock as module activation and entitlement changes.
		err = tx.QueryRowContext(r.Context(), `SELECT id FROM workspaces
			WHERE id = $1 AND app.can_manage_rental_settings(id) FOR UPDATE`, wsID).Scan(&wsID)
	}
	if err == nil {
		// Check access and read the saved policy (or its defaults) in one snapshot.
		err = tx.QueryRowContext(r.Context(), `SELECT w.id, COALESCE(p.revision, 0),
			COALESCE(p.method, 'fixed'), COALESCE(p.rate_value, 10000),
			COALESCE(p.set_rule, 'cost_share'), COALESCE(p.rounding_enabled, false)
			FROM workspaces w LEFT JOIN LATERAL (
				SELECT revision, method, rate_value, set_rule, rounding_enabled
				FROM rental_late_fee_settings WHERE workspace_id = w.id
				ORDER BY revision DESC LIMIT 1
			) p ON true WHERE w.id = $1 AND app.can_manage_rental_settings(w.id)`, wsID).
			Scan(&current.WorkspaceID, &current.Revision, &current.Method, &current.RateValue,
				&current.SetRule, &current.RoundingEnabled)
	}
	if err == sql.ErrNoRows {
		writeError(w, http.StatusForbidden, "pengaturan denda memerlukan akses pemilik dan Rental aktif")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "pengaturan denda gagal dibaca")
		return
	}

	if change != nil {
		policy := lateFeePolicy{Method: change.Method, RateValue: *change.RateValue,
			SetRule: change.SetRule, RoundingEnabled: *change.RoundingEnabled}
		switch {
		case current.Revision != *change.ExpectedRevision:
			// A retry of the immediately preceding save returns the persisted revision.
			if *change.ExpectedRevision != current.Revision-1 || policy != current.lateFeePolicy {
				writeError(w, http.StatusConflict, "pengaturan sudah berubah, muat ulang sebelum menyimpan")
				return
			}
		case current.Revision == 0 || policy != current.lateFeePolicy:
			current.Revision++
			current.lateFeePolicy = policy
			_, err = tx.ExecContext(r.Context(), `INSERT INTO rental_late_fee_settings
				(workspace_id, revision, method, rate_value, set_rule, rounding_enabled)
				VALUES ($1, $2, $3, $4, $5, $6)`, current.WorkspaceID, current.Revision,
				policy.Method, policy.RateValue, policy.SetRule, policy.RoundingEnabled)
			var pgErr *pgconn.PgError
			if errors.As(err, &pgErr) && pgErr.Code == "42501" {
				writeError(w, http.StatusForbidden, "akses pengaturan denda ditolak")
				return
			}
		}
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "transaksi gagal")
		return
	}
	writeJSON(w, http.StatusOK, current)
}
