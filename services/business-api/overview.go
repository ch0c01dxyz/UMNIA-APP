package main

import (
	"encoding/json"
	"net/http"
	"time"
)

// One repeatable-read snapshot for the dashboard. Never return inactive modules
// or the transaction, customer and loan details behind financial totals.
func (s *server) handleOverview(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	if r.URL.RawQuery != "" || r.URL.ForceQuery || r.ContentLength != 0 {
		writeError(w, 400, "Permintaan ringkasan tidak valid.")
		return
	}
	tx, ws, _ := s.workspaceViewTx(w, r)
	if tx == nil {
		return
	}
	defer tx.Rollback()
	fail := func() { writeError(w, 500, "Ringkasan usaha belum dapat dimuat.") }
	modules, err := loadActiveModules(tx, ws)
	if err != nil {
		fail()
		return
	}
	ctx := r.Context()
	var now time.Time
	if err := tx.QueryRowContext(ctx, "SELECT now()").Scan(&now); err != nil {
		fail()
		return
	}
	result := map[string]any{"reported_at": now}
	active := map[string]bool{}
	for _, m := range modules {
		if m.Entitled && m.Version == "0.1.0" {
			active[m.ModuleID] = true
		}
	}
	if active["rental.basic"] {
		var rentals json.RawMessage
		err = tx.QueryRowContext(ctx, `WITH open AS (
 SELECT r.id,r.ends_at, r.ends_at<=now() overdue,
 (r.ends_at AT TIME ZONE 'Asia/Jakarta')::date=(now() AT TIME ZONE 'Asia/Jakarta')::date today
 FROM rental_custody c JOIN rental_contracts r ON r.workspace_id=c.workspace_id AND r.id=c.rental_contract_id
 WHERE c.workspace_id=$1 AND c.status='out'
 )
 SELECT json_build_object('out',count(*),'late',count(*) FILTER (WHERE overdue),
 'today',count(*) FILTER (WHERE today AND NOT overdue),
 'next_id',(SELECT id FROM open WHERE overdue OR today ORDER BY ends_at,id LIMIT 1)) FROM open`, ws).Scan(&rentals)
		if err != nil {
			fail()
			return
		}
		result["rental"] = rentals
	}
	if active[inventoryModuleID] {
		var stock json.RawMessage
		err = tx.QueryRowContext(ctx, `WITH quantities AS (
 SELECT i.catalog_item_id,coalesce(sum(m.delta),0) quantity
 FROM inventory_items i JOIN catalog_items c ON c.workspace_id=i.workspace_id AND c.id=i.catalog_item_id AND c.status='active'
 LEFT JOIN inventory_movements m ON m.workspace_id=i.workspace_id AND m.catalog_item_id=i.catalog_item_id
 WHERE i.workspace_id=$1 GROUP BY i.catalog_item_id)
 SELECT json_build_object('tracked',count(*),'empty',count(*) FILTER(WHERE quantity<=0)) FROM quantities`, ws).Scan(&stock)
		if err != nil {
			fail()
			return
		}
		result["stock"] = stock
	}
	if active[financeModuleID] || active[financeAdvancedID] {
		var allowed bool
		err = tx.QueryRowContext(ctx, `SELECT app.can_adjust_deposit($1)`, ws).Scan(&allowed)
		if err != nil {
			fail()
			return
		}
		if allowed {
			var money json.RawMessage
			month := now.In(time.FixedZone("WIB", 7*3600)).Format("2006-01")
			err = tx.QueryRowContext(ctx, financeReportSQL+`
 SELECT json_build_object('income',income::text,'expense',expense::text,'net',(income-expense)::text,'cash',cash::text,
 'available',(SELECT (amount_minor-expense)::text FROM budget WHERE amount_minor>0),
 'overdue',(SELECT count(*) FROM schedule WHERE days_left<0),
 'upcoming',(SELECT count(*) FROM schedule WHERE days_left BETWEEN 0 AND 7))
 FROM balances CROSS JOIN totals`, ws, month+"-01").Scan(&money)
			if err != nil {
				fail()
				return
			}
			result["finance"] = money
			if active["rental.basic"] {
				var pending json.RawMessage
				err = tx.QueryRowContext(ctx, rentalReceivablesSQL+`,
 reversals AS (SELECT rp.rental_contract_id,rp.proposed_at,rp.id
 FROM rental_payment_reversal_proposals rp WHERE rp.workspace_id=$1 AND NOT EXISTS
 (SELECT FROM rental_payment_reversals r WHERE r.workspace_id=rp.workspace_id AND r.payment_id=rp.payment_id))
 , losses AS (SELECT p.rental_contract_id,p.recorded_at,p.proposal_id
 FROM rental_loss_proposals p LEFT JOIN rental_loss_decisions d USING(workspace_id,rental_contract_id,proposal_id)
 LEFT JOIN asset_recoveries a USING(workspace_id,rental_contract_id)
 WHERE p.workspace_id=$1 AND d.approved IS NULL AND a.rental_contract_id IS NULL)
 SELECT json_build_object('rent_due',(SELECT count(*) FROM bills WHERE matured AND NOT pending),
 'rent_soon',(SELECT count(*) FROM bills WHERE NOT matured AND days_past>=-7 AND NOT pending),
 'rent_id',(SELECT rental_contract_id FROM bills WHERE NOT pending AND days_past>=-7 ORDER BY ends_at,rental_contract_id LIMIT 1),
 'losses',(SELECT count(*) FROM losses),
 'loss_id',(SELECT rental_contract_id FROM losses ORDER BY recorded_at,proposal_id LIMIT 1),
 'count',count(*),'next_id',(SELECT rental_contract_id FROM pending ORDER BY proposed_at,id LIMIT 1),
 'reversals',(SELECT count(*) FROM reversals),
 'reversal_id',(SELECT rental_contract_id FROM reversals ORDER BY proposed_at,id LIMIT 1)) FROM pending`, ws).Scan(&pending)
				if err != nil {
					fail()
					return
				}
				result["pending"] = pending
			}
		}
	}
	if tx.Commit() != nil {
		fail()
		return
	}
	writeJSON(w, 200, result)
}
