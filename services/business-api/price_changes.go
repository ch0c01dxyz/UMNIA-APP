package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"
)

// The original version stays addressable by existing agreements and create replays.
func (s *server) handleChangePrice(w http.ResponseWriter, r *http.Request) {
	if !s.requireDB(w) {
		return
	}
	subject, ok := s.authedSubject(w, r)
	if !ok {
		return
	}
	ws, item, price := r.PathValue("id"), r.PathValue("item_id"), r.PathValue("price_id")
	if !isValidUUID(ws) || !isValidUUID(item) || !isValidUUID(price) {
		writeError(w, 400, "identitas tarif tidak valid")
		return
	}
	editing := strings.HasSuffix(r.Pattern, "/edit")
	var change struct {
		Amount   string `json:"amount_minor"`
		Currency string `json:"currency"`
		Period   string `json:"billing_period"`
	}
	var amount int64
	if editing {
		if err := decodeStrictJSON(w, r, &change); err != nil {
			writeError(w, 400, "isian perubahan tarif tidak valid")
			return
		}
		amount, ok = parseCanonicalMoney(change.Amount)
		if _, periodOK := billingRules[change.Period]; !periodOK || !ok || !validCurrencyCode(change.Currency) {
			writeError(w, 400, "harga, mata uang, atau periode tidak valid")
			return
		}
	} else {
		if err := decodeStrictJSON(w, r, &struct{}{}); err != nil {
			writeError(w, 400, "isian penghapusan tidak valid")
			return
		}
	}
	tx, err := beginTenant(s.db, subject, ws)
	if err != nil {
		writeError(w, 500, "transaksi gagal")
		return
	}
	defer tx.Rollback()
	allowed, err := s.hasPermission(tx, ws, subject, "manage_business_data")
	if err != nil {
		writeError(w, 500, "izin gagal diperiksa")
		return
	}
	if !allowed {
		writeError(w, 403, "tidak punya izin mengelola tarif")
		return
	}
	if err = lockWorkspace(tx, ws); err != nil {
		writeError(w, 500, "transaksi gagal")
		return
	}
	var status string
	old, err := scanPriceRow(tx.QueryRow(`SELECT `+priceColumns+`, (SELECT status FROM catalog_items c WHERE c.id=p.catalog_item_id AND c.workspace_id=p.workspace_id)
        FROM price_versions p WHERE workspace_id=$1 AND catalog_item_id=$2 AND id=$3 AND retired_at IS NULL`, ws, item, price), &status)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, 404, "tarif sudah dihapus, diganti, atau tidak ditemukan")
		return
	}
	if err != nil {
		writeError(w, 500, "tarif gagal dibaca")
		return
	}
	if editing && status != "active" {
		writeError(w, 409, "barang tidak aktif")
		return
	}
	var cutoff *time.Time
	if err = tx.QueryRow("SELECT app.retire_price($1,$2,$3)", ws, item, price).Scan(&cutoff); err != nil {
		writeError(w, 500, "tarif gagal diperbarui")
		return
	}
	if cutoff == nil {
		writeError(w, 403, "perubahan tarif tidak diizinkan")
		return
	}
	action := "price_version_removed"
	details := map[string]string{"catalog_item_id": item}
	if editing {
		from := *cutoff
		if old.ValidFrom.After(from) {
			from = old.ValidFrom
		}
		if old.ValidTo != nil && !old.ValidTo.After(from) {
			writeError(w, 409, "Jadwal ini sudah berakhir. Buat tarif baru untuk sewa berikutnya.")
			return
		}
		replacement, err := uuidNew()
		if err != nil {
			writeError(w, 500, "id gagal dibuat")
			return
		}
		_, err = tx.Exec(`INSERT INTO price_versions(id,workspace_id,catalog_item_id,price_list_id,client_request_id,valid_from,valid_to,recorded_at,amount_minor,currency,billing_period)
            VALUES ($1,$2,$3,'standard',$4,$5,$6,$7,$8,$9,$10)`, replacement, ws, item, replacement, from, old.ValidTo, cutoff, amount, change.Currency, change.Period)
		if err != nil {
			writeError(w, 500, "tarif pengganti gagal disimpan")
			return
		}
		details["replacement_id"] = replacement
		action = "price_version_replaced"
	}
	payload, _ := json.Marshal(details)
	if err = writeBusinessAudit(tx, ws, subject, action, "price_version", price, string(payload)); err != nil {
		writeError(w, 500, "audit gagal ditulis")
		return
	}
	if err = tx.Commit(); err != nil {
		writeError(w, 500, "perubahan tarif gagal disimpan")
		return
	}
	writeJSON(w, 200, map[string]any{"id": price, "replacement_id": details["replacement_id"]})
}
