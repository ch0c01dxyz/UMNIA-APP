package main

import (
	"database/sql"
	"errors"
	"net/http"
	"slices"
	"strings"
	"unicode/utf8"
)

type importCustomer struct {
	Name    string          `json:"name"`
	Contact customerContact `json:"contact"`
}

// Serialize catalog changes and imports without blocking a manual
// insert's foreign key check while it already holds the unique SKU.
func lockMasterData(r *http.Request, tx *sql.Tx, ws string) error {
	var locked string
	return tx.QueryRowContext(r.Context(), "SELECT id FROM workspaces WHERE id=$1 FOR NO KEY UPDATE", ws).Scan(&locked)
}

// Excel stays in the browser. Recheck every mapped row on confirmation,
// under the workspace lock, so retries and concurrent imports cannot duplicate it.
func importMaster[T any](s *server, w http.ResponseWriter, r *http.Request, label string, targets *[]string,
	check func(*sql.Tx, string, []T) ([]string, error), save func(*sql.Tx, string, string, T) error) {
	w.Header().Set("Cache-Control", "private, no-store")
	var body struct {
		Rows    []T      `json:"rows"`
		Targets []string `json:"targets"`
		Confirm bool     `json:"confirm"`
	}
	if r.URL.RawQuery != "" || r.URL.ForceQuery || decodeBoundedJSON(w, r, &body, 384<<10) != nil || (targets == nil && body.Targets != nil) || len(body.Rows) < 1 || len(body.Rows) > 200 {
		writeError(w, 400, "Pilih 1 sampai 200 baris data "+label+".")
		return
	}
	tx, ws, actor := s.workspaceViewTx(w, r)
	if tx == nil {
		return
	}
	defer tx.Rollback()
	fail := func() { writeError(w, 500, "Impor belum dapat diselesaikan. Periksa daftar sebelum mencoba kembali.") }
	canImport := func() bool {
		allowed, err := s.hasPermission(tx, ws, actor, "manage_business_data")
		if err != nil {
			fail()
			return false
		}
		if !allowed {
			writeError(w, 403, "Anda tidak dapat mengimpor "+label+".")
		}
		return allowed
	}
	if !canImport() {
		return
	}
	if body.Confirm {
		if err := lockMasterData(r, tx, ws); err != nil {
			fail()
			return
		}
		if !canImport() {
			return
		}
	}

	issues, err := check(tx, ws, body.Rows)
	if err != nil {
		fail()
		return
	}
	valid := true
	for _, msg := range issues {
		if msg != "" {
			valid = false
			break
		}
	}
	if !body.Confirm || !valid {
		result := map[string]any{"issues": issues, "saved": 0}
		if targets != nil && valid {
			result["targets"] = *targets
		}
		writeJSON(w, 200, result)
		return
	}
	if targets != nil && !slices.Equal(*targets, body.Targets) {
		writeError(w, 409, "Daftar barang berubah atau belum diperiksa. Periksa kembali sebelum menyimpan.")
		return
	}
	for _, row := range body.Rows {
		if err := save(tx, ws, actor, row); err != nil {
			if err == errImportSKUConflict {
				writeError(w, 409, "Kode barang baru saja digunakan. Periksa kembali daftar sebelum mengimpor.")
				return
			}
			fail()
			return
		}
	}
	if tx.Commit() != nil {
		fail()
		return
	}
	writeJSON(w, 201, map[string]int{"saved": len(body.Rows)})
}

func checkDuplicates(r *http.Request, tx *sql.Tx, ws string, keys, issues []string, query, message string) ([]string, error) {
	duplicates, err := tx.QueryContext(r.Context(), query, ws, keys)
	if err != nil {
		return nil, err
	}
	defer duplicates.Close()
	for duplicates.Next() {
		var n int
		if err := duplicates.Scan(&n); err != nil {
			return nil, err
		}
		if issues[n-1] == "" {
			issues[n-1] = message
		}
	}
	return issues, duplicates.Err()
}

