package main

import (
	"encoding/json"
	"net/http"
)

// Model only the paired entries supported by the cash register. Opening balances,
// rental settlements and deposit liabilities require separate reconciliation.
const editionPreviewSQL = cashBalances + `, entries AS (
 SELECT kind, count(*) AS records, sum(amount_minor) AS amount FROM active_entries GROUP BY kind
)
SELECT json_build_object(
 'cash_minor',cash::text,'debt_minor',debt::text,'loan_receivable_minor',receivable::text,
 'reversals',(SELECT count(*) FROM finance_expenses WHERE workspace_id=$1 AND reverses_id IS NOT NULL),
 'payments',(SELECT count(*) FROM rental_payments WHERE workspace_id=$1),
 'deposits',(SELECT count(*) FROM customer_deposit_movements WHERE workspace_id=$1),
 'unassigned',(SELECT count(*) FROM active_entries WHERE kind NOT IN ('expense','capital') AND btrim(party)=''),
 'journal',CASE WHEN $2::boolean AND EXISTS (
   SELECT FROM module_installations WHERE workspace_id=$1 AND module_id='finance.advanced' AND status='active'
 ) THEN coalesce((SELECT json_agg(json_build_object('recorded_at',recorded_at,'kind',kind,'amount_minor',amount_minor::text)
   ORDER BY recorded_at DESC,id DESC) FROM (
    SELECT id,recorded_at,kind,amount_minor FROM active_entries ORDER BY recorded_at DESC,id DESC LIMIT 20
   ) j),'[]') END,
 'entries',coalesce((SELECT json_agg(json_build_object('kind',kind,'records',records,'amount_minor',amount::text) ORDER BY kind) FROM entries),'[]'))
 FROM balances`

func (s *server) financeEditionPreview(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	if r.URL.RawQuery != "" {
		writeError(w, 400, "Pratinjau tidak memerlukan parameter.")
		return
	}
	tx, ws, actor := s.workspaceViewTx(w, r)
	if tx == nil {
		return
	}
	defer tx.Rollback()
	fail := func() { writeError(w, 500, "Pratinjau belum dapat dimuat.") }
	var owner bool
	if tx.QueryRowContext(r.Context(), "SELECT app.can_adjust_deposit($1)", ws).Scan(&owner) != nil {
		fail()
		return
	}
	if !owner {
		writeError(w, 403, "Pratinjau memerlukan akses Pemilik dan Keuangan aktif.")
		return
	}
	active, err := loadActiveModules(tx, ws)
	if err != nil {
		fail()
		return
	}
	var source moduleManifest
	var keep []activeModule
	target := financeAdvancedID
	for _, m := range active {
		if m.ModuleID == financeModuleID || m.ModuleID == financeAdvancedID {
			if source.ID != "" || !m.Entitled || m.Version != financeModuleVersion {
				writeError(w, 409, "Periksa edisi Keuangan yang aktif.")
				return
			}
			source = m.Manifest
			if m.ModuleID == financeAdvancedID {
				target = financeModuleID
			}
		} else {
			keep = append(keep, m)
		}
	}
	const version = financeModuleVersion
	candidate, found, err := loadManifest(tx, target, version)
	if err != nil || !found || source.ID == "" {
		fail()
		return
	}
	entitled, err := hasEntitlement(tx, ws, target, version)
	if err != nil {
		fail()
		return
	}
	missing, err := s.missingRequirement(tx, ws, actor, candidate, keep)
	if err != nil {
		fail()
		return
	}
	conflict := conflictingModule(candidate, keep) != "" || exclusiveConflict(candidate, keep) != ""
	// Simulate a licensed replacement to distinguish technical dependencies from access.
	proposed := append(keep, activeModule{ModuleID: target, Version: version, Manifest: candidate, Entitled: true})
	stranded, _ := strandedRequirement(source.ID, source, proposed)
	var report json.RawMessage
	if tx.QueryRowContext(r.Context(), editionPreviewSQL, ws, source.ID == financeAdvancedID).Scan(&report) != nil || tx.Commit() != nil {
		fail()
		return
	}
	writeJSON(w, 200, map[string]any{"source": source.ID, "target": target, "version": version, "entitled": entitled, "dependency_conflict": conflict || missing != "" || stranded != "", "report": report})
}
