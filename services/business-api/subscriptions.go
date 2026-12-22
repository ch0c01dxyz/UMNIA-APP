package main

import (
	"encoding/json"
	"net/http"
	"regexp"
	"strconv"
	"strings"
)

var (
	subscriptionVoucher   = regexp.MustCompile(`^[A-Z0-9_-]{2,32}$`)
	subscriptionReference = regexp.MustCompile(`^[A-Z0-9._/-]{3,80}$`)
	subscriptionAmount    = regexp.MustCompile(`^(0|[1-9][0-9]{0,11})$`)
	subscriptionRevision  = regexp.MustCompile(`^[0-9a-f]{32}$`)
)

type subscriptionSelection struct {
	ID        string `json:"id"`
	Channel   string `json:"channel"`
	Discount  string `json:"discount,omitempty"`
	Voucher   string `json:"voucher,omitempty"`
	Reference string `json:"reference,omitempty"`
	Amount    string `json:"amount,omitempty"`
	Revision  string `json:"revision,omitempty"`
}

func (in *subscriptionSelection) valid(checkout bool) bool {
	in.Voucher = strings.ToUpper(strings.TrimSpace(in.Voucher))
	in.Reference = strings.ToUpper(strings.TrimSpace(in.Reference))
	if !isValidUUID(in.ID) || !isValidUUID(in.Channel) ||
		(in.Discount != "" && (!isValidUUID(in.Discount) || in.Voucher != "")) ||
		(in.Voucher != "" && !subscriptionVoucher.MatchString(in.Voucher)) {
		return false
	}
	if !checkout {
		return in.Amount == "" && in.Reference == "" && in.Revision == ""
	}
	return subscriptionReference.MatchString(in.Reference) && subscriptionAmount.MatchString(in.Amount) && subscriptionRevision.MatchString(in.Revision)
}

func (s *server) handleSubscription(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	subject, ok := s.authedSubject(w, r)
	if !ok || !s.requireDB(w) {
		return
	}
	ws := r.PathValue("id")
	invalid := func() { writeError(w, 400, "Periksa paket, metode pembayaran, dan isian Anda.") }
	if !isValidUUID(ws) || r.URL.ForceQuery {
		invalid()
		return
	}
	op := "catalog"
	var payload []byte
	if r.Method == "GET" {
		page := 1
		if r.URL.RawQuery != "" {
			n, err := strconv.Atoi(r.URL.Query().Get("page"))
			if err != nil || n < 1 || n > 1000000 || r.URL.RawQuery != "page="+strconv.Itoa(n) {
				invalid()
				return
			}
			page = n
		}
		if r.ContentLength != 0 {
			invalid()
			return
		}
		payload, _ = json.Marshal(map[string]int{"page": page})
	} else if r.Pattern == "POST /workspaces/{id}/subscriptions/cancel" || r.Pattern == "POST /workspaces/{id}/subscriptions/trial" {
		var input struct {
			ID string `json:"id"`
		}
		if r.URL.RawQuery != "" || decodeStrictJSON(w, r, &input) != nil || !isValidUUID(input.ID) {
			invalid()
			return
		}
		op = "cancel"
		if strings.HasSuffix(r.Pattern, "/trial") {
			op = "trial"
		}
		payload, _ = json.Marshal(input)
	} else {
		op = "quote"
		if r.Pattern == "POST /workspaces/{id}/subscriptions/checkout" {
			op = "checkout"
		}
		var input subscriptionSelection
		if r.URL.RawQuery != "" || decodeStrictJSON(w, r, &input) != nil || !input.valid(op == "checkout") {
			invalid()
			return
		}
		payload, _ = json.Marshal(input)
	}
	unavailable := func() {
		writeError(w, 503, "Layanan langganan belum tersedia. Periksa riwayat sebelum mengirim ulang bukti.")
	}
	tx, err := beginTenant(s.db, subject, ws)
	if err != nil {
		unavailable()
		return
	}
	defer tx.Rollback()
	ctx := r.Context()
	var owner bool
	if tx.QueryRowContext(ctx, "SELECT app.is_workspace_owner($1) AND app.is_member($1,$2)", ws, subject).Scan(&owner) != nil {
		unavailable()
		return
	}
	if !owner {
		writeError(w, 403, "Hanya Pemilik yang dapat mengelola langganan Usaha ini.")
		return
	}
	var result json.RawMessage
	if tx.QueryRowContext(ctx, "SELECT app.owner_subscription($1,$2,$3::jsonb)", ws, op, string(payload)).Scan(&result) != nil {
		unavailable()
		return
	}
	var status struct {
		OK *bool `json:"ok"`
	}
	if len(result) == 0 || result[0] != '{' || json.Unmarshal(result, &status) != nil {
		unavailable()
		return
	}
	if status.OK != nil && !*status.OK {
		writeError(w, 409, "Periksa paket, promo, akses modul, atau nomor bukti. Muat ulang sebelum mencoba lagi.")
		return
	}
	if tx.Commit() != nil {
		unavailable()
		return
	}
	writeJSON(w, 200, result)
}
