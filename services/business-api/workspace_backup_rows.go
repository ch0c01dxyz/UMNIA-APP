package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5/pgconn"
)

type archiveSchema struct {
	columns, keys                                []string
	hash, beforeCategory, beforeDue, beforeParty string
}

func archiveColumns(ctx context.Context, tx *sql.Tx, table string) (archiveSchema, error) {
	var s archiveSchema
	rows, err := tx.QueryContext(ctx, `SELECT a.attname,format_type(a.atttypid,a.atttypmod),a.attgenerated<>'',a.attnum=ANY(i.indkey)
  FROM pg_attribute a JOIN pg_index i ON i.indrelid=a.attrelid AND i.indisprimary
  WHERE a.attrelid=to_regclass('public.'||$1) AND a.attnum>0 AND NOT a.attisdropped ORDER BY a.attnum`, table)
	if err != nil {
		return s, err
	}
	defer rows.Close()
	h := sha256.New()
	for rows.Next() {
		var name, typ string
		var generated, key bool
		if err = rows.Scan(&name, &typ, &generated, &key); err != nil {
			return s, err
		}
		if table == "finance_expenses" && name == "category" {
			s.beforeCategory = hex.EncodeToString(h.Sum(nil))
		}
		if table == "finance_expenses" && name == "due_date" {
			s.beforeDue = hex.EncodeToString(h.Sum(nil))
		}
		if table == "finance_expenses" && name == "party" {
			s.beforeParty = hex.EncodeToString(h.Sum(nil))
		}
		fmt.Fprintf(h, "%s:%s:%t:%t\n", name, typ, generated, key)
		if !generated {
			s.columns = append(s.columns, name)
		}
		if key {
			s.keys = append(s.keys, name)
		}
	}
	s.hash = hex.EncodeToString(h.Sum(nil))
	if len(s.keys) == 0 {
		return s, errArchiveSchema
	}
	return s, rows.Err()
}

type archiveBudget struct{ bytes, evidence, rows int }

func (b *archiveBudget) add(table string, size int) error {
	b.rows++
	if table == "correction_evidence" {
		b.evidence += size
	} else {
		b.bytes += size
	}
	if size == 0 || b.rows > archiveMaxRows || b.bytes > archiveMaxData || b.evidence > archiveMaxEvidence {
		return errArchiveSize
	}
	return nil
}

// Charge image rows separately. JSON structure, table headers and all other
// records still fit in the original data allowance, including on import.
func checkArchiveSize(tables []archiveTable, size int) error {
	var budget archiveBudget
	for _, table := range tables {
		for _, row := range table.Rows {
			if err := budget.add(table.Name, len(row)); err != nil {
				return err
			}
		}
	}
	if size-budget.evidence > archiveMaxData {
		return errArchiveSize
	}
	return nil
}

func archiveRead(ctx context.Context, tx *sql.Tx, ws, table string, s archiveSchema, b *archiveBudget) (archiveTable, error) {
	t := archiveTable{Name: table, Schema: s.hash, Rows: []json.RawMessage{}}
	order := strings.Join(s.keys, ",")
	if table == "finance_expenses" {
		order = "reverses_id NULLS FIRST,id"
	}
	if table == "inventory_movements" {
		order = "recorded_at,id"
	}
	query := "SELECT CASE WHEN octet_length(to_jsonb(t)::text)<=$2 THEN to_jsonb(t) END FROM public." + table + " t WHERE workspace_id=$1 ORDER BY " + order + " LIMIT $3"
	rows, err := tx.QueryContext(ctx, query, ws, archiveMaxData, archiveMaxRows-b.rows+1)
	if err != nil {
		return t, err
	}
	defer rows.Close()
	for rows.Next() {
		var raw json.RawMessage
		if err = rows.Scan(&raw); err != nil {
			return t, err
		}
		if err := b.add(table, len(raw)); err != nil {
			return t, err
		}
		canonical, err := json.Marshal(raw)
		if err != nil {
			return t, err
		}
		t.Rows = append(t.Rows, canonical)
	}
	return t, rows.Err()
}
func archiveExport(ctx context.Context, tx *sql.Tx, ws string, tables []string) ([]byte, error) {
	result := []archiveTable{}
	var budget archiveBudget
	for _, name := range tables {
		schema, err := archiveColumns(ctx, tx, name)
		if err != nil {
			return nil, err
		}
		table, err := archiveRead(ctx, tx, ws, name, schema, &budget)
		if err != nil {
			return nil, err
		}
		result = append(result, table)
	}
	blob, err := json.Marshal(result)
	if err != nil {
		return nil, err
	}
	if err = checkArchiveSize(result, len(blob)); err != nil {
		return nil, err
	}
	return blob, nil
}

