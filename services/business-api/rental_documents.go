package main

import (
	"database/sql"
	"encoding/json"
	"net/http"
)

// Reprints use the original fact/payment IDs and current posted balances.
// Never expose internal actor IDs, free-form notes or unrelated customer credit.
func (s *server) handleRentalDocuments(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	tx, ws, draft, _ := s.componentTx(w, r, "draft_id")
	if tx == nil {
		return
	}
	defer tx.Rollback()
	var allowed bool
	ctx := r.Context()
	fail := func() { writeError(w, 500, "Dokumen sewa belum dapat disiapkan.") }
	if err := tx.QueryRowContext(ctx, "SELECT app.can_assess_damage($1)", ws).Scan(&allowed); err != nil {
		fail()
		return
	}
	if !allowed {
		writeError(w, 403, "Dokumen memerlukan akses pengelola dan Persewaan aktif.")
		return
	}
	if msg, err := financeGuard(tx, ws); err != nil {
		fail()
		return
	} else if msg != "" {
		writeError(w, 403, "Aktifkan Keuangan untuk membuka dokumen.")
		return
	}
	var report json.RawMessage
	err := tx.QueryRowContext(ctx, `WITH bill AS (`+rentalTotalsSQL+`)
 SELECT json_build_object(
 'profile',(to_jsonb(profile)-'workspace_id'-'revision') -
   CASE WHEN c.handed_out_at IS NOT NULL AND b.total_num>b.active_paid_num
   THEN ARRAY[]::text[] ELSE ARRAY['bank','account','holder'] END,
 'business',w.name,'customer',p.display_name,'item',i.name,'sku',i.sku,
 'starts_at',f.starts_at,'ends_at',f.ends_at,'currency',f.currency,'units',f.units,'rate_minor',f.amount_minor::text,
 'invoice',CASE WHEN c.handed_out_at IS NOT NULL THEN 'INV-'||upper(replace(f.id::text,'-','')) END,
 'handed_out_at',c.handed_out_at,'serial',a.serial,
 'rental_minor',b.total_minor::text,'damage_minor',b.damage::text,'late_minor',b.late::text,'loss_minor',b.loss::text,
 'exchange_minor',b.exchange_offset::text,'reduction_minor',b.reduction::text,'credited_minor',b.credited::text,
 'total_minor',b.total_num::text,'paid_minor',b.active_paid_num::text,'outstanding_minor',(b.total_num-b.active_paid_num)::text,
 'payment_pending',EXISTS(SELECT FROM rental_payment_proposals pp
 WHERE pp.workspace_id=f.workspace_id AND pp.rental_agreed_price_id=f.id
 AND pp.rental_contract_id=f.rental_contract_id AND `+pendingPaymentCondition+`),
 'receipts',coalesce((SELECT json_agg(json_build_object(
 'number','KWT-'||upper(replace(pay.id::text,'-','')),'approved_at',pay.approved_at,
 'method',pay.method,'amount_minor',pay.amount_minor::text,
 'tendered_minor',coalesce(pay.tendered_minor,pay.amount_minor)::text,'excess_action',pay.excess_action
 ) ORDER BY pay.approved_at,pay.id)
 FROM rental_payments pay WHERE pay.workspace_id=f.workspace_id AND pay.rental_agreed_price_id=f.id
 AND pay.rental_contract_id=f.rental_contract_id AND NOT EXISTS
 (SELECT FROM rental_payment_reversals r WHERE r.workspace_id=pay.workspace_id AND r.payment_id=pay.id)),'[]'))
 FROM bill b JOIN rental_agreed_prices f ON f.id=b.id
 JOIN workspaces w ON w.id=f.workspace_id
 LEFT JOIN rental_document_profiles profile ON profile.workspace_id=f.workspace_id
 JOIN parties p ON p.workspace_id=f.workspace_id AND p.id=f.customer_id
 JOIN catalog_items i ON i.workspace_id=f.workspace_id AND i.id=f.catalog_item_id
 LEFT JOIN rental_custody c ON c.workspace_id=f.workspace_id AND c.rental_agreed_price_id=f.id
 LEFT JOIN physical_assets a ON a.workspace_id=c.workspace_id AND a.id=c.asset_id
 WHERE f.workspace_id=$1 AND f.rental_contract_id=$2 AND NOT b.bad_payment_currency
 AND b.active_paid_num BETWEEN 0 AND b.total_num`, ws, draft).Scan(&report)
	if err == sql.ErrNoRows {
		writeError(w, 409, "Periksa harga sewa dan pembayaran sebelum membuka dokumen.")
		return
	}
	if err != nil || tx.Commit() != nil {
		fail()
		return
	}
	writeJSON(w, 200, report)
}
