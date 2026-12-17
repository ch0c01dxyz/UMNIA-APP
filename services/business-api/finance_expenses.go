package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

func (s *server) expenseTx(w http.ResponseWriter, r *http.Request) (*sql.Tx, string, string) {
	w.Header().Set("Cache-Control", "private, no-store")
	actor, ok := s.authedSubject(w, r)
	if !ok || !s.requireDB(w) {
		return nil, "", ""
	}
	ws := strings.ToLower(r.PathValue("id"))
	if !isValidUUID(ws) {
		writeError(w, 400, "Usaha tidak valid.")
		return nil, "", ""
	}
	tx, _, ok := s.paymentOpenTx(w, actor, ws)
	if !ok {
		return nil, "", ""
	}
	if !requirePaymentOwner(w, tx, ws, actor) {
		tx.Rollback()
		return nil, "", ""
	}
	return tx, ws, actor
}

func (s *server) handleExpense(w http.ResponseWriter, r *http.Request) {
	key, ok := paymentKey(w, r)
	if !ok {
		return
	}
	var in struct {
		Amount   string `json:"amount_minor"`
		Reason   string `json:"reason"`
		Reverses string `json:"reverses_id"`
	}
	if !isValidUUID(key) || r.URL.RawQuery != "" || decodeStrictJSON(w, r, &in) != nil {
		writeError(w, 400, "Permintaan pengeluaran tidak valid.")
		return
	}
	in.Reason = strings.TrimSpace(in.Reason)
	in.Reverses = strings.ToLower(in.Reverses)
	amount, err := strconv.ParseInt(in.Amount, 10, 64)
	if in.Reason == "" || utf8.RuneCountInString(in.Reason) > 300 || strings.ContainsRune(in.Reason, 0) ||
		(in.Reverses == "" && (err != nil || amount <= 0 || strconv.FormatInt(amount, 10) != in.Amount)) ||
		(in.Reverses != "" && (!isValidUUID(in.Reverses) || in.Amount != "")) {
		writeError(w, 400, "Isi keterangan dan nominal rupiah bulat positif atau pilih catatan yang perlu dikoreksi.")
		return
	}
	tx, ws, actor := s.expenseTx(w, r)
	if tx == nil {
		return
	}
	defer tx.Rollback()
	var id, priorAmount, priorReason, priorTarget string
	err = tx.QueryRow(`SELECT id,coalesce(amount_minor::text,''),reason,coalesce(reverses_id::text,'') FROM finance_expenses
 WHERE workspace_id=$1 AND request_key=$2`, ws, key).Scan(&id, &priorAmount, &priorReason, &priorTarget)
	status := 200
	if err == nil {
		if priorAmount != in.Amount || priorReason != in.Reason || priorTarget != in.Reverses {
			writeError(w, 409, "Permintaan ini sudah digunakan untuk catatan lain.")
			return
		}
	} else if errors.Is(err, sql.ErrNoRows) {
		status = 201
		action := "expense_recorded"
		if in.Reverses != "" {
			action = "expense_reversed"
		}
		err = tx.QueryRow(`INSERT INTO finance_expenses(workspace_id,request_key,recorded_by,reason,amount_minor,reverses_id)
 SELECT $1,$2,$3,$4,nullif($5,'')::bigint,nullif($6,'')::uuid
 WHERE $6='' OR EXISTS(SELECT FROM finance_expenses WHERE workspace_id=$1 AND id=nullif($6,'')::uuid AND reverses_id IS NULL)
 ON CONFLICT DO NOTHING RETURNING id`, ws, key, actor, in.Reason, in.Amount, in.Reverses).Scan(&id)
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, 409, "Pengeluaran tidak ditemukan atau sudah dikoreksi.")
			return
		}
		if err == nil {
			err = writeBusinessAudit(tx, ws, actor, action, "finance_expense", id, `{"currency":"IDR"}`)
		}
	}
	if err != nil || tx.Commit() != nil {
		writeError(w, 500, "Pengeluaran belum dapat disimpan.")
		return
	}
	writeJSON(w, status, map[string]string{"id": id})
}

// Apply corrections in their posting month. Earlier reports keep their original amounts.
func (s *server) handleFinanceResults(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	month := q.Get("month")
	page, err := strconv.Atoi(q.Get("page"))
	_, dateErr := time.Parse("2006-01", month)
	if err != nil || dateErr != nil || month[:4] == "0000" || page < 1 || page > 1000000 || r.URL.RawQuery != "month="+month+"&page="+strconv.Itoa(page) {
		writeError(w, 400, "Pilih bulan dan halaman yang valid.")
		return
	}
	tx, ws, _ := s.expenseTx(w, r)
	if tx == nil {
		return
	}
	defer tx.Rollback()
	var result json.RawMessage
	err = tx.QueryRow(`WITH bounds AS (
 SELECT $2::date::timestamp AT TIME ZONE 'Asia/Jakarta' AS lo,
 ($2::date + interval '1 month') AT TIME ZONE 'Asia/Jakarta' AS hi
 ), receipts AS (
 SELECT p.amount_minor AS amount FROM rental_payments p,bounds
 WHERE p.workspace_id=$1 AND p.currency='IDR' AND p.approved_at>=lo AND p.approved_at<hi
 UNION ALL
 SELECT -p.amount_minor FROM rental_payment_reversals r JOIN rental_payments p ON p.workspace_id=r.workspace_id AND p.id=r.payment_id,bounds
 WHERE r.workspace_id=$1 AND p.currency='IDR' AND r.approved_at>=lo AND r.approved_at<hi
 ), costs AS (
 SELECT e.id,e.reason,e.recorded_at,e.reverses_id,coalesce(e.amount_minor,-original.amount_minor) AS amount
 FROM finance_expenses e LEFT JOIN finance_expenses original ON original.workspace_id=e.workspace_id AND original.id=e.reverses_id,bounds
 WHERE e.workspace_id=$1 AND e.recorded_at>=lo AND e.recorded_at<hi
 ), totals AS (
 SELECT coalesce((SELECT sum(amount) FROM receipts),0) income,coalesce(sum(amount),0) expense,count(*) entries FROM costs
 ), detail AS (
 SELECT c.id,c.reason,c.recorded_at,c.reverses_id,c.amount::text amount_minor,
 EXISTS(SELECT FROM finance_expenses x WHERE x.workspace_id=$1 AND x.reverses_id=c.id) reversed
 FROM costs c ORDER BY c.recorded_at DESC,c.id DESC LIMIT 20 OFFSET $3
 )
 SELECT json_build_object('income_minor',income::text,'expense_minor',expense::text,'net_minor',(income-expense)::text,
 'entries',entries,'records',coalesce((SELECT json_agg(detail ORDER BY recorded_at DESC,id DESC) FROM detail),'[]')) FROM totals`, ws, month+"-01", (page-1)*20).Scan(&result)
	if err != nil || tx.Commit() != nil {
		writeError(w, 500, "Laporan belum dapat dimuat.")
		return
	}
	writeJSON(w, 200, result)
}
