package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"
)

type billPart struct {
	draft                         string
	paid, due, reduction, deposit int64
}

// Walk exchanges newest first. A cheaper replacement can also reduce older bills.
func rentalBills(tx *sql.Tx, ws, draft string, chain bool) ([]billPart, error) {
	rows, err := tx.Query(`WITH RECURSIVE links(id,path) AS (
 SELECT $2::uuid,ARRAY[$2::uuid] UNION ALL
 SELECT x.original_draft,path||x.original_draft FROM rental_exchanges x JOIN links ON links.id=x.replacement_draft
 WHERE x.workspace_id=$1 AND $3 AND NOT x.original_draft=ANY(path))
 SELECT id_link,active_paid_num,total_num-active_paid_num FROM
 (SELECT id AS id_link,path FROM links) l JOIN (`+rentalTotalsSQL+`) b ON b.rental_contract_id=l.id_link
 ORDER BY cardinality(path)`, ws, draft, chain)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var parts []billPart
	for rows.Next() {
		var part billPart
		if err := rows.Scan(&part.draft, &part.paid, &part.due); err != nil {
			return nil, err
		}
		if part.paid < 0 || part.due < 0 {
			return nil, errTotalsCorrupt
		}
		parts = append(parts, part)
	}
	return parts, rows.Err()
}

func allocateReduction(parts []billPart, amount int64) (int64, error) {
	for i, p := range parts {
		parts[i].reduction = min(amount, p.due)
		amount -= parts[i].reduction
	}
	deposit := amount
	for i, p := range parts {
		parts[i].deposit = min(amount, p.paid)
		parts[i].reduction += parts[i].deposit
		amount -= parts[i].deposit
	}
	if amount != 0 {
		return 0, errTotalsCorrupt
	}
	return deposit, nil
}

func recordReduction(tx *sql.Tx, ws, draft, actor, kind string, amount int64, expected *string) error {
	parts, err := rentalBills(tx, ws, draft, kind == "exchange")
	if err != nil {
		return err
	}
	deposit, err := allocateReduction(parts, amount)
	if err != nil {
		return err
	}
	if expected != nil && *expected != strconv.FormatInt(deposit, 10) {
		return errors.New("stale deposit")
	}
	for _, p := range parts {
		if p.reduction == 0 {
			continue
		}
		_, err = tx.Exec(`INSERT INTO rental_bill_credits(workspace_id,rental_contract_id,source_draft,kind,reduction_minor,deposit_minor,recorded_by)
 VALUES($1,$2,$3,$4,$5,$6,$7)`, ws, p.draft, draft, kind, p.reduction, p.deposit, actor)
		if err != nil {
			return err
		}
	}
	return nil
}

// The credit is still uncommitted. Require consent for the exact IDR deficit.
func confirmCredit(w http.ResponseWriter, r *http.Request, tx *sql.Tx, ws, draft, kind, actor string) bool {
	var deficit string
	if err := tx.QueryRow(cashBalances+` SELECT CASE WHEN cash<0 AND EXISTS (
 SELECT FROM rental_bill_credits c JOIN rental_agreed_prices f USING(workspace_id,rental_contract_id)
 WHERE c.workspace_id=$1 AND c.source_draft=$2 AND c.kind=$3 AND c.deposit_minor>0 AND f.currency='IDR'
 ) THEN cash::text ELSE '' END FROM balances`, ws, draft, kind).Scan(&deficit); err != nil {
		writeError(w, 500, "Saldo kas belum dapat diperiksa.")
		return false
	}
	if deficit != r.Header.Get("X-Approved-Balance") {
		writeJSON(w, 409, map[string]string{"error": "Saldo kas berubah. Periksa kembali sebelum menyetujui.", "projected_balance": deficit})
		return false
	}
	if deficit != "" {
		details, _ := json.Marshal(map[string]string{"approved_balance": deficit, "kind": kind})
		if writeBusinessAudit(tx, ws, actor, "rental_credit_deficit", "rental_contract", draft, string(details)) != nil {
			writeError(w, 500, "Pencatatan persetujuan gagal.")
			return false
		}
	}
	return true
}

type lossState struct {
	Proposal string `json:"proposal_id"`
	Amount   int64  `json:"amount_minor"`
	Reason   string `json:"reason"`
	Status   string `json:"status"`
	Propose  bool   `json:"can_propose"`
	Decide   bool   `json:"can_decide"`
}

