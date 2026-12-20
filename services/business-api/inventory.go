package main

import (
	"database/sql"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5/pgconn"
)

const inventoryModuleID = "inventory.basic"
const inventoryModuleVersion = "0.1.0"

const inventoryBalanceSQL = `
	SELECT page.catalog_item_id, page.sku, page.name, page.unit, COALESCE((
		SELECT SUM(m.delta) FROM inventory_movements m
		WHERE m.workspace_id = $1 AND m.catalog_item_id = page.catalog_item_id
	), 0)::text
	FROM (
		SELECT i.catalog_item_id, c.sku, c.name, i.unit
		FROM inventory_items i
		JOIN catalog_items c ON c.workspace_id = i.workspace_id AND c.id = i.catalog_item_id
		WHERE i.workspace_id = $1
		ORDER BY c.sku, i.catalog_item_id LIMIT $2 OFFSET $3
	) page
	ORDER BY page.sku, page.catalog_item_id`

type inventoryStock struct {
	ItemID   string `json:"catalog_item_id"`
	SKU      string `json:"sku"`
	Name     string `json:"name"`
	Unit     string `json:"unit"`
	Quantity string `json:"quantity"`
}

type inventoryMovement struct {
	ItemName    string `json:"item_name,omitempty"`
	ID          string `json:"id"`
	WorkspaceID string `json:"workspace_id"`
	ItemID      string `json:"catalog_item_id"`
	Unit        string `json:"unit"`
	Kind        string `json:"kind"`
	Delta       string `json:"delta"`
	Quantity    string `json:"quantity"`
	Reference   string `json:"source_reference"`
	ReversesID  string `json:"reverses_id,omitempty"`
	Reason      string `json:"reason,omitempty"`
	RecordedBy  string `json:"recorded_by"`
	RecordedAt  string `json:"recorded_at"`
	Reversed    bool   `json:"reversed,omitempty"`
}

type inventoryRequest struct {
	ItemID     string  `json:"catalog_item_id"`
	Kind       string  `json:"kind"`
	Quantity   *string `json:"quantity"`
	Reference  string  `json:"source_reference"`
	ReversesID string  `json:"reverses_id"`
	Reason     string  `json:"reason"`
}

const inventoryMovementColumns = `id, workspace_id, catalog_item_id, unit, kind, delta,
	source_reference, COALESCE(reverses_id::text, ''), COALESCE(reason, ''), recorded_by, recorded_at`

func scanInventoryMovement(row interface{ Scan(...any) error }, extra ...any) (inventoryMovement, error) {
	var m inventoryMovement
	var delta int64
	var at time.Time
	fields := []any{&m.ID, &m.WorkspaceID, &m.ItemID, &m.Unit, &m.Kind, &delta,
		&m.Reference, &m.ReversesID, &m.Reason, &m.RecordedBy, &at, &m.Reversed}
	err := row.Scan(append(fields, extra...)...)
	m.Delta = strconv.FormatInt(delta, 10)
	m.Quantity = strings.TrimPrefix(m.Delta, "-")
	m.RecordedAt = formatRentalTimeUTC(at)
	return m, err
}

func inventoryTrackingConflict(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23514" && pgErr.ConstraintName == "inventory_tracking_exclusive"
}

func inventoryAccess(tx *sql.Tx, w http.ResponseWriter, wsID string) bool {
	var allowed bool
	err := tx.QueryRow(`SELECT EXISTS (
		SELECT 1 FROM module_installations i
		JOIN module_entitlements e USING (workspace_id, module_id, version)
		JOIN module_registry r USING (module_id, version)
		WHERE i.workspace_id = $1 AND i.module_id = $2 AND i.version = $3 AND i.status = 'active'
	)`, wsID, inventoryModuleID, inventoryModuleVersion).Scan(&allowed)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "akses stok gagal diperiksa")
	} else if !allowed {
		writeError(w, http.StatusForbidden, "aktifkan Stok Sederhana dengan hak modul yang berlaku")
	}
	return err == nil && allowed
}

func (s *server) workspaceViewTx(w http.ResponseWriter, r *http.Request) (*sql.Tx, string, string) {
	return s.workspaceAccessTx(w, r, r.Method == http.MethodGet)
}