type archiveDataRow struct {
	raw  json.RawMessage
	data map[string]json.RawMessage
	key  string
}

func archiveRows(raw []json.RawMessage, schema archiveSchema, ws string) ([]archiveDataRow, error) {
	result := make([]archiveDataRow, 0, len(raw))
	seen := map[string]bool{}
	for _, r := range raw {
		row := archiveDataRow{raw: r}
		if json.Unmarshal(r, &row.data) != nil || row.text("workspace_id") != ws {
			return nil, errArchiveSchema
		}
		keys := []json.RawMessage{}
		for _, k := range schema.keys {
			v := row.data[k]
			if len(v) == 0 {
				return nil, errArchiveSchema
			}
			keys = append(keys, v)
		}
		key, _ := json.Marshal(keys)
		row.key = string(key)
		if seen[row.key] {
			return nil, errArchiveSchema
		}
		seen[row.key] = true
		result = append(result, row)
	}
	return result, nil
}
func (r archiveDataRow) text(field string) string {
	var s string
	_ = json.Unmarshal(r.data[field], &s)
	return s
}

// A missing historical operation cannot be interleaved with additional operations on
// the same customer, unit or rental from another timeline. Independent new activity stays.
type archiveRefs struct{ contractCustomer, assetItem map[string]string }

func (refs archiveRefs) learn(name string, r archiveDataRow) {
	if name == "rental_contracts" {
		refs.contractCustomer[r.text("id")] = r.text("customer_id")
	}
	if name == "physical_assets" {
		refs.assetItem[r.text("id")] = r.text("catalog_item_id")
	}
}
func (refs archiveRefs) identifiers(name string, r archiveDataRow) []string {
	ids := []string{}
	add := func(value string) {
		if value != "" {
			ids = append(ids, value)
		}
	}
	for _, key := range []string{"id", "customer_id", "asset_id", "catalog_item_id", "rental_contract_id", "draft_id", "source_draft", "original_draft", "replacement_draft", "payment_id", "proposal_id", "rental_agreed_price_id", "reverses_id"} {
		v := r.text(key)
		if v == "" {
			continue
		}
		add(v)
		add(refs.contractCustomer[v])
		add(refs.assetItem[v])
	}
	if name == "rental_late_fee_settings" {
		add("rental-settings")
	}
	return ids
}

type archivePlanned struct {
	table          int
	row            archiveDataRow
	status, reason string
}

// Rental-only archives omit payment history. Check all missing inputs to
// damage and late charges in one query, including pending payment proposals.
func checkArchiveFees(ctx context.Context, tx *sql.Tx, ws string, tables []string, planned []archivePlanned) error {
	fixed := map[string]bool{}
	for _, p := range planned {
		if tables[p.table] == "rental_fixed_fee_snapshots" {
			fixed[p.row.text("rental_contract_id")] = true
		}
	}
	byContract := map[string][]int{}
	for i, p := range planned {
		if p.status != "missing" {
			continue
		}
		switch tables[p.table] {
		case "rental_custody_sets", "rental_component_receipts":
			if !fixed[p.row.text("rental_contract_id")] {
				continue
			}
			fallthrough
		case "rental_damage_assessments", "rental_fixed_fee_snapshots":
			id := p.row.text("rental_contract_id")
			byContract[id] = append(byContract[id], i)
		}
	}
	return archiveContractConflicts(ctx, tx, ws, planned, byContract,
		`SELECT DISTINCT rental_contract_id FROM rental_payment_proposals
        WHERE workspace_id=$1 AND rental_contract_id=ANY($2::uuid[])`,
		"Ada pengajuan atau pembayaran untuk sewa ini. Periksa denda dan pembayaran dengan cadangan Semua data usaha.")
}