func readLoss(tx *sql.Tx, ws, draft string) (lossState, error) {
	var v lossState
	err := tx.QueryRow(`SELECT coalesce(p.proposal_id::text,''),coalesce(p.amount_minor,0),coalesce(p.reason,''),
 CASE WHEN a.rental_contract_id IS NOT NULL THEN 'found' WHEN p.proposal_id IS NULL THEN 'none'
 WHEN p.approved THEN 'approved' WHEN NOT p.approved THEN 'rejected' ELSE 'pending' END,
 app.can_assess_damage($1),app.can_manage_rental_settings($1) AND app.can_adjust_deposit($1)
 FROM rental_custody c JOIN rental_agreed_prices f USING(workspace_id,rental_contract_id)
 LEFT JOIN asset_recoveries a USING(workspace_id,rental_contract_id)
 LEFT JOIN (SELECT p.proposal_id,p.amount_minor,p.reason,d.approved FROM rental_loss_proposals p LEFT JOIN rental_loss_decisions d USING(workspace_id,rental_contract_id,proposal_id)
 WHERE workspace_id=$1 AND rental_contract_id=$2 ORDER BY (approved IS TRUE) DESC,(approved IS NULL) DESC,p.recorded_at DESC LIMIT 1) p
 ON true WHERE c.workspace_id=$1 AND c.rental_contract_id=$2 AND c.status='lost' AND f.currency='IDR'`, ws, draft).Scan(&v.Proposal, &v.Amount, &v.Reason, &v.Status, &v.Propose, &v.Decide)
	return v, err
}

func (s *server) handleLossAssessment(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	tx, ws, draft, actor := s.componentTx(w, r, "draft_id")
	if tx == nil {
		return
	}
	defer tx.Rollback()
	fail := func() { writeError(w, 500, "Muat ulang biaya kehilangan untuk memeriksa hasilnya.") }
	state, err := readLoss(tx, ws, draft)
	if err == sql.ErrNoRows {
		writeError(w, 404, "Kejadian kehilangan tidak ditemukan.")
		return
	}
	if err != nil {
		fail()
		return
	}
	if r.Method == http.MethodGet {
		writeJSON(w, 200, state)
		return
	}
	var body struct {
		Proposal string `json:"proposal_id"`
		Approved *bool  `json:"approved"`
		Amount   int64  `json:"amount_minor"`
		Reason   string `json:"reason"`
	}
	if decodeStrictJSON(w, r, &body) != nil {
		writeError(w, 400, "Periksa isian biaya kehilangan.")
		return
	}
	stale := func() { writeError(w, 409, "Status kehilangan sudah berubah. Muat ulang sebelum melanjutkan.") }
	if body.Approved == nil {
		if !state.Propose {
			writeError(w, 403, "Anda tidak dapat mengusulkan biaya kehilangan.")
			return
		}
		if state.Status != "none" && state.Status != "rejected" {
			stale()
			return
		}
		body.Reason = strings.TrimSpace(body.Reason)
		if body.Proposal != "" || body.Amount < 1 || body.Amount > 2147483647 || body.Reason == "" || strings.ContainsRune(body.Reason, 0) || utf8.RuneCountInString(body.Reason) > 500 {
			writeError(w, 400, "Isi nominal positif dan alasan hingga 500 karakter.")
			return
		}
		_, err = tx.Exec(`INSERT INTO rental_loss_proposals(workspace_id,rental_contract_id,amount_minor,reason,recorded_by) VALUES($1,$2,$3,$4,$5)`, ws, draft, body.Amount, body.Reason, actor)
	} else {
		if !state.Decide {
			writeError(w, 403, "Keputusan memerlukan Pemilik serta fitur Persewaan dan Keuangan aktif.")
			return
		}
		if state.Status != "pending" || body.Proposal != state.Proposal || body.Amount != 0 || body.Reason != "" {
			stale()
			return
		}
		if *body.Approved {
			var fits bool
			if e := tx.QueryRow(`SELECT total_num+$3::numeric<=9223372036854775807 FROM (`+rentalTotalsSQL+`) b WHERE rental_contract_id=$2`, ws, draft, state.Amount).Scan(&fits); e != nil {
				fail()
				return
			}
			if !fits {
				writeError(w, 409, "Jumlah tagihan melebihi batas pencatatan.")
				return
			}
		}
		_, err = tx.Exec(`INSERT INTO rental_loss_decisions(workspace_id,rental_contract_id,proposal_id,approved,recorded_by) VALUES($1,$2,$3,$4,$5)`, ws, draft, state.Proposal, *body.Approved, actor)
	}
	if err != nil {
		fail()
		return
	}
	state, err = readLoss(tx, ws, draft)
	if err != nil || tx.Commit() != nil {
		fail()
		return
	}
	writeJSON(w, 200, state)
}
