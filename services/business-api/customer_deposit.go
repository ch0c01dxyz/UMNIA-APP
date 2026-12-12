package main

import (
	"database/sql"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5/pgconn"
)

func insufficientDeposit(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.Code == "23514" && pg.ConstraintName == "customer_deposit_nonnegative"
}

func (s *server) handleDepositAdjustment(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	subject, ok := s.authedSubject(w, r)
	if !ok || !s.requireDB(w) {
		return
	}
	ws, customer := strings.ToLower(r.PathValue("id")), strings.ToLower(r.PathValue("customer"))
	key, ok := paymentKey(w, r)
	if !ok {
		return
	}
	var input struct {
		Direction string `json:"direction"`
		Amount    string `json:"amount_minor"`
		Reason    string `json:"reason"`
	}
	if !isValidUUID(ws) || !isValidUUID(customer) || !isValidUUID(key) || r.URL.RawQuery != "" || decodeStrictJSON(w, r, &input) != nil {
		writeError(w, 400, "Permintaan penyesuaian deposit tidak valid.")
		return
	}
	input.Reason = strings.TrimSpace(input.Reason)
	amount, err := strconv.ParseInt(input.Amount, 10, 64)
	if err != nil || amount <= 0 || strconv.FormatInt(amount, 10) != input.Amount || (input.Direction != "credit" && input.Direction != "debit") || input.Reason == "" || utf8.RuneCountInString(input.Reason) > 300 || strings.ContainsRune(input.Reason, 0) {
		writeError(w, 400, "Masukkan nominal rupiah bulat positif dan alasan hingga 300 karakter.")
		return
	}
	if input.Direction == "debit" {
		amount = -amount
	}
	tx, _, ok := s.paymentOpenTx(w, subject, ws)
	if !ok {
		return
	}
	defer tx.Rollback()
	if !requirePaymentOwner(w, tx, ws, subject) {
		return
	}
	var id, balance, prevCustomer, prevReason string
	var prevDelta int64
	err = tx.QueryRow(`SELECT id,balance_after::text,customer_id,reason,delta_minor FROM customer_deposit_adjustments
		WHERE workspace_id=$1 AND request_key=$2`, ws, key).Scan(&id, &balance, &prevCustomer, &prevReason, &prevDelta)
	status := http.StatusOK
	switch {
	case err == nil:
		if prevCustomer != customer || prevDelta != amount || prevReason != input.Reason {
			writeError(w, 409, "Kunci permintaan sudah digunakan untuk penyesuaian lain.")
			return
		}
	case errors.Is(err, sql.ErrNoRows):
		err = tx.QueryRow(`INSERT INTO customer_deposit_adjustments(workspace_id,customer_id,request_key,delta_minor,reason,recorded_by)
			SELECT workspace_id,id,$3,$4,$5,$6 FROM parties WHERE workspace_id=$1 AND id=$2
			RETURNING id,balance_after::text`, ws, customer, key, amount, input.Reason, subject).Scan(&id, &balance)
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, 404, "Pelanggan tidak ditemukan.")
			return
		}
		if insufficientDeposit(err) {
			writeError(w, 409, "Jumlah pengurangan melebihi saldo deposit pelanggan.")
			return
		}
		if err == nil {
			err = writeBusinessAudit(tx, ws, subject, "customer_deposit_adjusted", "customer_deposit_adjustment", id, `{"currency":"IDR"}`)
		}
		status = http.StatusCreated
	}
	if err != nil || tx.Commit() != nil {
		writeError(w, 500, "Penyesuaian deposit belum dapat disimpan.")
		return
	}
	writeJSON(w, status, map[string]string{"id": id, "customer_id": customer, "balance_minor": balance})
}
