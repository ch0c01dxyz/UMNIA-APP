package main

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"strconv"
)

// Restrict the shared invoice calculation to this customer before aggregation.
const customerTotals = rentalTotalsBase + ` AND f.customer_id=$2` + rentalTotalsGroup
const customerRentals = `SELECT d.id,d.starts_at,d.ends_at,i.name AS item,
 coalesce(c.status,CASE WHEN f.id IS NULL THEN 'draft' ELSE 'priced' END) AS status,
 a.serial,c.handed_out_at,c.resolved_at,d.created_at,rec.recorded_at AS recovered_at
 FROM rental_contracts d
 JOIN catalog_items i ON i.workspace_id=d.workspace_id AND i.id=d.catalog_item_id
 LEFT JOIN rental_agreed_prices f ON f.workspace_id=d.workspace_id AND f.rental_contract_id=d.id
 LEFT JOIN rental_custody c ON c.workspace_id=d.workspace_id AND c.rental_agreed_price_id=f.id
 LEFT JOIN physical_assets a ON a.workspace_id=d.workspace_id AND a.id=c.asset_id
 LEFT JOIN asset_recoveries rec ON rec.workspace_id=d.workspace_id AND rec.rental_contract_id=d.id
 WHERE d.workspace_id=$1 AND d.customer_id=$2`

const customerActivitySQL = `WITH rentals AS (` + customerRentals + `),
 summary AS (SELECT count(*) AS contracts,count(*) FILTER(WHERE status='out') AS active FROM rentals),
 entries AS (SELECT * FROM rentals ORDER BY created_at DESC,id LIMIT 10 OFFSET $3)
 SELECT json_build_object('summary',summary,'rows',coalesce((SELECT json_agg(entries ORDER BY created_at DESC,id) FROM entries),'[]')) FROM summary`

const customerBillingSQL = `WITH rentals AS (` + customerRentals + `), totals AS (` + customerTotals + `),
 bills AS (
 SELECT r.*,b.currency,b.total_num::text AS total_minor,b.active_paid_num::text AS paid_minor,
 (b.total_num-b.active_paid_num)::text AS outstanding_minor,b.damage::text AS damage_minor,
 b.exchange_offset::text AS exchange_minor,b.late::text AS late_minor,b.loss::text AS loss_minor,b.reduction::text AS reduction_minor,
 b.total_num-b.active_paid_num AS due,b.bad_payment_currency
 FROM rentals r LEFT JOIN totals b ON b.rental_contract_id=r.id
 ), summary AS (
 SELECT count(*) AS contracts,count(*) FILTER(WHERE status='out') AS active,
 coalesce(sum(due) FILTER(WHERE handed_out_at IS NOT NULL AND currency='IDR'),0)::text AS due_minor,
 coalesce(sum(due) FILTER(WHERE handed_out_at IS NOT NULL AND currency='IDR' AND ends_at<=now()),0)::text AS matured_minor,
 count(*) FILTER(WHERE currency IS NOT NULL AND currency<>'IDR') AS other_currencies
 FROM bills HAVING NOT coalesce(bool_or(bad_payment_currency OR due<0 OR paid_minor::numeric<0),false)
 ), entries AS (
 SELECT outer_bill.*,s.follow_up,s.promised_on,
 EXISTS(SELECT FROM rental_payment_proposals pp JOIN rental_agreed_prices f ON f.id=pp.rental_agreed_price_id
 JOIN totals b ON b.id=f.id WHERE pp.workspace_id=$1 AND pp.rental_contract_id=outer_bill.id AND ` + pendingPaymentCondition + `) AS pending
 FROM (SELECT * FROM bills ORDER BY created_at DESC,id LIMIT 10 OFFSET $3) outer_bill
 LEFT JOIN LATERAL (SELECT follow_up,promised_on FROM rental_collections WHERE workspace_id=$1
 AND rental_contract_id=outer_bill.id AND outer_bill.due>0 ORDER BY revision DESC LIMIT 1) s ON true)
 SELECT json_build_object('summary',summary,'rows',coalesce((SELECT json_agg(to_jsonb(entries)-'due'-'bad_payment_currency' ORDER BY created_at DESC,id) FROM entries),'[]')) FROM summary`

