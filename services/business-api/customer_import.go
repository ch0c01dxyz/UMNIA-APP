package main

import (
	"net/http"
	"strings"
	"unicode/utf8"
)

type importCustomer struct {
	Name    string          `json:"name"`
	Contact customerContact `json:"contact"`
}

// Excel stays in the browser. Recheck every mapped row on confirmation,
// under the workspace lock, so retries and concurrent imports cannot duplicate it.
func (s *server) importCustomers(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	var body struct {
		Rows    []importCustomer `json:"rows"`
		Confirm bool             `json:"confirm"`
	}
	if r.URL.RawQuery != "" || decodeBoundedJSON(w, r, &body, 384<<10) != nil || len(body.Rows) < 1 || len(body.Rows) > 200 {
		writeError(w, 400, "Pilih 1 sampai 200 baris data pelanggan.")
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
			writeError(w, 403, "Anda tidak dapat mengimpor pelanggan.")
		}
		return allowed
	}
	if !canImport() {
		return
	}
	if body.Confirm {
		if lockWorkspace(tx, ws) != nil {
			fail()
			return
		}
		if !canImport() {
			return
		}
	}

	names := make([]string, len(body.Rows))
	issues := make([]string, len(body.Rows))
	for i := range body.Rows {
		row := &body.Rows[i]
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
	duplicates, err := tx.QueryContext(r.Context(), `WITH incoming AS (
 SELECT lower(name) AS key,n,count(*) OVER(PARTITION BY lower(name)) AS copies
 FROM unnest($2::text[]) WITH ORDINALITY AS t(name,n))
 SELECT n FROM incoming WHERE copies>1 OR key IN
 (SELECT lower(display_name) FROM parties WHERE workspace_id=$1)`, ws, names)
	if err != nil {
		fail()
		return
	}
	for duplicates.Next() {
		var n int
		if duplicates.Scan(&n) != nil {
			duplicates.Close()
			fail()
			return
		}
		if issues[n-1] == "" {
			issues[n-1] = "Nama berulang atau sudah ada. Untuk orang berbeda dengan nama yang sama, gunakan Tambah pelanggan."
		}
	}
	if duplicates.Err() != nil {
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
		writeJSON(w, 200, map[string]any{"issues": issues, "saved": 0})
		return
	}
	for _, row := range body.Rows {
		var id string
		if err = tx.QueryRowContext(r.Context(), "INSERT INTO parties(workspace_id,display_name) VALUES($1,$2) RETURNING id", ws, row.Name).Scan(&id); err != nil {
			fail()
			return
		}
		c := row.Contact
		if c.WhatsApp != "" || c.Email != "" || c.Address != "" {
			if _, err = tx.ExecContext(r.Context(), "INSERT INTO customer_contacts(workspace_id,customer_id,whatsapp,email,address) VALUES ($1,$2,$3,$4,$5)", ws, id, c.WhatsApp, c.Email, c.Address); err != nil {
				fail()
				return
			}
		}
		if writeBusinessAudit(tx, ws, actor, "customer_created", "customer", id, `{"type":"customer","source":"excel"}`) != nil {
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
