package main

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
)

// Use the same actionable proposals for invoices, the dashboard and collections.
// pp is the proposal, b the totals and f the agreed rental price.
const pendingPaymentCondition = `pp.currency=b.currency
 AND pp.amount_minor<=b.total_num-b.active_paid_num
 AND (pp.tendered_minor IS NULL OR pp.amount_minor=b.total_num-b.active_paid_num)
 AND (pp.method<>'deposit' OR pp.amount_minor<=app.customer_deposit_balance(f.workspace_id,f.customer_id,f.currency))
 AND NOT EXISTS (SELECT FROM rental_payments p WHERE p.workspace_id=pp.workspace_id AND p.proposal_id=pp.id)`

// Only handed-over rentals are collectible. Physical return does not settle a bill.
// The agreed instant determines lateness, WIB calendar dates determine age.
// Materialize eligible proposals once to avoid rescanning all totals per bill.
const rentalReceivablesSQL = `WITH totals AS (` + rentalTotalsSQL + `),
 pending AS MATERIALIZED (
 SELECT pp.rental_contract_id,pp.proposed_at,pp.id
 FROM rental_payment_proposals pp JOIN totals b ON b.id=pp.rental_agreed_price_id
 JOIN rental_agreed_prices f ON f.id=b.id AND f.workspace_id=pp.workspace_id
 WHERE pp.workspace_id=$1 AND ` + pendingPaymentCondition + `
 ), bills AS (SELECT f.rental_contract_id,f.customer_id,f.catalog_item_id,
 c.handed_out_at,f.ends_at,b.total_num,b.active_paid_num,b.total_num-b.active_paid_num AS due,
 f.ends_at<=now() AS matured,
 (now() AT TIME ZONE 'Asia/Jakarta')::date-(c.handed_out_at AT TIME ZONE 'Asia/Jakarta')::date AS age_days,
 (now() AT TIME ZONE 'Asia/Jakarta')::date-(f.ends_at AT TIME ZONE 'Asia/Jakarta')::date AS days_past,
 f.rental_contract_id IN (SELECT rental_contract_id FROM pending) AS pending
 FROM totals b JOIN rental_agreed_prices f ON f.id=b.id
 JOIN rental_custody c ON c.workspace_id=f.workspace_id AND c.rental_agreed_price_id=f.id
 WHERE f.workspace_id=$1 AND f.currency='IDR' AND b.total_num>b.active_paid_num)`

const receivablesReportSQL = rentalReceivablesSQL + `, scheduled AS (
 SELECT b.*,latest.follow_up,latest.promised_on,
 CASE WHEN NOT b.pending AND least(latest.follow_up,latest.promised_on)<=(now() AT TIME ZONE 'Asia/Jakarta')::date
 THEN least(latest.follow_up,latest.promised_on) END AS action_date
 FROM bills b
 LEFT JOIN LATERAL (SELECT follow_up,promised_on FROM rental_collections
 WHERE workspace_id=$1 AND rental_contract_id=b.rental_contract_id ORDER BY revision DESC LIMIT 1) latest ON true
), detail AS (
 SELECT b.rental_contract_id,p.display_name,i.name AS item,b.handed_out_at,b.ends_at,b.age_days,b.days_past,b.matured,b.pending,b.follow_up,b.promised_on,b.action_date,
 b.total_num::text AS total_minor,b.active_paid_num::text AS paid_minor,b.due::text AS outstanding_minor
 FROM (SELECT * FROM scheduled ORDER BY action_date,ends_at,rental_contract_id LIMIT $2 OFFSET $3) b
 JOIN parties p ON p.workspace_id=$1 AND p.id=b.customer_id
 JOIN catalog_items i ON i.workspace_id=$1 AND i.id=b.catalog_item_id
)
 SELECT json_build_object('reported_at',now(),'today',(now() AT TIME ZONE 'Asia/Jakarta')::date,'count',count(*),
 'outstanding_minor',coalesce(sum(due),0)::text,
 'matured_minor',coalesce(sum(due) FILTER(WHERE matured),0)::text,
 'matured_count',count(*) FILTER(WHERE matured),
 'upcoming_count',count(*) FILTER(WHERE NOT matured AND days_past>=-7),
 'action_count',count(action_date),
 'partial_count',count(*) FILTER(WHERE active_paid_num>0),
 'rows',coalesce((SELECT json_agg(detail ORDER BY action_date,ends_at,rental_contract_id) FROM detail),'[]')),
 count(*) FROM scheduled`

func (s *server) handleRentalReceivables(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	page, err := strconv.Atoi(r.URL.Query().Get("page"))
	export := strings.HasSuffix(r.URL.Path, "/export")
	if err != nil || page < 1 || page > 1000000 || r.URL.RawQuery != "page="+strconv.Itoa(page) || (export && page != 1) {
		writeError(w, 400, "Halaman laporan tidak valid.")
		return
	}
	tx, ws, _ := s.workspaceViewTx(w, r)
	if tx == nil {
		return
	}
	defer tx.Rollback()
	var allowed bool
	if err := tx.QueryRowContext(r.Context(), "SELECT app.can_adjust_deposit($1) AND app.can_manage_rental_settings($1)", ws).Scan(&allowed); err != nil {
		writeError(w, 500, "Akses laporan belum dapat diperiksa.")
		return
	}
	if !allowed {
		writeError(w, 403, "Piutang sewa memerlukan akses Pemilik serta fitur Keuangan dan Persewaan aktif.")
		return
	}
	limit := 20
	if export {
		limit = 10000
	}
	var report json.RawMessage
	var count int
	if err := tx.QueryRowContext(r.Context(), receivablesReportSQL, ws, limit, (page-1)*limit).Scan(&report, &count); err != nil || tx.Commit() != nil {
		writeError(w, 500, "Laporan piutang sewa belum dapat dimuat.")
		return
	}
	if export && count > limit {
		writeError(w, 409, "Ekspor dibatasi hingga 10.000 tagihan.")
		return
	}
	writeJSON(w, 200, report)
}
