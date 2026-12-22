package main

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"sort"
	"strings"
	"time"
)

const archiveFormat = "umnia.workspace.v1"
const archiveMaxRequest = 8 << 20
const archiveMaxEvidence = 10 << 20
const archiveMaxData = 5 << 20
const archiveMaxRows = 10000

// The signed envelope encodes the entire snapshot in Base64. Only scopes
// containing correction images need a larger wire limit.
func archiveLimits(scope string) (snapshot, request int) {
	switch scope {
	case financeModuleID, financeAdvancedID, "all.data":
		return archiveMaxData + archiveMaxEvidence, 21 << 20
	default:
		return archiveMaxData, archiveMaxRequest
	}
}

var errArchiveSize = errors.New("workspace archive limit")
var errArchiveAccess = errors.New("workspace owner required")
var errArchiveSchema = errors.New("workspace backup coverage incomplete")
var archiveGroups = map[string][]string{
	"core.data":        strings.Fields("parties catalog_items customer_contacts"),
	"rental.basic":     strings.Fields("physical_assets price_versions rental_contracts rental_agreed_prices rental_holds rental_late_fee_settings asset_component_rosters rental_custody rental_custody_sets rental_fixed_fee_snapshots rental_component_receipts rental_component_receipt_items rental_damage_assessments rental_exchanges asset_recoveries rental_loss_proposals rental_loss_decisions rental_bill_credits rental_document_profiles rental_collections"),
	"finance.basic":    strings.Fields("rental_payment_proposals rental_payments rental_payment_reversal_proposals rental_payment_reversals customer_deposit_adjustments finance_expenses finance_budgets correction_evidence"),
	"inventory.basic":  strings.Fields("inventory_items inventory_movements"),
	"finance.advanced": strings.Fields(""),
	"spa.standard":     strings.Fields(""),
}
var archiveOrder = []string{"core.data", "rental.basic", "inventory.basic", "finance.basic"}
var archiveProtected = map[string]bool{"workspace_ai_settings": true, "module_entitlements": true, "module_installations": true, "staff_invites": true, "workspace_memberships": true, "membership_roles": true, "audit_events": true, "operator_audit_events": true}
var archiveLabels = map[string]string{"all.data": "Semua data usaha", "core.data": "Pelanggan dan barang", "rental.basic": "Persewaan sederhana", "inventory.basic": "Stok sederhana", "finance.basic": "Keuangan sederhana", "finance.advanced": "Keuangan Lengkap", "spa.standard": "Spa"}

type archiveEnvelope struct {
	Format    string `json:"format"`
	Workspace string `json:"workspace_id"`
	Module    string `json:"module"`
	Created   string `json:"created_at"`
	Snapshot  []byte `json:"snapshot"`
	Signature string `json:"signature,omitempty"`
}
type archiveTable struct {
	Name   string            `json:"name"`
	Schema string            `json:"schema"`
	Rows   []json.RawMessage `json:"rows"`
}
type archiveDetail struct {
	Table     string `json:"table"`
	Missing   int    `json:"missing"`
	Unchanged int    `json:"unchanged"`
	Conflicts int    `json:"conflicts"`
}
type archiveRecord struct {
	Table  string `json:"table"`
	Key    string `json:"key"`
	Status string `json:"status"`
	Reason string `json:"reason"`
}
type archiveReport struct {
	Plan       string          `json:"plan"`
	Missing    int             `json:"missing"`
	Unchanged  int             `json:"unchanged"`
	Conflicts  int             `json:"conflicts"`
	Details    []archiveDetail `json:"details"`
	Records    []archiveRecord `json:"records"`
	CanRestore bool            `json:"can_restore"`
}

