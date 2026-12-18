package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5/pgconn"
)

func (s *server) handleAssetRecovery(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	var input struct {
		Draft string `json:"rental_contract_id"`
		Note  string `json:"note"`
	}
	write := r.Method == http.MethodPost
	if write {
		if decodeStrictJSON(w, r, &input) != nil || !isValidUUID(input.Draft) || strings.TrimSpace(input.Note) == "" || strings.ContainsRune(input.Note, 0) || utf8.RuneCountInString(input.Note) > 500 {
			writeError(w, 400, "Pilih kejadian dan isi catatan pemeriksaan hingga 500 karakter.")
			return
		}
		input.Note = strings.TrimSpace(input.Note)
	}
	tx, ws, asset, actor := s.componentTx(w, r, "asset_id")
	if tx == nil {
		return
	}
	defer tx.Rollback()
	ctx := r.Context()
	fail := func() { writeError(w, 500, "Status unit belum dapat dipastikan. Muat ulang riwayat.") }
	var allowed bool
	var condition string
	var incident sql.NullString
	err := tx.QueryRowContext(ctx, `SELECT app.can_manage_rental_settings(a.workspace_id),a.condition,
 (SELECT c.rental_contract_id FROM rental_custody c WHERE c.workspace_id=a.workspace_id AND c.asset_id=a.id
 AND c.status IN ('damaged','lost') AND c.status=a.condition AND c.resolved_at=a.updated_at
 AND NOT EXISTS (SELECT FROM rental_custody o WHERE o.workspace_id=a.workspace_id AND o.asset_id=a.id AND o.status='out'))
 FROM physical_assets a WHERE a.workspace_id=$1 AND a.id=$2`, ws, asset).Scan(&allowed, &condition, &incident)
	if err == sql.ErrNoRows {
		writeError(w, 404, "Unit tidak ditemukan.")
		return
	}
	if err != nil {
		fail()
		return
	}
	if !write {
		var history json.RawMessage
		err = tx.QueryRowContext(ctx, `SELECT coalesce(json_agg(h),'[]') FROM (
 SELECT c.status,c.resolved_at,x.recorded_at,x.note FROM rental_custody c
 LEFT JOIN asset_recoveries x USING(workspace_id,asset_id,rental_contract_id)
 WHERE c.workspace_id=$1 AND c.asset_id=$2 AND c.status IN ('damaged','lost')
 ORDER BY c.resolved_at DESC,c.rental_contract_id LIMIT 20) h`, ws, asset).Scan(&history)
		if err != nil {
			fail()
			return
		}
		writeJSON(w, 200, map[string]any{"condition": condition, "can_recover": allowed && incident.Valid, "rental_contract_id": incident.String, "history": history})
		return
	}
	if !allowed {
		writeError(w, 403, "Hanya Pemilik dengan fitur Persewaan aktif yang dapat memulihkan unit.")
		return
	}
	stale := func() { writeError(w, 409, "Kondisi unit sudah berubah. Muat ulang riwayat sebelum melanjutkan.") }
	if !incident.Valid || incident.String != input.Draft {
		stale()
		return
	}
	if condition == "lost" {
		loss, e := readLoss(tx, ws, input.Draft)
		if e != nil && e != sql.ErrNoRows {
			fail()
			return
		}
		if loss.Status == "approved" {
			if !loss.Decide {
				writeError(w, 409, "Aktifkan Keuangan agar biaya kehilangan dapat dibatalkan.")
				return
			}
			if recordReduction(tx, ws, input.Draft, actor, "found", loss.Amount, nil) != nil {
				fail()
				return
			}
			if !confirmCredit(w, r, tx, ws, input.Draft, "found", actor) {
				return
			}
		}
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO asset_recoveries(workspace_id,asset_id,rental_contract_id,previous_condition,note,recorded_by)
 VALUES($1,$2,$3,$4,$5,$6)`, ws, asset, input.Draft, condition, input.Note, actor)
	if err != nil {
		var pg *pgconn.PgError
		if errors.As(err, &pg) && (pg.Code == "P0001" || pg.Code == "23505") {
			stale()
			return
		}
		fail()
		return
	}
	details, _ := json.Marshal(map[string]string{"rental_contract_id": input.Draft, "previous_condition": condition})
	if writeBusinessAudit(tx, ws, actor, "asset_recovered", "physical_asset", asset, string(details)) != nil || tx.Commit() != nil {
		fail()
		return
	}
	writeJSON(w, 200, map[string]string{"condition": "ready"})
}