func (s *server) importCustomers(w http.ResponseWriter, r *http.Request) {
	importMaster(s, w, r, "pelanggan", nil, func(tx *sql.Tx, ws string, rows []importCustomer) ([]string, error) {
		names := make([]string, len(rows))
		issues := make([]string, len(rows))
		for i := range rows {
			row := &rows[i]
			row.Name = strings.TrimSpace(row.Name)
			names[i] = row.Name
			if row.Name == "" || utf8.RuneCountInString(row.Name) > 200 || strings.ContainsRune(row.Name, 0) {
				issues[i] = "Isi nama pelanggan hingga 200 karakter."
				names[i] = ""
			} else {
				issues[i] = row.Contact.validate()
			}
		}
		// Case-insensitive duplicate detection uses the database collation both
		// within the file and against existing rows. Never merge namesakes.
		return checkDuplicates(r, tx, ws, names, issues, `WITH incoming AS (
 SELECT lower(name) AS key,n,count(*) OVER(PARTITION BY lower(name)) AS copies
 FROM unnest($2::text[]) WITH ORDINALITY AS t(name,n))
 SELECT n FROM incoming WHERE copies>1 OR key IN
 (SELECT lower(display_name) FROM parties WHERE workspace_id=$1)`, "Nama berulang atau sudah ada. Untuk orang berbeda dengan nama yang sama, gunakan Tambah pelanggan.")
	}, func(tx *sql.Tx, ws, actor string, row importCustomer) error {
		var id string
		if err := tx.QueryRowContext(r.Context(), "INSERT INTO parties(workspace_id,display_name) VALUES($1,$2) RETURNING id", ws, row.Name).Scan(&id); err != nil {
			return err
		}
		c := row.Contact
		if c.WhatsApp != "" || c.Email != "" || c.Address != "" {
			if _, err := tx.ExecContext(r.Context(), "INSERT INTO customer_contacts(workspace_id,customer_id,whatsapp,email,address) VALUES ($1,$2,$3,$4,$5)", ws, id, c.WhatsApp, c.Email, c.Address); err != nil {
				return err
			}
		}
		return writeBusinessAudit(tx, ws, actor, "customer_created", "customer", id, `{"type":"customer","source":"excel"}`)
	})
}

var errImportSKUConflict = errors.New("catalog SKU taken during import")

func (s *server) importCatalog(w http.ResponseWriter, r *http.Request) {
	importMaster(s, w, r, "barang", nil, func(tx *sql.Tx, ws string, rows []catalogInput) ([]string, error) {
		codes, issues := make([]string, len(rows)), make([]string, len(rows))
		for i := range rows {
			issues[i] = rows[i].normalize()
			if issues[i] == "" {
				codes[i] = rows[i].SKU
			}
		}
		return checkDuplicates(r, tx, ws, codes, issues, `WITH incoming AS (
   SELECT sku,n,count(*) OVER(PARTITION BY sku) AS copies
   FROM unnest($2::text[]) WITH ORDINALITY AS t(sku,n))
   SELECT n FROM incoming WHERE copies>1 OR sku IN
   (SELECT sku FROM catalog_items WHERE workspace_id=$1)`, "Kode barang berulang atau sudah digunakan. Pilih kode yang berbeda.")
	}, func(tx *sql.Tx, ws, actor string, row catalogInput) error {
		var id string
		if err := tx.QueryRowContext(r.Context(), "INSERT INTO catalog_items(workspace_id,sku,name,unit) VALUES ($1,$2,$3,$4) ON CONFLICT (workspace_id,sku) DO NOTHING RETURNING id", ws, row.SKU, row.Name, row.Unit).Scan(&id); err != nil {
			if err == sql.ErrNoRows {
				return errImportSKUConflict
			}
			return err
		}
		return writeBusinessAudit(tx, ws, actor, "catalog_item_created", "catalog_item", id, `{"type":"catalog_item","source":"excel"}`)
	})
}