const customerPaymentsSQL = `SELECT p.id,p.rental_contract_id,i.name AS item,p.method,p.currency,
 p.amount_minor::text AS amount_minor,p.approved_at AS at_time,r.approved_at AS reversed_at
 FROM rental_payments p
 JOIN rental_agreed_prices f ON f.workspace_id=p.workspace_id AND f.id=p.rental_agreed_price_id
 JOIN catalog_items i ON i.workspace_id=f.workspace_id AND i.id=f.catalog_item_id
 LEFT JOIN rental_payment_reversals r ON r.workspace_id=p.workspace_id AND r.payment_id=p.id
 WHERE p.workspace_id=$1 AND f.customer_id=$2 ORDER BY p.approved_at DESC,p.id`

const customerCollectionsSQL = `SELECT e.rental_contract_id,i.name AS item,e.note,e.recorded_at AS at_time,e.follow_up,e.promised_on
 FROM rental_collections e JOIN rental_contracts d ON d.workspace_id=e.workspace_id AND d.id=e.rental_contract_id
 JOIN catalog_items i ON i.workspace_id=d.workspace_id AND i.id=d.catalog_item_id
 WHERE e.workspace_id=$1 AND d.customer_id=$2 ORDER BY e.recorded_at DESC,e.rental_contract_id,e.revision DESC`

func (s *server) customerProfile(section string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, no-store")
		customer := r.PathValue("customer")
		page, err := strconv.Atoi(r.URL.Query().Get("page"))
		if !isValidUUID(customer) || err != nil || page < 1 || page > 1000000 || r.URL.RawQuery != "page="+strconv.Itoa(page) {
			writeError(w, 400, "Periksa pelanggan dan nomor halaman.")
			return
		}
		tx, ws, _ := s.workspaceViewTx(w, r)
		if tx == nil {
			return
		}
		defer tx.Rollback()
		ctx := r.Context()
		fail := func() { writeError(w, 500, "Profil pelanggan belum dapat dimuat.") }
		var name, balance, today string
		var rental, manage bool
		var contact json.RawMessage
		err = tx.QueryRowContext(ctx, `SELECT display_name,app.customer_deposit_balance(workspace_id,id,'IDR')::text,
 app.can_assess_damage(workspace_id),app.component_permission(workspace_id,'manage_business_data'),
 coalesce((SELECT to_jsonb(c)-'workspace_id'-'customer_id' FROM customer_contacts c WHERE $3 AND c.workspace_id=$1 AND c.customer_id=$2),'null'::jsonb),
 (now() AT TIME ZONE 'Asia/Jakarta')::date::text
 FROM parties WHERE workspace_id=$1 AND id=$2`, ws, customer, section == "profile").Scan(&name, &balance, &rental, &manage, &contact, &today)
		if err == sql.ErrNoRows {
			writeError(w, 404, "Pelanggan tidak ditemukan.")
			return
		}
		if err != nil {
			fail()
			return
		}
		finance := false
		if rental {
			msg, err := financeGuard(tx, ws)
			if err != nil {
				fail()
				return
			}
			finance = msg == ""
		}
		if section != "profile" && !finance {
			writeError(w, 403, "Riwayat ini memerlukan akses pengelola serta Persewaan dan Keuangan aktif.")
			return
		}
		var data json.RawMessage
		if rental {
			query := customerActivitySQL
			if finance {
				query = customerBillingSQL
			}
			if section != "profile" {
				rows := customerPaymentsSQL
				if section == "collections" {
					rows = customerCollectionsSQL
				}
				query = `WITH entries AS (` + rows + ` LIMIT 11 OFFSET $3)
 SELECT json_build_object('has_more',(SELECT count(*)>10 FROM entries),'rows',
 coalesce((SELECT json_agg(e) FROM (SELECT * FROM entries LIMIT 10) e),'[]'))`
			}
			err = tx.QueryRowContext(ctx, query, ws, customer, (page-1)*10).Scan(&data)
			if err == sql.ErrNoRows {
				writeError(w, 409, "Periksa mata uang dan saldo pembayaran sewa.")
				return
			}
			if err != nil {
				fail()
				return
			}
		}
		if tx.Commit() != nil {
			fail()
			return
		}
		writeJSON(w, 200, map[string]any{"can_manage": manage, "contact": contact, "name": name, "balance_minor": balance, "today": today, "rental": rental, "finance": finance, "data": data})
	}
}