func archiveSignature(key []byte, e archiveEnvelope) string {
	e.Signature = ""
	data, _ := json.Marshal(e)
	h := hmac.New(sha256.New, key)
	h.Write(data)
	return base64.RawURLEncoding.EncodeToString(h.Sum(nil))
}
func archiveRegistry(ctx context.Context, tx *sql.Tx) (map[string]bool, error) {
	covered := map[string]bool{}
	for _, tables := range archiveGroups {
		for _, t := range tables {
			covered[t] = true
		}
	}
	relations, err := tx.QueryContext(ctx, `SELECT c.relname FROM pg_catalog.pg_class c JOIN pg_catalog.pg_attribute a ON a.attrelid=c.oid WHERE c.relnamespace='public'::regnamespace AND c.relkind IN ('r','p') AND a.attname='workspace_id' AND NOT a.attisdropped`)
	if err != nil {
		return nil, err
	}
	defer relations.Close()
	for relations.Next() {
		var t string
		if err = relations.Scan(&t); err != nil {
			return nil, err
		}
		if !covered[t] && !archiveProtected[t] {
			return nil, errArchiveSchema
		}
	}
	if err = relations.Err(); err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, "SELECT module_id,manifest->'backup' FROM module_registry ORDER BY module_id,version")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	scopes := map[string]bool{"core.data": true, "all.data": true}
	for rows.Next() {
		var id string
		var raw []byte
		if err = rows.Scan(&id, &raw); err != nil {
			return nil, err
		}
		var spec struct {
			Scope  string
			Tables []string
		}
		if json.Unmarshal(raw, &spec) != nil || spec.Scope != "workspace" || spec.Tables == nil {
			return nil, errArchiveSchema
		}
		supported, known := archiveGroups[id]
		if len(spec.Tables) > 0 && !known {
			return nil, errArchiveSchema
		}
		got := append([]string{}, spec.Tables...)
		want := append([]string{}, supported...)
		sort.Strings(got)
		sort.Strings(want)
		if strings.Join(got, ",") != strings.Join(want, ",") {
			return nil, errArchiveSchema
		}
		scopes[id] = true
	}
	return scopes, rows.Err()
}
func archiveScope(scope string) []string {
	if scope == financeAdvancedID {
		scope = financeModuleID
	}
	var tables []string
	for _, group := range archiveOrder {
		include := scope == "all.data" || scope == group || group == "core.data" && (scope == "rental.basic" || scope == "finance.basic" || scope == "inventory.basic") || group == "rental.basic" && scope == "finance.basic"
		if include {
			for _, table := range archiveGroups[group] {
				// Module restores need party IDs, not private contact details.
				if table == "customer_contacts" && scope != "core.data" && scope != "all.data" {
					continue
				}
				tables = append(tables, table)
			}
		}
	}
	return tables
}
func archiveTransaction(ctx context.Context, db *sql.DB, ws, subject string, restore bool) (*sql.Tx, error) {
	opts := &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true}
	if restore {
		// Stock, payment and exchange writers use this same workspace lock. Reads
		// following a lock wait must see what the previous holder committed.
		opts = &sql.TxOptions{Isolation: sql.LevelReadCommitted}
	}
	tx, err := db.BeginTx(ctx, opts)
	if err != nil {
		return nil, err
	}
	fail := func(err error) (*sql.Tx, error) { tx.Rollback(); return nil, err }
	_, err = tx.ExecContext(ctx, `SELECT set_config('app.current_workspace_id',$1,true),set_config('app.current_subject_id',$2,true),set_config('TimeZone','UTC',true),set_config('lock_timeout','5s',true)`, ws, subject)
	if err != nil {
		return fail(err)
	}
	var roleOK bool
	if err = tx.QueryRowContext(ctx, "SELECT current_user='umnia_workspace_archive' AND session_user=current_user").Scan(&roleOK); err != nil {
		return fail(err)
	}
	if !roleOK {
		return fail(errArchiveSchema)
	}
	query := "SELECT id FROM workspaces WHERE id=$1 AND app.is_workspace_owner(id) AND app.is_member(id,$2)"
	if restore {
		query += " FOR UPDATE"
	}
	var id string
	if err = tx.QueryRowContext(ctx, query, ws, subject).Scan(&id); err != nil {
		if err == sql.ErrNoRows {
			err = errArchiveAccess
		}
		return fail(err)
	}
	return tx, nil
}
func (s *server) handleWorkspaceArchive(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !s.requireDB(w) {
		return
	}
	subject, ok := s.authedSubject(w, r)
	if !ok {
		return
	}
	ws := strings.ToLower(r.PathValue("id"))
	scope := r.PathValue("scope")
	operation := r.PathValue("operation")
	if !isValidUUID(ws) {
		writeError(w, 400, "ID workspace tidak valid")
		return
	}
	if operation != "" && operation != "export" && operation != "preview" && operation != "restore" {
		writeError(w, 404, "Tindakan cadangan tidak dikenal")
		return
	}
	// Authorize using the session's real DB even if the archive service is misconfigured.
	tx, err := beginTenant(s.db, subject, ws)
	if err != nil {
		writeError(w, 503, "Pemeriksaan pemilik belum tersedia")
		return
	}
	var owner bool
	err = tx.QueryRowContext(r.Context(), "SELECT app.is_workspace_owner($1) AND app.is_member($1,$2)", ws, subject).Scan(&owner)
	tx.Rollback()
	if err != nil || !owner {
		writeError(w, 403, "Cadangan hanya dapat dikelola Pemilik aktif")
		return
	}
	key, err := base64.StdEncoding.DecodeString(os.Getenv("UMNIA_WORKSPACE_BACKUP_KEY"))
	url := os.Getenv("UMNIA_WORKSPACE_BACKUP_DATABASE_URL")
	if err != nil || len(key) != 32 || url == "" {
		writeError(w, 503, "Layanan cadangan belum dikonfigurasi pada server")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
	defer cancel()
	var envelope archiveEnvelope
	if operation == "preview" || operation == "restore" {
		maxSnapshot, maxRequest := archiveLimits(scope)
		reader := json.NewDecoder(http.MaxBytesReader(w, r.Body, int64(maxRequest)))
		reader.DisallowUnknownFields()
		if err = reader.Decode(&envelope); err != nil {
			var limit *http.MaxBytesError
			if errors.As(err, &limit) {
				writeError(w, 413, "Ukuran berkas melebihi batas cadangan modul ini")
			} else {
				writeError(w, 400, "Berkas cadangan tidak dapat dibaca")
			}
			return
		}
		if reader.Decode(&struct{}{}) != io.EOF || envelope.Format != archiveFormat || envelope.Workspace != ws || envelope.Module != scope || len(envelope.Snapshot) > maxSnapshot || subtle.ConstantTimeCompare([]byte(envelope.Signature), []byte(archiveSignature(key, envelope))) != 1 {
			writeError(w, 400, "Tanda tangan, workspace, atau modul cadangan tidak sesuai")
			return
		}
	}
	db, err := sql.Open("pgx", url)
	if err != nil {
		writeError(w, 503, "Koneksi cadangan belum tersedia")
		return
	}
	defer db.Close()
	merge := operation == "preview" || operation == "restore"
	tx, err = archiveTransaction(ctx, db, ws, subject, merge)
	if err != nil {
		if errors.Is(err, errArchiveAccess) {
			writeError(w, 403, "Pemilik aktif diperlukan")
		} else {
			writeError(w, 503, "Koneksi cadangan belum tersedia")
		}
		return
	}
	defer tx.Rollback()
	scopes, err := archiveRegistry(ctx, tx)
	if err != nil {
		writeError(w, 503, "Cakupan tabel cadangan server belum lengkap")
		return
	}
	if operation == "" {
		modules := []map[string]string{}
		for id := range scopes {
			label := archiveLabels[id]
			if label == "" {
				label = id
			}
			modules = append(modules, map[string]string{"id": id, "label": label})
		}
		sort.Slice(modules, func(i, j int) bool { return modules[i]["id"] < modules[j]["id"] })
		writeJSON(w, 200, map[string]any{"modules": modules})
		return
	}
	if !scopes[scope] {
		writeError(w, 404, "Modul cadangan tidak dikenal")
		return
	}
	tables := archiveScope(scope)
	if !merge {
		snapshot, err := archiveExport(ctx, tx, ws, tables)
		if errors.Is(err, errArchiveSize) {
			writeError(w, 413, "Cadangan melebihi batas ukuran atau 10.000 baris. Hubungi pengelola untuk cadangan lengkap.")
			return
		}
		if err != nil {
			writeError(w, 503, "Cadangan gagal dibaca secara lengkap")
			return
		}
		envelope = archiveEnvelope{Format: archiveFormat, Workspace: ws, Module: scope, Created: time.Now().UTC().Format(time.RFC3339Nano), Snapshot: snapshot}
		envelope.Signature = archiveSignature(key, envelope)
		writeJSON(w, 200, envelope)
		return
	}
	report, err := archiveMerge(ctx, tx, ws, tables, envelope.Snapshot)
	if err != nil {
		if errors.Is(err, errArchiveSchema) {
			writeError(w, 409, "Struktur data cadangan berbeda dari skema saat ini")
		} else if errors.Is(err, errArchiveSize) {
			writeError(w, 413, "Perbandingan melebihi batas data")
		} else {
			writeError(w, 503, "Pemulihan gagal diperiksa. Silakan muat ulang pratinjau")
		}
		return
	}
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(envelope.Signature + ":" + subject + ":" + report.Plan))
	report.Plan = base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	if operation == "restore" {
		if !hmac.Equal([]byte(report.Plan), []byte(r.Header.Get("X-Restore-Plan"))) {
			writeJSON(w, 409, report)
			return
		}
		if !report.CanRestore {
			writeJSON(w, 409, report)
			return
		}
		if report.Missing > 0 {
			err = writeBusinessAudit(tx, ws, subject, "workspace_backup_restored", "workspace", ws, `{"mode":"append_missing"}`)
		}
		if err == nil {
			err = tx.Commit()
		}
		if err != nil {
			writeError(w, 409, "Keadaan workspace berubah. Periksa pratinjau kembali")
			return
		}
	}
	writeJSON(w, 200, report)
}
