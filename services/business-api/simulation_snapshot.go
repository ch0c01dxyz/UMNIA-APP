package main

import (
	"context"
	"database/sql"
	"net/http"
)

var simulationSamples = map[string]string{
	"rental.basic":    `SELECT 'Sewa ' || row_number() OVER (ORDER BY accepted_at DESC,id),units,amount_minor FROM rental_agreed_prices WHERE workspace_id=$1 AND currency='IDR' ORDER BY accepted_at DESC,id LIMIT 20`,
	"finance.basic":   `SELECT 'Pembayaran ' || row_number() OVER (ORDER BY approved_at DESC,p.id),1,p.amount_minor FROM rental_payments p WHERE p.workspace_id=$1 AND p.currency='IDR' AND NOT EXISTS(SELECT 1 FROM rental_payment_reversals v WHERE v.workspace_id=p.workspace_id AND v.payment_id=p.id) ORDER BY approved_at DESC,p.id LIMIT 20`,
	"inventory.basic": `SELECT 'Barang ' || row_number() OVER (ORDER BY i.catalog_item_id),COALESCE(SUM(m.delta),0),0 FROM inventory_items i LEFT JOIN inventory_movements m USING(workspace_id,catalog_item_id) WHERE i.workspace_id=$1 GROUP BY i.catalog_item_id ORDER BY i.catalog_item_id LIMIT 20`,
}

const simulationModulesSQL = `SELECT CASE WHEN i.module_id='finance.advanced' THEN 'finance.basic' ELSE i.module_id END FROM workspaces w
	JOIN module_installations i ON i.workspace_id=w.id
	JOIN module_registry r USING(module_id, version)
	JOIN module_entitlements e USING(workspace_id,module_id,version)
	WHERE w.id=$1 AND app.has_permission(w.id,$2,'view_workspace')
	AND i.status='active' AND i.version='0.1.0'`

func availableSimulationModules(ctx context.Context, tx *sql.Tx, workspace, subject string) ([]string, error) {
	rows, err := tx.QueryContext(ctx, simulationModulesSQL, workspace, subject)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	modules := []string{}
	for rows.Next() {
		var module string
		if err := rows.Scan(&module); err != nil {
			return nil, err
		}
		if _, ok := simulationSamples[module]; ok {
			modules = append(modules, module)
		}
	}
	return modules, rows.Err()
}

// Permission and data are read in the same tenant snapshot.
func canReadSimulation(ctx context.Context, tx *sql.Tx, workspace, subject, module string) (bool, error) {
	var allowed bool
	err := tx.QueryRowContext(ctx, "SELECT EXISTS ("+simulationModulesSQL+" AND w.owner_subject_id=$2 AND (i.module_id=$3 OR ($3='finance.basic' AND i.module_id='finance.advanced')))", workspace, subject, module).Scan(&allowed)
	return allowed, err
}

// Only a coarse range leaves the workspace when an owner requests tailored examples.
func simulationBaseline(ctx context.Context, tx *sql.Tx, workspace, module string) (string, error) {
	rangeSQL := `CASE
		WHEN avg(price) IS NULL THEN 'Belum ada catatan rupiah.'
		WHEN avg(price)<10000 THEN 'Rata-rata nominal di bawah Rp10.000.'
		WHEN avg(price)<100000 THEN 'Rata-rata nominal Rp10.000 hingga di bawah Rp100.000.'
		WHEN avg(price)<1000000 THEN 'Rata-rata nominal Rp100.000 hingga di bawah Rp1.000.000.'
		ELSE 'Rata-rata nominal minimal Rp1.000.000.' END`
	if module == "inventory.basic" {
		rangeSQL = `CASE
			WHEN avg(quantity) IS NULL THEN 'Belum ada catatan stok.'
			WHEN avg(quantity)<10 THEN 'Rata-rata stok kurang dari 10 unit.'
			WHEN avg(quantity)<100 THEN 'Rata-rata stok 10 sampai 99 unit.'
			ELSE 'Rata-rata stok minimal 100 unit.' END`
	}
	var band string
	query := "SELECT " + rangeSQL + " FROM (" + simulationSamples[module] + ") sample(label,quantity,price)"
	err := tx.QueryRowContext(ctx, query, workspace).Scan(&band)
	return band, err
}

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
	query, ok := simulationSamples[module]
	if !ok {
		writeError(w, 400, "Modul simulasi tidak tersedia.")
		return
	}
	tx, err := beginTenantSnapshot(r.Context(), s.db, subject, ws)
	if err != nil {
		writeError(w, 500, "Salinan belum dapat disiapkan.")
		return
	}
	defer tx.Rollback()
	allowed, err := canReadSimulation(r.Context(), tx, ws, subject, module)
	if err == nil && !allowed {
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
	writeJSON(w, 200, map[string]any{"workspace_id": ws, "module": module, "items": items})
}