func (s *server) workspaceAccessTx(w http.ResponseWriter, r *http.Request, snapshot bool) (*sql.Tx, string, string) {
	if !s.requireDB(w) {
		return nil, "", ""
	}
	subject, ok := s.authedSubject(w, r)
	if !ok {
		return nil, "", ""
	}
	wsID := strings.ToLower(r.PathValue("id"))
	if !isValidUUID(wsID) {
		writeError(w, http.StatusBadRequest, "id workspace tidak valid")
		return nil, "", ""
	}
	var tx *sql.Tx
	var err error
	if snapshot {
		tx, err = beginTenantSnapshot(r.Context(), s.db, subject, wsID)
	} else {
		tx, err = beginTenant(s.db, subject, wsID)
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "transaksi gagal")
		return nil, "", ""
	}
	allowed, err := s.hasPermission(tx, wsID, subject, "view_workspace")
	if err != nil || !allowed {
		tx.Rollback()
		if err != nil {
			writeError(w, http.StatusInternalServerError, "izin gagal diperiksa")
		} else {
			writeError(w, http.StatusForbidden, "tidak punya izin melihat workspace")
		}
		return nil, "", ""
	}
	return tx, wsID, subject
}

func (s *server) handleListInventory(w http.ResponseWriter, r *http.Request) {
	tx, wsID, subject := s.workspaceViewTx(w, r)
	if tx == nil {
		return
	}
	defer tx.Rollback()
	limit, offset, ok := parsePagination(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "halaman tidak valid")
		return
	}
	fail := func() { writeError(w, http.StatusInternalServerError, "catatan stok gagal dibaca") }
	if strings.HasSuffix(r.URL.Path, "/stock") {
		if !inventoryAccess(tx, w, wsID) {
			return
		}
		var canPost, canReverse bool
		err := tx.QueryRow(`SELECT app.has_permission(id, $2, 'manage_business_data'), owner_subject_id = $2
			FROM workspaces WHERE id = $1`, wsID, subject).Scan(&canPost, &canReverse)
		if err != nil {
			fail()
			return
		}
		rows, err := tx.Query(inventoryBalanceSQL, wsID, limit, offset)
		if err != nil {
			fail()
			return
		}
		defer rows.Close()
		items := []inventoryStock{}
		for rows.Next() {
			var item inventoryStock
			if err := rows.Scan(&item.ItemID, &item.SKU, &item.Name, &item.Unit, &item.Quantity); err != nil {
				fail()
				return
			}
			items = append(items, item)
		}
		if rows.Err() != nil {
			fail()
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"items": items, "can_post": canPost, "can_reverse": canReverse})
		return
	}
	rows, err := tx.Query(`SELECT `+inventoryMovementColumns+`,
		EXISTS(SELECT 1 FROM inventory_movements r WHERE r.workspace_id = m.workspace_id AND r.reverses_id = m.id),
        (SELECT c.name FROM catalog_items c WHERE c.workspace_id = m.workspace_id AND c.id = m.catalog_item_id)
        FROM inventory_movements m WHERE workspace_id = $1 ORDER BY recorded_at DESC, id DESC LIMIT $2 OFFSET $3`, wsID, limit, offset)
	if err != nil {
		fail()
		return
	}
	defer rows.Close()
	items := []inventoryMovement{}
	for rows.Next() {
		var itemName string
		item, err := scanInventoryMovement(rows, &itemName)
		item.ItemName = itemName
		if err != nil {
			fail()
			return
		}
		items = append(items, item)
	}
	if rows.Err() != nil {
		fail()
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (body *inventoryRequest) normalize() bool {
	body.ItemID = strings.ToLower(body.ItemID)
	body.ReversesID = strings.ToLower(body.ReversesID)
	body.Reference = strings.TrimSpace(body.Reference)
	body.Reason = strings.TrimSpace(body.Reason)
	if !isValidUUID(body.ItemID) || body.Reference == "" ||
		strings.ContainsRune(body.Reference, 0) || utf8.RuneCountInString(body.Reference) > 200 {
		return false
	}
	switch body.Kind {
	case "receipt", "issue":
		if body.Quantity == nil || body.ReversesID != "" || body.Reason != "" {
			return false
		}
		quantity, err := strconv.ParseInt(*body.Quantity, 10, 64)
		return err == nil && quantity > 0 && isCanonicalNonNegativeInt(*body.Quantity)
	case "reversal":
		return body.Quantity == nil && isValidUUID(body.ReversesID) && body.Reason != "" &&
			!strings.ContainsRune(body.Reason, 0) && utf8.RuneCountInString(body.Reason) <= 500
	default:
		return false
	}
}

func (s *server) handlePostInventory(w http.ResponseWriter, r *http.Request) {
	tx, wsID, subject := s.workspaceViewTx(w, r)
	if tx == nil {
		return
	}
	defer tx.Rollback()
	key, ok := paymentKey(w, r)
	if !ok {
		return
	}
	if !isValidUUID(key) {
		writeError(w, http.StatusBadRequest, "header Idempotency-Key harus berupa UUID")
		return
	}
	var body inventoryRequest
	if err := decodeStrictJSON(w, r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "body tidak valid")
		return
	}
	if !body.normalize() {
		writeError(w, http.StatusBadRequest, "periksa barang, jumlah bulat, referensi, atau alasan mutasi")
		return
	}
	fail := func() { writeError(w, http.StatusInternalServerError, "mutasi stok gagal diproses") }
	var allowed bool
	var err error
	if body.Kind == "reversal" {
		err = tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM workspaces WHERE id = $1 AND owner_subject_id = $2)`,
			wsID, subject).Scan(&allowed)
	} else {
		allowed, err = s.hasPermission(tx, wsID, subject, "manage_business_data")
	}
	if err != nil {
		fail()
		return
	}
	if !allowed {
		writeError(w, http.StatusForbidden, "tidak punya izin mencatat jenis mutasi ini")
		return
	}
	if err := lockWorkspace(tx, wsID); err != nil {
		if err == sql.ErrNoRows {
			writeError(w, http.StatusForbidden, "tidak punya izin mengubah workspace")
		} else {
			fail()
		}
		return
	}
	if !inventoryAccess(tx, w, wsID) {
		return
	}

	previous, err := scanInventoryMovement(tx.QueryRow(`SELECT `+inventoryMovementColumns+`, false FROM inventory_movements
		WHERE workspace_id = $1 AND client_request_id = $2`, wsID, key))
	if err == nil {
		if previous.ItemID != body.ItemID || previous.Kind != body.Kind || previous.Reference != body.Reference ||
			previous.ReversesID != body.ReversesID || previous.Reason != body.Reason ||
			(body.Quantity != nil && previous.Quantity != *body.Quantity) || previous.RecordedBy != subject {
			writeError(w, http.StatusConflict, "kunci pengiriman sudah dipakai untuk mutasi lain")
			return
		}
		writeJSON(w, http.StatusOK, previous)
		return
	}
	if err != sql.ErrNoRows {
		fail()
		return
	}

	movement, err := scanInventoryMovement(tx.QueryRow(`SELECT `+inventoryMovementColumns+`, false
		FROM app.post_inventory($1,$2,$3,$4,NULLIF($5,'')::uuid,NULLIF($6,''),$7)`,
		body.ItemID, body.Kind, body.Quantity, body.Reference, body.ReversesID, body.Reason, key))
	if err != nil {
		var dbErr *pgconn.PgError
		if inventoryTrackingConflict(err) {
			writeError(w, http.StatusConflict, "barang sudah dilacak sebagai aset berserial")
		} else if errors.As(err, &dbErr) {
			switch dbErr.Code {
			case "U15CF":
				writeError(w, http.StatusConflict, dbErr.Message)
			case "U15NF":
				writeError(w, http.StatusNotFound, dbErr.Message)
			case "U15AC":
				writeError(w, http.StatusForbidden, dbErr.Message)
			case "U15IV":
				writeError(w, http.StatusBadRequest, dbErr.Message)
			default:
				fail()
			}
		} else {
			fail()
		}
		return
	}
	if err := tx.Commit(); err != nil {
		fail()
		return
	}
	writeJSON(w, http.StatusCreated, movement)
}