func archiveContractConflicts(ctx context.Context, tx *sql.Tx, ws string, planned []archivePlanned, byContract map[string][]int, query, reason string) error {
	if len(byContract) == 0 {
		return nil
	}
	rows, err := tx.QueryContext(ctx, query, ws, slices.Collect(maps.Keys(byContract)))
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return err
		}
		for _, i := range byContract[id] {
			planned[i].status = "conflict"
			planned[i].reason = reason
		}
	}
	return rows.Err()
}

func archiveMerge(ctx context.Context, tx *sql.Tx, ws string, tables []string, blob []byte) (archiveReport, error) {
	report := archiveReport{Details: []archiveDetail{}, Records: []archiveRecord{}}
	var archived []archiveTable
	if json.Unmarshal(blob, &archived) != nil {
		return report, errArchiveSchema
	}
	if err := checkArchiveSize(archived, len(blob)); err != nil {
		return report, err
	}
	// Core contacts were added in 041 before the module-specific rows.
	if i := slices.Index(tables, "customer_contacts"); i >= 0 && (len(archived) <= i || archived[i].Name != "customer_contacts") {
		tables = slices.Delete(slices.Clone(tables), i, i+1)
	}
	// Before 036, rental data ended at exchanges, including in combined archives.
	if i := slices.Index(tables, "asset_recoveries"); i >= 0 && (len(archived) <= i || archived[i].Name != "asset_recoveries") {
		tables = slices.Delete(slices.Clone(tables), i, i+1)
	}
	if i := slices.Index(tables, "rental_loss_proposals"); i >= 0 && (len(archived) <= i || archived[i].Name != "rental_loss_proposals") {
		tables = slices.Delete(slices.Clone(tables), i, i+3)
	}
	if i := slices.Index(tables, "rental_document_profiles"); i >= 0 && (len(archived) <= i || archived[i].Name != "rental_document_profiles") {
		tables = slices.Delete(slices.Clone(tables), i, i+1)
	}
	if i := slices.Index(tables, "rental_collections"); i >= 0 && (len(archived) <= i || archived[i].Name != "rental_collections") {
		tables = slices.Delete(slices.Clone(tables), i, i+1)
	}
	if len(archived) < len(tables) && tables[len(tables)-1] == "correction_evidence" {
		tables = tables[:len(tables)-1]
	}
	if len(archived) < len(tables) && tables[len(tables)-1] == "finance_budgets" {
		tables = tables[:len(tables)-1]
	}
	// Signed snapshots before migration 032 end at deposit adjustments.
	if len(archived)+1 == len(tables) && tables[len(archived)] == "finance_expenses" {
		tables = tables[:len(archived)]
	}
	if len(archived) != len(tables) {
		return report, errArchiveSchema
	}
	var budget archiveBudget
	schemas := make([]archiveSchema, len(tables))
	var planned []archivePlanned
	type extra struct {
		name string
		r    archiveDataRow
	}
	var additions []extra
	refs := archiveRefs{map[string]string{}, map[string]string{}}
	for n, name := range tables {
		src := archived[n]
		if src.Name != name {
			return report, errArchiveSchema
		}
		sc, err := archiveColumns(ctx, tx, name)
		if err != nil {
			return report, err
		}
		schemas[n] = sc
		// Recreate PostgreSQL's canonical JSONB order for signed snapshots from 032 through 034.
		if name == "finance_expenses" && src.Schema != "" && (src.Schema == sc.beforeParty || src.Schema == sc.beforeDue || src.Schema == sc.beforeCategory) {
			raw, err := json.Marshal(src.Rows)
			if err != nil {
				return report, err
			}
			var upgraded json.RawMessage
			if err = tx.QueryRowContext(ctx, `SELECT coalesce(jsonb_agg('{"party":"","due_date":null,"category":""}'::jsonb || v ORDER BY pos),'[]')
 FROM jsonb_array_elements($1::jsonb) WITH ORDINALITY AS rows(v,pos)`, raw).Scan(&upgraded); err != nil {
				return report, err
			}
			canonical, err := json.Marshal(upgraded)
			if err != nil {
				return report, err
			}
			if err = json.Unmarshal(canonical, &src.Rows); err != nil {
				return report, err
			}
		} else if sc.hash != src.Schema {
			return report, errArchiveSchema
		}
		live, err := archiveRead(ctx, tx, ws, name, sc, &budget)
		if err != nil {
			return report, err
		}
		now, err := archiveRows(live.Rows, sc, ws)
		if err != nil {
			return report, err
		}
		before, err := archiveRows(src.Rows, sc, ws)
		if err != nil {
			return report, err
		}
		current := map[string]archiveDataRow{}
		for _, r := range now {
			current[r.key] = r
			refs.learn(name, r)
		}
		report.Details = append(report.Details, archiveDetail{Table: name})
		for _, r := range before {
			refs.learn(name, r)
			p := archivePlanned{table: n, row: r, status: "missing", reason: "Belum ada di workspace"}
			if existing, ok := current[r.key]; ok {
				delete(current, r.key)
				if bytes.Equal(existing.raw, r.raw) {
					p.status = "unchanged"
					p.reason = "Data sama"
				} else {
					p.status = "conflict"
					p.reason = "Isi data saat ini berbeda"
				}
			}
			planned = append(planned, p)
		}
		if name != "parties" && name != "catalog_items" && name != "customer_contacts" && name != "rental_collections" && name != "correction_evidence" {
			for _, r := range current {
				additions = append(additions, extra{name, r})
			}
		}
	}
	touched := map[string]bool{}
	for _, a := range additions {
		for _, id := range refs.identifiers(a.name, a.r) {
			touched[id] = true
		}
	}
	rentalOnly := !slices.Contains(tables, "rental_payment_proposals")
	if rentalOnly {
		if err := checkArchiveFees(ctx, tx, ws, tables, planned); err != nil {
			return report, err
		}
	}
	conflict := false
	for i := range planned {
		p := &planned[i]
		name := tables[p.table]
		// Contact notes cannot change custody or balances. A restored lower revision
		// stays historical. Same-revision conflicts were checked above.
		if p.status == "missing" && name != "parties" && name != "catalog_items" && name != "customer_contacts" && name != "rental_collections" && name != "correction_evidence" {
			for _, id := range refs.identifiers(name, p.row) {
				if touched[id] {
					p.status = "conflict"
					p.reason = "Ada aktivitas tambahan pada pelanggan, barang, atau sewa terkait"
					break
				}
			}
		}
		// Rental backups omit the finance timeline. Existing customer payments or
		// adjustments can depend on the exchange offset or the customer's deposit.
		if p.status == "missing" && (name == "rental_exchanges" || name == "rental_loss_decisions" || name == "rental_bill_credits") && rentalOnly {
			contract := p.row.text("rental_contract_id")
			if name == "rental_exchanges" {
				contract = p.row.text("replacement_draft")
			}
			customer := refs.contractCustomer[contract]
			var activity bool
			err := tx.QueryRowContext(ctx, `SELECT EXISTS (
				SELECT FROM rental_payment_proposals p JOIN rental_contracts c
					ON c.workspace_id=p.workspace_id AND c.id=p.rental_contract_id
				WHERE p.workspace_id=$1 AND c.customer_id=$2
			) OR EXISTS (SELECT FROM customer_deposit_adjustments WHERE workspace_id=$1 AND customer_id=$2)`, ws, customer).Scan(&activity)
			if err != nil {
				return report, err
			}
			if name == "rental_bill_credits" && string(p.row.data["deposit_minor"]) != "0" {
				p.status = "conflict"
				p.reason = "Gunakan cadangan lengkap dengan pembayaran terkait untuk memulihkan deposit"
			} else if activity {
				p.status = "conflict"
				p.reason = "Pembayaran atau deposit pelanggan terkait perlu ditinjau sebelum memulihkan perubahan tagihan"
			}
		}
		if p.status == "conflict" {
			conflict = true
		}
	}
	components := map[string][]int{}
	if !conflict {
		// Preview runs this identical append in its own transaction and rolls it back.
		// A savepoint preserves precise row references on FK, key or business conflicts.
		for i := range planned {
			p := &planned[i]
			if p.status != "missing" {
				continue
			}
			name := tables[p.table]
			sc := schemas[p.table]
			columns := strings.Join(sc.columns, ",")
			if _, err := tx.ExecContext(ctx, "SAVEPOINT archive_row"); err != nil {
				return report, err
			}
			query := "INSERT INTO public." + name + "(" + columns + ") SELECT " + columns + " FROM jsonb_populate_record(NULL::public." + name + ",$1::jsonb) RETURNING to_jsonb(" + name + ")"
			var inserted json.RawMessage
			err := tx.QueryRowContext(ctx, query, string(p.row.raw)).Scan(&inserted)
			if err != nil {
				var pg *pgconn.PgError
				if !errors.As(err, &pg) || (!strings.HasPrefix(pg.Code, "23") && pg.Code != "42501") {
					return report, err
				}
				if _, err = tx.ExecContext(ctx, "ROLLBACK TO SAVEPOINT archive_row"); err != nil {
					return report, err
				}
				p.status = "conflict"
				p.reason = "Referensi, kunci unik, atau ketentuan data tidak sesuai"
				if pg.ConstraintName == "inventory_tracking_exclusive" {
					p.reason = "Barang ini sudah menggunakan cara pencatatan stok yang berbeda di workspace"
				}
			} else {
				normalized, err := json.Marshal(inserted)
				if err != nil {
					return report, err
				}
				if !bytes.Equal(normalized, p.row.raw) {
					p.status = "conflict"
					p.reason = "Data hasil pemulihan berbeda dari cadangan"
				}
			}
			if _, err = tx.ExecContext(ctx, "RELEASE SAVEPOINT archive_row"); err != nil {
				return report, err
			}
			if p.status == "missing" && (name == "rental_component_receipts" || name == "rental_component_receipt_items" || name == "rental_custody_sets") {
				id := p.row.text("rental_contract_id")
				components[id] = append(components[id], i)
			}
		}
	}
	// The deferred receipt trigger runs only at commit and misses item-only repairs.
	if err := archiveContractConflicts(ctx, tx, ws, planned, components,
		`SELECT rental_contract_id FROM rental_custody WHERE workspace_id=$1 AND rental_contract_id=ANY($2::uuid[])
          AND status IS DISTINCT FROM app.component_set_status(workspace_id,rental_contract_id)`,
		"Pengembalian bagian barang tidak sesuai dengan status sewa"); err != nil {
		return report, err
	}
	// Check the merged state, not intermediate rows restored in primary key order.
	if !conflict && slices.Contains(tables, "finance_expenses") {
		newActivity := slices.ContainsFunc(additions, func(a extra) bool {
			return a.name == "rental_bill_credits" || a.name == "finance_expenses" || a.name == "rental_payments" || a.name == "rental_payment_reversals"
		})
		var invalid bool
		if err := tx.QueryRowContext(ctx, cashBalances+" SELECT EXISTS(SELECT FROM parties WHERE debt<0 OR receivable<0) OR ($2 AND cash<0) OR EXISTS(SELECT FROM customer_deposit_movements WHERE workspace_id=$1 GROUP BY customer_id,currency HAVING sum(delta_minor)<0) FROM balances", ws, newActivity).Scan(&invalid); err != nil {
			return report, err
		}
		if invalid {
			for i := range planned {
				p := &planned[i]
				name := tables[p.table]
				if p.status == "missing" && (name == "customer_deposit_adjustments" || name == "rental_bill_credits" || name == "finance_expenses" || name == "rental_payments" || name == "rental_payment_reversals") {
					p.status = "conflict"
					p.reason = "Gabungan transaksi membuat saldo kas, deposit, utang atau piutang negatif"
				}
			}
		}
	}
	// Cover all rows, including those beyond the display sample.
	digest := sha256.New()
	for _, row := range planned {
		fmt.Fprintf(digest, "%d:%s:%s\n", row.table, row.row.key, row.status)
	}
	report.Plan = hex.EncodeToString(digest.Sum(nil))
	// Summarize every row, returning conflicts before examples of matching rows.
	for _, status := range []string{"conflict", "missing", "unchanged"} {
		for _, p := range planned {
			if p.status != status {
				continue
			}
			d := &report.Details[p.table]
			switch status {
			case "missing":
				report.Missing++
				d.Missing++
			case "conflict":
				report.Conflicts++
				d.Conflicts++
			default:
				report.Unchanged++
				d.Unchanged++
			}
			if len(report.Records) < 100 {
				report.Records = append(report.Records, archiveRecord{tables[p.table], p.row.key, status, p.reason})
			}
		}
	}
	report.CanRestore = report.Conflicts == 0
	return report, nil
}
