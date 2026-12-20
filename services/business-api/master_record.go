package main

import (
	"errors"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5/pgconn"
)

func (s *server) changeMasterRecord(kind, operation string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.requireDB(w) {
			return
		}
		subject, ok := s.authedSubject(w, r)
		if !ok {
			return
		}
		ws, target := r.PathValue("id"), r.PathValue("record")
		if !isValidUUID(ws) || !isValidUUID(target) {
			writeError(w, 400, "ID data tidak valid")
			return
		}
		var in struct {
			PriorName     string `json:"prior_name"`
			PriorRevision *int64 `json:"prior_revision"`
			Name          string `json:"name"`
			SKU           string `json:"sku"`
			Unit          string `json:"unit"`
		}
		if err := decodeStrictJSON(w, r, &in); err != nil {
			writeError(w, 400, "Data perubahan tidak valid")
			return
		}
		in.Name, in.SKU, in.Unit = strings.TrimSpace(in.Name), strings.TrimSpace(in.SKU), strings.TrimSpace(in.Unit)
		valid := func(v string, max int) bool { return v != "" && utf8.RuneCountInString(v) <= max }
		if (kind == "customer" && !valid(in.PriorName, 200)) || (kind == "catalog_item" && (in.PriorRevision == nil || *in.PriorRevision < 0)) {
			writeError(w, 400, "Muat ulang daftar sebelum mengubah data")
			return
		}
		if operation == "edit" && (!valid(in.Name, 200) || (kind == "catalog_item" && (!valid(in.SKU, 64) || !valid(in.Unit, 32)))) {
			writeError(w, 400, "Periksa nama (maksimal 200 karakter), kode barang (64), dan satuan (32)")
			return
		}
		tx, err := beginTenant(s.db, subject, ws)
		if err != nil {
			writeError(w, 500, "Transaksi gagal dimulai")
			return
		}
		defer tx.Rollback()
		if kind == "catalog_item" {
			// Keep the SKU and revision stable while imports resolve and insert rows.
			allowed, err := s.hasPermission(tx, ws, subject, "manage_business_data")
			if err != nil {
				writeError(w, 500, "Izin belum dapat diperiksa")
				return
			}
			if !allowed {
				writeError(w, 403, "Anda tidak memiliki izin mengelola data ini")
				return
			}
			if err := lockMasterData(r, tx, ws); err != nil {
				writeError(w, 500, "Daftar barang belum dapat diperbarui")
				return
			}
		}
		var changed bool
		err = tx.QueryRowContext(r.Context(), "SELECT app.change_master_record($1,$2,$3,$4,$5,$6,$7,$8,$9)", ws, target, kind, operation, in.PriorName, in.PriorRevision, in.Name, in.SKU, in.Unit).Scan(&changed)
		if err != nil {
			var pe *pgconn.PgError
			if errors.As(err, &pe) {
				switch pe.Code {
				case "42501":
					writeError(w, 403, "Anda tidak memiliki izin mengelola data ini")
					return
				case "23503":
					if operation == "edit" {
						writeError(w, 409, "Satuan barang sudah digunakan dalam stok dan harus tetap sama")
					} else {
						writeError(w, 409, "Data sudah digunakan dalam transaksi, tarif, unit, atau saldo sehingga harus disimpan untuk riwayat")
					}
					return
				case "23505":
					if pe.ConstraintName == "catalog_items_workspace_id_sku_key" {
						writeError(w, 409, "Kode barang sudah dipakai di workspace ini")
						return
					}
				}
			}
			writeError(w, 500, "Perubahan gagal disimpan")
			return
		}
		if !changed {
			writeError(w, 409, "Data sudah berubah atau dihapus. Tutup formulir dan muat ulang daftar")
			return
		}
		if err = tx.Commit(); err != nil {
			writeError(w, 500, "Periksa kembali daftar untuk memastikan perubahan")
			return
		}
		writeJSON(w, 200, map[string]bool{"saved": true})
	}
}
