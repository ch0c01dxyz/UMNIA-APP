package main

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

type collectionInput struct {
	Revision *int    `json:"revision"`
	Balance  string  `json:"outstanding_minor"`
	Note     string  `json:"note"`
	Follow   *string `json:"follow_up"`
	Promise  *string `json:"promised_on"`
}

func validCollectionDate(value, previous, today string) bool {
	if value == "" {
		return true
	}
	_, err := time.Parse(time.DateOnly, value)
	return err == nil && (value >= today || value == previous)
}

func (s *server) handleRentalCollections(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	draft := r.PathValue("draft_id")
	save := r.Method == http.MethodPost
	var input collectionInput
	page := 1
	if !save && r.URL.RawQuery != "" {
		page, _ = strconv.Atoi(r.URL.Query().Get("page"))
	}
	if !isValidUUID(draft) || page < 1 || page > 1000000 || (r.URL.RawQuery != "" && (save || r.URL.RawQuery != "page="+strconv.Itoa(page))) {
		writeError(w, 400, "Periksa alamat riwayat penagihan.")
		return
	}
	if save {
		if decodeStrictJSON(w, r, &input) != nil || input.Revision == nil || *input.Revision < 0 || input.Follow == nil || input.Promise == nil || input.Balance == "" {
			writeError(w, 400, "Periksa data penagihan.")
			return
		}
		input.Note = strings.TrimSpace(strings.ReplaceAll(input.Note, "\r\n", "\n"))
		if input.Note == "" || utf8.RuneCountInString(input.Note) > 500 || strings.IndexFunc(input.Note, func(c rune) bool { return unicode.IsControl(c) && c != '\n' }) >= 0 {
			writeError(w, 400, "Tulis hasil penagihan dalam 1 sampai 500 karakter.")
			return
		}
	}
	tx, ws, actor := s.workspaceViewTx(w, r)
	if tx == nil {
		return
	}
	defer tx.Rollback()
	ctx := r.Context()
	fail := func() { writeError(w, 500, "Riwayat penagihan belum dapat diproses.") }
	if save && lockWorkspace(tx, ws) != nil {
		fail()
		return
	}
	var allowed bool
	if tx.QueryRowContext(ctx, "SELECT app.can_assess_damage($1)", ws).Scan(&allowed) != nil {
		fail()
		return
	}
	if !allowed {
		writeError(w, 403, "Penagihan memerlukan akses pengelola dan Persewaan aktif.")
		return
	}
	if msg, err := financeGuard(tx, ws); err != nil {
		fail()
		return
	} else if msg != "" {
		writeError(w, 403, "Aktifkan Keuangan untuk melihat penagihan.")
		return
	}

	var today, balance, follow, promise string
	var pending bool
	var rev int
	err := tx.QueryRowContext(ctx, `WITH totals AS (`+rentalTotalsSQL+`)
 SELECT (statement_timestamp() AT TIME ZONE 'Asia/Jakarta')::date::text,
 (b.total_num-b.active_paid_num)::text,
 EXISTS(SELECT FROM rental_payment_proposals pp WHERE pp.workspace_id=f.workspace_id
 AND pp.rental_agreed_price_id=f.id AND pp.rental_contract_id=f.rental_contract_id AND `+pendingPaymentCondition+`),
 coalesce(last.revision,0),coalesce(last.follow_up::text,''),coalesce(last.promised_on::text,'')
 FROM totals b JOIN rental_agreed_prices f ON b.id=f.id
 JOIN rental_custody c ON c.workspace_id=f.workspace_id AND c.rental_agreed_price_id=f.id
 LEFT JOIN LATERAL (SELECT revision,follow_up,promised_on FROM rental_collections
 WHERE workspace_id=$1 AND rental_contract_id=$2 ORDER BY revision DESC LIMIT 1) last ON true
 WHERE f.workspace_id=$1 AND f.rental_contract_id=$2 AND c.handed_out_at IS NOT NULL AND f.currency='IDR'
 AND NOT b.bad_payment_currency AND b.active_paid_num BETWEEN 0 AND b.total_num`, ws, draft).Scan(&today, &balance, &pending, &rev, &follow, &promise)
	if err == sql.ErrNoRows {
		writeError(w, 409, "Riwayat tersedia untuk sewa rupiah setelah barang diserahkan.")
		return
	}
	if err != nil {
		fail()
		return
	}
	if save {
		if balance == "0" || pending || balance != input.Balance || rev != *input.Revision {
			writeError(w, 409, "Tagihan atau jadwal berubah. Muat ulang riwayat dan periksa pembayaran.")
			return
		}
		if !validCollectionDate(*input.Follow, follow, today) || !validCollectionDate(*input.Promise, promise, today) {
			writeError(w, 400, "Gunakan tanggal hari ini atau setelahnya untuk jadwal baru (WIB).")
			return
		}
		rev++
		follow, promise = *input.Follow, *input.Promise
		_, err = tx.ExecContext(ctx, `INSERT INTO rental_collections(workspace_id,rental_contract_id,revision,recorded_by,note,follow_up,promised_on)
 VALUES($1,$2,$3,$4,$5,NULLIF($6,'')::date,NULLIF($7,'')::date)`, ws, draft, rev, actor, input.Note, follow, promise)
		if err != nil || writeBusinessAudit(tx, ws, actor, "rental_collection_recorded", "rental_contract", draft, "{}") != nil {
			fail()
			return
		}
	}
	var rows json.RawMessage
	var more bool
	err = tx.QueryRowContext(ctx, `WITH entries AS (
 SELECT revision,recorded_at,note,follow_up,promised_on,recorded_by=$3::uuid AS mine
 FROM rental_collections WHERE workspace_id=$1 AND rental_contract_id=$2
 ORDER BY revision DESC LIMIT 11 OFFSET $4)
 SELECT (SELECT count(*)>10 FROM entries), coalesce(json_agg(entry ORDER BY revision DESC),'[]')
 FROM (SELECT * FROM entries ORDER BY revision DESC LIMIT 10) entry`, ws, draft, actor, (page-1)*10).Scan(&more, &rows)
	if err != nil || tx.Commit() != nil {
		fail()
		return
	}
	status := 200
	if save {
		status = 201
	}
	writeJSON(w, status, map[string]any{"today": today, "revision": rev, "outstanding_minor": balance, "pending": pending, "follow_up": follow, "promised_on": promise, "has_more": more, "rows": rows})
}
