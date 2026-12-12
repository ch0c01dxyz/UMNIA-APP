package main

import (
	"database/sql"
	"net/http"
)

// Snapshot only the values used during playback. The browser discards its
// in-memory copy when the owner stops playback or leaves the workspace.
func (s *server) handleSimulationSnapshot(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	subject, ok := s.authedSubject(w, r)
	if !ok || !s.requireDB(w) {
		return
	}
	ws, module := r.PathValue("id"), r.PathValue("module")
	if !isValidUUID(ws) || r.URL.RawQuery != "" || r.URL.ForceQuery {
		writeError(w, 400, "Pilihan simulasi tidak valid.")
		return
	}
	var query string
	switch module {
	case "rental.basic":
		query = `SELECT 'Sewa ' || row_number() OVER (ORDER BY accepted_at DESC,id),units,amount_minor FROM rental_agreed_prices WHERE workspace_id=$1 AND currency='IDR' ORDER BY accepted_at DESC,id LIMIT 20`
	case "finance.basic":
		query = `SELECT 'Pembayaran ' || row_number() OVER (ORDER BY approved_at DESC,p.id),1,p.amount_minor FROM rental_payments p WHERE p.workspace_id=$1 AND p.currency='IDR' AND NOT EXISTS(SELECT 1 FROM rental_payment_reversals v WHERE v.workspace_id=p.workspace_id AND v.payment_id=p.id) ORDER BY approved_at DESC,p.id LIMIT 20`
	case "inventory.basic":
		query = `SELECT 'Barang ' || row_number() OVER (ORDER BY i.catalog_item_id),COALESCE(SUM(m.delta),0),0 FROM inventory_items i LEFT JOIN inventory_movements m USING(workspace_id,catalog_item_id) WHERE i.workspace_id=$1 GROUP BY i.catalog_item_id ORDER BY i.catalog_item_id LIMIT 20`
	default:
		writeError(w, 400, "Modul simulasi tidak tersedia.")
		return
	}
	tx, err := beginTenantSnapshot(r.Context(), s.db, subject, ws)
	if err != nil {
		writeError(w, 500, "Salinan belum dapat disiapkan.")
		return
	}
	defer tx.Rollback()
	var allowed bool
	err = tx.QueryRowContext(r.Context(), `SELECT owner_subject_id=$2 AND EXISTS (SELECT 1 FROM module_installations i WHERE i.workspace_id=$1 AND i.module_id=$3 AND i.status='active') FROM workspaces WHERE id=$1`, ws, subject, module).Scan(&allowed)
	if err == sql.ErrNoRows || (err == nil && !allowed) {
		writeError(w, 403, "Salinan memerlukan akses pemilik dan modul aktif.")
		return
	}
	if err != nil {
		writeError(w, 500, "Akses simulasi belum dapat diperiksa.")
		return
	}
	rows, err := tx.QueryContext(r.Context(), query, ws)
	if err != nil {
		writeError(w, 500, "Salinan belum dapat dibaca.")
		return
	}
	defer rows.Close()
	type item struct {
		Label     string `json:"label"`
		Quantity  int64  `json:"quantity"`
		UnitPrice int64  `json:"unitPrice"`
	}
	items := []item{}
	var total int64
	const maxSafe = 1<<53 - 1
	for rows.Next() {
		var x item
		if rows.Scan(&x.Label, &x.Quantity, &x.UnitPrice) != nil || x.Quantity < 0 || x.Quantity > maxSafe || x.UnitPrice < 0 || x.UnitPrice > maxSafe || (x.Quantity > 0 && x.UnitPrice > (maxSafe-total)/x.Quantity) {
			writeError(w, 422, "Angka pada salinan melampaui rentang pemutaran.")
			return
		}
		total += x.Quantity * x.UnitPrice
		items = append(items, x)
	}
	if rows.Err() != nil {
		writeError(w, 500, "Salinan belum selesai dibaca.")
		return
	}
	writeJSON(w, 200, map[string]any{"items": items})
}
