package main

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"
)

type importAsset struct {
	SKU       string `json:"sku"`
	Serial    string `json:"serial"`
	Condition string `json:"condition"`
	item      string
}
type importRate struct {
	SKU    string `json:"sku"`
	Amount string `json:"amount_minor"`
	Period string `json:"billing_period"`
	item   string
}

// Resolve all item codes inside this business. Bind confirmation to the exact
// item revision shown at preview, even if a code has since been reassigned.
func resolveImportItems(r *http.Request, tx *sql.Tx, ws string, codes, issues []string, targets *[]string, assets bool, cutoff time.Time) ([]string, error) {
	// Count retired versions too. A retry after removal must not resurrect the rate.
	check := `(SELECT count(*) FROM price_versions p WHERE p.workspace_id=c.workspace_id AND p.catalog_item_id=c.id),
 EXISTS(SELECT FROM price_versions p WHERE p.workspace_id=c.workspace_id AND p.catalog_item_id=c.id
 AND p.price_list_id='standard' AND retired_at IS NULL AND (valid_to IS NULL OR valid_to > $3))`
	args := []any{ws, codes, cutoff}
	conflict := "Barang sudah memiliki tarif aktif atau terjadwal. Periksa Riwayat tarif."
	if assets {
		check = `0, EXISTS(SELECT FROM inventory_items i WHERE i.workspace_id=c.workspace_id AND i.catalog_item_id=c.id)`
		args = args[:2]
		conflict = "Barang ini sudah dicatat sebagai stok. Pilih barang lain."
	}
	rows, err := tx.QueryContext(r.Context(), `SELECT c.sku,c.id,c.revision,`+check+` FROM catalog_items c
 WHERE c.workspace_id=$1 AND c.status='active' AND c.sku=ANY($2::text[])`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type match struct {
		id, stamp string
		conflict  bool
	}
	byCode := map[string]match{}
	for rows.Next() {
		var code, id, revision, versions string
		var exists bool
		if err := rows.Scan(&code, &id, &revision, &versions, &exists); err != nil {
			return nil, err
		}
		byCode[code] = match{id, id + ":" + revision + ":" + versions, exists}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	ids := make([]string, len(codes))
	*targets = make([]string, len(codes))
	for i, code := range codes {
		if issues[i] != "" {
			continue
		}
		item, found := byCode[code]
		switch {
		case !found:
			issues[i] = "Kode tidak ditemukan pada daftar barang aktif Usaha ini."
		case item.conflict:
			issues[i] = conflict
		default:
			ids[i] = item.id
			(*targets)[i] = item.stamp
		}
	}
	return ids, nil
}

func importCode(s string) string {
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) > 64 || strings.ContainsRune(s, 0) {
		return ""
	}
	return s
}

func (s *server) importAssets(w http.ResponseWriter, r *http.Request) {
	var targets []string
	importMaster(s, w, r, "unit", &targets, func(tx *sql.Tx, ws string, rows []importAsset) ([]string, error) {
		codes, serials, issues := make([]string, len(rows)), make([]string, len(rows)), make([]string, len(rows))
		for i := range rows {
			row := &rows[i]
			codes[i] = importCode(row.SKU)
			row.Serial = importCode(row.Serial)
			serials[i] = row.Serial
			switch {
			case row.Serial == "":
				issues[i] = "Isi nomor unit hingga 64 karakter."
			case row.Condition != "" && row.Condition != "ready":
				issues[i] = "Hanya unit baru dalam kondisi baik yang bisa diimpor."
			}
		}
		if _, err := checkDuplicates(r, tx, ws, serials, issues, `WITH incoming AS (
 SELECT serial,n,count(*) OVER(PARTITION BY serial) AS copies FROM unnest($2::text[]) WITH ORDINALITY AS t(serial,n))
 SELECT n FROM incoming WHERE copies>1 OR serial IN (SELECT serial FROM physical_assets WHERE workspace_id=$1)`, "Nomor unit berulang atau sudah dipakai."); err != nil {
			return nil, err
		}
		ids, err := resolveImportItems(r, tx, ws, codes, issues, &targets, true, time.Time{})
		if err != nil {
			return nil, err
		}
		for i := range rows {
			rows[i].item = ids[i]
		}
		return issues, nil
	}, func(tx *sql.Tx, ws, actor string, row importAsset) error {
		var id string
		err := tx.QueryRowContext(r.Context(), `INSERT INTO physical_assets(workspace_id,catalog_item_id,serial)
 VALUES ($1,$2,$3) RETURNING id`, ws, row.item, row.Serial).Scan(&id)
		if err != nil {
			return err
		}
		return importAudit(tx, ws, actor, "asset_registered", "physical_asset", id, row.item)
	})
}

func (s *server) importPrices(w http.ResponseWriter, r *http.Request) {
	var targets []string
	var cutoff time.Time
	importMaster(s, w, r, "tarif", &targets, func(tx *sql.Tx, ws string, rows []importRate) ([]string, error) {
		var err error
		cutoff, err = captureCutoff(tx)
		if err != nil {
			return nil, err
		}
		codes, issues := make([]string, len(rows)), make([]string, len(rows))
		seen := map[string]int{}
		for i, row := range rows {
			code := importCode(row.SKU)
			codes[i] = code
			if _, ok := parseCanonicalMoney(row.Amount); !ok {
				issues[i] = "Isi harga dalam rupiah bulat tanpa tanda minus."
			} else if _, ok := billingRules[row.Period]; !ok {
				issues[i] = "Gunakan Harian, Mingguan, atau Bulanan."
			}
			if prev, exists := seen[code]; exists && code != "" {
				issues[i] = "Gunakan satu tarif per kode barang."
				issues[prev] = issues[i]
			}
			seen[code] = i
		}
		ids, err := resolveImportItems(r, tx, ws, codes, issues, &targets, false, cutoff)
		if err != nil {
			return nil, err
		}
		for i := range rows {
			rows[i].item = ids[i]
		}
		return issues, nil
	}, func(tx *sql.Tx, ws, actor string, row importRate) error {
		var id string
		err := tx.QueryRowContext(r.Context(), `INSERT INTO price_versions(workspace_id,catalog_item_id,price_list_id,client_request_id,valid_from,recorded_at,amount_minor,currency,billing_period)
 VALUES ($1,$2,'standard',gen_random_uuid()::text,$3,$3,$4,'IDR',$5) RETURNING id`, ws, row.item, cutoff, row.Amount, row.Period).Scan(&id)
		if err != nil {
			return err
		}
		return importAudit(tx, ws, actor, "price_version_created", "price_version", id, row.item)
	})
}

func importAudit(tx *sql.Tx, ws, actor, action, entity, id, item string) error {
	details, _ := json.Marshal(map[string]string{"catalog_item_id": item, "source": "excel"})
	return writeBusinessAudit(tx, ws, actor, action, entity, id, string(details))
}
