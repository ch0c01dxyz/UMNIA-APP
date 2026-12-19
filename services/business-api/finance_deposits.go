package main

import (
	"encoding/json"
	"net/http"
	"strings"
)

// A single statement keeps the Excel totals and customer rows on the same snapshot.
func (s *server) handleFinanceDeposits(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	month, page, ok := financePeriod(w, r)
	if !ok {
		return
	}
	limit := 20
	export := strings.HasSuffix(r.URL.Path, "/export")
	if export {
		if page != 1 {
			writeError(w, 400, "Ekspor dimulai dari halaman pertama.")
			return
		}
		limit = 10000
	}
	tx, ws, _ := s.workspaceViewTx(w, r)
	if tx == nil {
		return
	}
	defer tx.Rollback()
	var allowed bool
	if err := tx.QueryRowContext(r.Context(), "SELECT app.can_adjust_deposit($1)", ws).Scan(&allowed); err != nil {
		writeError(w, 500, "Akses laporan belum dapat diperiksa.")
		return
	}
	if !allowed {
		writeError(w, 403, "Laporan deposit memerlukan akses Pemilik dan Keuangan Sederhana aktif.")
		return
	}
	var report json.RawMessage
	var count int
	err := tx.QueryRowContext(r.Context(), depositReportSQL, ws, month+"-01", limit, (page-1)*limit).Scan(&report, &count)
	if err != nil || tx.Commit() != nil {
		writeError(w, 500, "Laporan deposit belum dapat dimuat.")
		return
	}
	if export && count > limit {
		writeError(w, 409, "Laporan melebihi batas 10.000 pelanggan untuk satu ekspor.")
		return
	}
	writeJSON(w, 200, report)
}

// Reconcile the signed journal with active payments (excluding reversals),
// adjustments and exchange/recovery credits, then roll back later movements.
const depositReportSQL = `WITH bounds AS (
 SELECT $2::date::timestamp AT TIME ZONE 'Asia/Jakarta' lo,
 ($2::date+interval '1 month') AT TIME ZONE 'Asia/Jakarta' hi
), movements AS (
 SELECT customer_id,kind,at_time,delta_minor FROM customer_deposit_movements
 WHERE workspace_id=$1 AND currency='IDR'
), journal AS (
 SELECT customer_id,coalesce(sum(delta_minor) FILTER(WHERE at_time<lo),0) AS opening,
 coalesce(sum(delta_minor) FILTER(WHERE at_time>=lo AND at_time<hi AND delta_minor>0),0) AS incoming,
 -coalesce(sum(delta_minor) FILTER(WHERE at_time>=lo AND at_time<hi AND delta_minor<0),0) AS outgoing,
 coalesce(sum(delta_minor) FILTER(WHERE at_time>=hi),0) AS later
 FROM movements CROSS JOIN bounds GROUP BY customer_id
), active AS (
 SELECT f.customer_id,CASE WHEN p.method='deposit' THEN -p.amount_minor ELSE p.tendered_minor-p.amount_minor END AS amount
 FROM rental_payments p JOIN rental_agreed_prices f ON f.workspace_id=p.workspace_id AND f.id=p.rental_agreed_price_id
 WHERE p.workspace_id=$1 AND f.currency='IDR' AND (p.method='deposit' OR p.excess_action='deposit')
 AND NOT EXISTS (SELECT FROM rental_payment_reversals r WHERE r.workspace_id=p.workspace_id AND r.payment_id=p.id)
 UNION ALL
 SELECT customer_id,delta_minor FROM customer_deposit_adjustments WHERE workspace_id=$1
 UNION ALL
 SELECT f.customer_id,c.deposit_minor FROM rental_bill_credits c JOIN rental_agreed_prices f USING(workspace_id,rental_contract_id)
 WHERE c.workspace_id=$1 AND f.currency='IDR'
 UNION ALL
 SELECT x.customer_id,x.deposit_minor FROM rental_exchange_amounts x JOIN rental_exchanges e USING(workspace_id,replacement_draft)
 WHERE x.workspace_id=$1 AND x.currency='IDR' AND x.deposit_minor>0
 AND NOT EXISTS (SELECT FROM rental_bill_credits c WHERE c.workspace_id=e.workspace_id AND c.source_draft=e.original_draft AND c.kind='exchange')
), actual AS (
 SELECT customer_id,sum(amount) AS balance FROM active GROUP BY customer_id
), balances AS (
 SELECT customer_id,coalesce(opening,0) AS opening,coalesce(incoming,0) AS incoming,coalesce(outgoing,0) AS outgoing,
 coalesce(balance,0)-coalesce(later,0) AS closing,
 coalesce(opening+incoming-outgoing+later,0)-coalesce(balance,0) AS difference
 FROM journal FULL JOIN actual USING(customer_id)
), customers AS (
 SELECT b.*,p.display_name FROM balances b JOIN parties p ON p.workspace_id=$1 AND p.id=b.customer_id
 WHERE opening<>0 OR incoming<>0 OR outgoing<>0 OR closing<>0
), sources AS (
 SELECT kind,coalesce(sum(delta_minor) FILTER(WHERE delta_minor>0),0)::text AS incoming_minor,
 (-coalesce(sum(delta_minor) FILTER(WHERE delta_minor<0),0))::text AS outgoing_minor,count(*) AS entries
 FROM movements CROSS JOIN bounds WHERE at_time>=lo AND at_time<hi GROUP BY kind
), detail AS (
 SELECT customer_id,display_name,opening::text AS opening_minor,incoming::text AS incoming_minor,
 outgoing::text AS outgoing_minor,closing::text AS closing_minor,difference::text AS difference_minor
 FROM customers ORDER BY (difference<>0 OR closing<0) DESC,closing DESC,display_name,customer_id LIMIT $3 OFFSET $4
)
SELECT json_build_object('opening_minor',coalesce(sum(opening),0)::text,
 'incoming_minor',coalesce(sum(incoming),0)::text,'outgoing_minor',coalesce(sum(outgoing),0)::text,
 'closing_minor',coalesce(sum(closing),0)::text,'customers',count(*),
 'issues',count(*) FILTER(WHERE difference<>0 OR closing<0),
 'sources',coalesce((SELECT json_agg(sources ORDER BY kind) FROM sources),'[]'),
 'rows',coalesce((SELECT json_agg(detail ORDER BY (difference_minor<>'0' OR closing_minor::numeric<0) DESC,closing_minor::numeric DESC,display_name,customer_id) FROM detail),'[]')
),count(*) FROM customers`
