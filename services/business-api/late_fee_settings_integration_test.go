package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"os"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

const lateFeeTestAudit = "rental_late_fee_settings_saved"

type lateFeeWirePolicy struct {
	Method           string `json:"method"`
	RateValue        int64  `json:"rate_value"`
	SetRule          string `json:"set_rule"`
	RoundingEnabled  bool   `json:"rounding_enabled"`
	CourierDateBasis string `json:"courier_date_basis"`
}

type lateFeeWireChange struct {
	ExpectedRevision int64 `json:"expected_revision"`
	lateFeeWirePolicy
}

var lateFeeTestDefaults = lateFeeWirePolicy{"fixed", 10000, "cost_share", false, "received"}

func lateFeePath(workspace string) string {
	return "/workspaces/" + workspace + "/rental/late-fee-settings"
}

func lateFeeJSON(t *testing.T, value any) string {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("encode settings request: %v", err)
	}
	return string(raw)
}

func lateFeeRequest(t *testing.T, env *activationEnv, workspace, token, method string, body any, want int) map[string]any {
	t.Helper()
	code, reply := doJSON(t, env.srv, method, lateFeePath(workspace), token, body)
	if code != want {
		t.Fatalf("%s settings: got %d (%v), want %d", method, code, reply, want)
	}
	if code != http.StatusOK {
		assertFlatError(t, reply, "")
		if len(reply) != 1 {
			t.Fatalf("settings error disclosed extra fields: %v", reply)
		}
	}
	return reply
}

func assertLateFeeReply(t *testing.T, reply map[string]any, workspace string, revision int64, policy lateFeeWirePolicy) {
	t.Helper()
	want := map[string]any{"workspace_id": workspace, "revision": float64(revision), "method": policy.Method,
		"rate_value": float64(policy.RateValue), "set_rule": policy.SetRule, "rounding_enabled": policy.RoundingEnabled,
		"courier_date_basis": policy.CourierDateBasis}
	if !reflect.DeepEqual(reply, want) {
		t.Fatalf("settings: got %v, want %v", reply, want)
	}
}

func cleanLateFeeFixture(t *testing.T, env *activationEnv, workspace string, tables ...string) {
	t.Helper()
	t.Cleanup(func() {
		for _, table := range tables {
			if _, err := env.boot.Exec(`DELETE FROM `+table+` WHERE workspace_id = $1`, workspace); err != nil {
				t.Errorf("clean synthetic %s: %v", table, err)
			}
		}
	})
}

func setupLateFeeSettings(t *testing.T) *activationEnv {
	t.Helper()
	if os.Getenv("BUSINESS_DATABASE_URL") == "" || os.Getenv("BUSINESS_BOOTSTRAP_DATABASE_URL") == "" {
		t.Fatal("settings integration requires both runtime and bootstrap synthetic database fixtures")
	}
	env := setupPayments(t)
	cleanLateFeeFixture(t, env, env.wsA, "rental_late_fee_settings")
	cleanLateFeeFixture(t, env, env.wsB, "rental_late_fee_settings")
	return env
}

func assertLateFeeOwnerControl(t *testing.T, env *activationEnv, workspace string) {
	t.Helper()
	code, body := doJSON(t, env.srv, "GET", "/workspaces/"+workspace, env.ownerToken, nil)
	if code != 200 || body["id"] != workspace || body["owner_subject_id"] != env.ownerID {
		t.Fatalf("authenticated workspace control: got %d %v", code, body)
	}
}

func seedLateFeeHistory(t *testing.T, env *activationEnv) {
	t.Helper()
	cleanLateFeeFixture(t, env, env.wsA, "rental_custody")
	refs := seedCustodyRefs(t, env, "SKU-LATE-FEE", "late-fee", 3*time.Second, 6*time.Second, 50*time.Hour)
	activateFinance(t, env, env.wsA, env.ownerToken)
	payPosted(t, env, env.wsA, refs.draftID, env.mgrToken, env.ownerToken, "late-fee-payment", "100000", "IDR")
	waitUntil(t, env.boot, refs.starts)
	code, body := handover(t, env.srv, env.wsA, refs.draftID, env.ownerToken, "late-fee-out", handoverBody(refs.assetID, refs.holdID))
	if code != 201 || body["status"] != "out" {
		t.Fatalf("seed custody: got %d %v", code, body)
	}
	finance := snapshotPayments(t, env, refs.factID)
	if finance.payments != 1 || finance.posted != 1 || countRows(t, env.boot, "rental_custody", env.wsA) != 1 {
		t.Fatal("expected a stored agreed price, a posted payment and an open custody record")
	}
}

type lateFeeRow struct{ table, contents string }

// Include row keys and every stored value: a count alone misses an in-place edit.
func readLateFeeRows(t *testing.T, env *activationEnv, second string) map[lateFeeRow]bool {
	t.Helper()
	tables := strings.Fields(`rental_late_fee_settings audit_events
		workspace_memberships membership_roles module_installations module_entitlements parties catalog_items
		rental_contracts price_versions rental_agreed_prices rental_payment_proposals rental_payments
		rental_payment_reversal_proposals rental_payment_reversals physical_assets rental_holds rental_custody
		inventory_items inventory_movements`)
	var operatorAudits bool
	if err := env.boot.QueryRow(`SELECT to_regclass('public.operator_audit_events') IS NOT NULL`).Scan(&operatorAudits); err != nil {
		t.Fatalf("check optional operator audit table: %v", err)
	}
	if operatorAudits {
		tables = append(tables, "operator_audit_events")
	}
	queries := []string{`SELECT 'workspaces', to_jsonb(w)::text FROM workspaces w WHERE id IN ($1,$2)`}
	for _, table := range tables {
		queries = append(queries, `SELECT '`+table+`', to_jsonb(f)::text FROM `+table+` f WHERE workspace_id IN ($1,$2)`)
	}
	rows, err := env.boot.Query(strings.Join(queries, " UNION ALL "), env.wsA, second)
	if err != nil {
		t.Fatalf("read synthetic workspace rows: %v", err)
	}
	defer rows.Close()
	result := make(map[lateFeeRow]bool)
	for rows.Next() {
		var row lateFeeRow
		if err := rows.Scan(&row.table, &row.contents); err != nil {
			t.Fatalf("scan workspace row: %v", err)
		}
		result[row] = true
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("finish workspace snapshot: %v", err)
	}
	return result
}

type lateFeeWitness struct {
	env    *activationEnv
	second string
	want   map[lateFeeRow]bool
}

func (w lateFeeWitness) check(t *testing.T) {
	t.Helper()
	got := readLateFeeRows(t, w.env, w.second)
	for row := range w.want {
		if !got[row] {
			t.Fatalf("settings action removed or changed an existing %s row", row.table)
		}
	}
	for row := range got {
		if !w.want[row] {
			t.Fatalf("unexpected %s row after settings action", row.table)
		}
	}
}

func (w lateFeeWitness) expectAppend(t *testing.T, workspace string, revision int64, policy lateFeeWirePolicy) {
	t.Helper()
	setting, audit := lateFeeRow{table: "rental_late_fee_settings"}, lateFeeRow{table: "audit_events"}
	err := w.env.boot.QueryRow(`SELECT to_jsonb(s)::text, to_jsonb(a)::text FROM rental_late_fee_settings s
		JOIN audit_events a ON a.workspace_id = s.workspace_id AND a.entity_id = s.workspace_id
		  AND a.entity_type = 'rental_late_fee_settings' AND a.details->'revision' = to_jsonb(s.revision)
		WHERE s.workspace_id = $1 AND s.revision = $2 AND s.method = $3 AND s.rate_value = $4
		  AND s.set_rule = $5 AND s.rounding_enabled = $6 AND a.actor_subject_id = $7 AND a.action = $8 AND s.courier_date_basis = $9`,
		workspace, revision, policy.Method, policy.RateValue, policy.SetRule, policy.RoundingEnabled,
		w.env.ownerID, lateFeeTestAudit, policy.CourierDateBasis).Scan(&setting.contents, &audit.contents)
	if err != nil || w.want[setting] || w.want[audit] {
		t.Fatalf("expected one new policy and its owner's audit for %s revision %d: %v", workspace, revision, err)
	}
	w.want[setting], w.want[audit] = true, true
}

func (w lateFeeWitness) read(t *testing.T, workspace string, revision int64, policy lateFeeWirePolicy) {
	t.Helper()
	reply := lateFeeRequest(t, w.env, workspace, w.env.ownerToken, "GET", nil, 200)
	assertLateFeeReply(t, reply, workspace, revision, policy)
	w.check(t)
}

func (w lateFeeWitness) save(t *testing.T, workspace string, policy lateFeeWirePolicy, expected, revision int64, appended bool) {
	t.Helper()
	reply := lateFeeRequest(t, w.env, workspace, w.env.ownerToken, "POST", lateFeeWireChange{expected, policy}, 200)
	assertLateFeeReply(t, reply, workspace, revision, policy)
	if appended {
		w.expectAppend(t, workspace, revision, policy)
	}
	w.check(t)
}

func (w lateFeeWitness) reject(t *testing.T, workspace, token, method string, body any, status int) {
	t.Helper()
	lateFeeRequest(t, w.env, workspace, token, method, body, status)
	w.check(t)
}

func TestRentalLateFeeSettingsPersistence(t *testing.T) {
	env := setupLateFeeSettings(t)
	first := env.wsA
	second := createWorkspace(t, env.srv, env.ownerToken, "Second rental workspace")
	if first == second || second == env.wsB {
		t.Fatal("the same-owner fixture requires a distinct second workspace")
	}
	cleanLateFeeFixture(t, env, second, "rental_late_fee_settings", "module_installations", "module_entitlements")
	activateRentalOn(t, env, second, env.ownerToken)
	seedLateFeeHistory(t, env)
	for _, workspace := range []string{first, second} {
		assertLateFeeOwnerControl(t, env, workspace)
		assertLateFeeCounts(t, env, workspace, 0)
	}
	witness := lateFeeWitness{env, second, readLateFeeRows(t, env, second)}
	asset := lateFeeWirePolicy{"asset_percent", 200, "whole_set", true, "dispatched"}
	zero := lateFeeWirePolicy{"rent_percent", 0, "cost_share", false, "received"}
	witness.read(t, first, 0, lateFeeTestDefaults)
	witness.read(t, second, 0, lateFeeTestDefaults)
	witness.save(t, first, lateFeeTestDefaults, 0, 1, true)
	witness.save(t, first, lateFeeTestDefaults, 0, 1, false)
	witness.save(t, second, asset, 0, 1, true)
	witness.save(t, second, asset, 0, 1, false)
	witness.save(t, second, asset, 1, 1, false)
	witness.reject(t, second, env.ownerToken, "POST", lateFeeWireChange{0, lateFeeTestDefaults}, 409)
	witness.save(t, first, asset, 1, 2, true)
	witness.read(t, first, 2, asset)
	witness.save(t, first, zero, 2, 3, true)
	witness.save(t, first, zero, 2, 3, false)
	witness.save(t, first, zero, 3, 3, false)
	witness.reject(t, first, env.ownerToken, "POST", lateFeeWireChange{1, zero}, 409)
	witness.reject(t, first, env.otherToken, "GET", nil, 403)
	witness.reject(t, first, env.otherToken, "POST", lateFeeWireChange{3, asset}, 403)
	witness.read(t, first, 3, zero)
	witness.read(t, second, 1, asset)
	witness.read(t, first, 3, zero)
	assertLateFeeRLSBlocked(t, env, first, env.ownerID, second, 2)
	assertLateFeeRLSBlocked(t, env, second, env.ownerID, first, 4)
	witness.check(t)
	checkConcurrentLateFeeEditors(t, witness, 3)
}

func TestRentalLateFeeSettingsLegacySaveRetainsCourierBasis(t *testing.T) {
	env := setupLateFeeSettings(t)
	activateRental(t, env)
	policy := lateFeeTestDefaults
	policy.CourierDateBasis = "dispatched"
	reply := lateFeeRequest(t, env, env.wsA, env.ownerToken, "POST", lateFeeWireChange{0, policy}, 200)
	assertLateFeeReply(t, reply, env.wsA, 1, policy)

	legacy := map[string]any{"expected_revision": 1, "method": "fixed", "rate_value": 18000,
		"set_rule": "cost_share", "rounding_enabled": false}
	policy.RateValue = 18000
	for _, expected := range []int{1, 1, 2} {
		legacy["expected_revision"] = expected
		reply = lateFeeRequest(t, env, env.wsA, env.ownerToken, "POST", legacy, 200)
		assertLateFeeReply(t, reply, env.wsA, 2, policy)
	}
	assertLateFeeCounts(t, env, env.wsA, 2)

	// A running pre-017 binary also omits the column from its SQL INSERT.
	tx, err := beginTenant(env.db, env.ownerID, env.wsA)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	_, err = tx.Exec(`INSERT INTO rental_late_fee_settings
		(workspace_id, revision, method, rate_value, set_rule, rounding_enabled)
		VALUES ($1, 3, 'fixed', 19000, 'cost_share', false)`, env.wsA)
	if err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	policy.RateValue = 19000
	reply = lateFeeRequest(t, env, env.wsA, env.ownerToken, "GET", nil, 200)
	assertLateFeeReply(t, reply, env.wsA, 3, policy)
	assertLateFeeCounts(t, env, env.wsA, 3)
}

func checkConcurrentLateFeeEditors(t *testing.T, witness lateFeeWitness, revision int64) {
	t.Helper()
	env := witness.env
	candidates := []lateFeeWirePolicy{{"fixed", 10000, "cost_share", false, "received"}, {"fixed", 15000, "cost_share", false, "received"}}
	var ready sync.WaitGroup
	ready.Add(len(candidates))
	editor := func(policy lateFeeWirePolicy) func() (int, map[string]any, error) {
		return func() (int, map[string]any, error) {
			ready.Done()
			ready.Wait()
			return callDraftAPI(env.srv, "POST", lateFeePath(env.wsA), env.ownerToken, nil, lateFeeWireChange{revision, policy})
		}
	}
	codes, bodies := parallel(t, editor(candidates[0]), editor(candidates[1]))
	winner := 0
	if codes[0] == http.StatusConflict {
		winner = 1
	}
	if codes[winner] != 200 || codes[1-winner] != 409 {
		t.Fatalf("two editors at revision %d: got %v, want one save and one conflict", revision, codes)
	}
	assertFlatError(t, bodies[1-winner], "")
	assertLateFeeReply(t, bodies[winner], env.wsA, revision+1, candidates[winner])
	witness.expectAppend(t, env.wsA, revision+1, candidates[winner])
	witness.check(t)
	witness.read(t, env.wsA, revision+1, candidates[winner])
}

func assertLateFeeCounts(t *testing.T, env *activationEnv, workspace string, want int) {
	t.Helper()
	rows := countRows(t, env.boot, "rental_late_fee_settings", workspace)
	audits := countBusinessAudits(t, env.boot, workspace, lateFeeTestAudit)
	if rows != want || audits != want {
		t.Fatalf("settings in %s: got %d revisions and %d audits, want %d each", workspace, rows, audits, want)
	}
}

func assertLateFeeRLSBlocked(t *testing.T, env *activationEnv, scope, subject, target string, nextRevision int64) {
	t.Helper()
	tx := tenantTx(t, env.db, scope, subject)
	defer tx.Rollback()
	var count int
	if err := tx.QueryRow(`SELECT count(*) FROM rental_late_fee_settings WHERE workspace_id=$1`, target).Scan(&count); err != nil || count != 0 {
		t.Fatalf("unexpected RLS read: count=%d error=%v", count, err)
	}
	_, err := tx.Exec(`INSERT INTO rental_late_fee_settings (workspace_id,revision,method,rate_value,set_rule,rounding_enabled)
		VALUES ($1,$2,'fixed',0,'cost_share',false)`, target, nextRevision)
	if pgCode(err) != "42501" {
		t.Fatalf("expected RLS write denial, got %v", err)
	}
}

func denyLateFeeAccess(t *testing.T, env *activationEnv, token string, status int, revision int64) {
	t.Helper()
	witness := lateFeeWitness{env, env.wsB, readLateFeeRows(t, env, env.wsB)}
	change := lateFeeWireChange{revision, lateFeeWirePolicy{"fixed", 13500, "whole_set", true, "received"}}
	witness.reject(t, env.wsA, token, "GET", nil, status)
	witness.reject(t, env.wsA, token, "POST", change, status)
	if revision > 0 {
		witness.reject(t, env.wsA, token, "POST", lateFeeWireChange{revision, lateFeeTestDefaults}, status)
		witness.reject(t, env.wsA, token, "POST", lateFeeWireChange{revision - 1, lateFeeTestDefaults}, status)
	}
}

func checkLateFeeOwnerRoleAlias(t *testing.T, env *activationEnv) {
	t.Helper()
	if _, err := env.boot.Exec(`INSERT INTO membership_roles (workspace_id, subject_id, role) VALUES ($1,$2,'owner')`, env.wsA, env.mgrID); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := env.boot.Exec(`DELETE FROM membership_roles WHERE workspace_id=$1 AND subject_id=$2 AND role='owner'`, env.wsA, env.mgrID); err != nil {
			t.Errorf("remove fixture owner role: %v", err)
		}
	})
	denyLateFeeAccess(t, env, env.mgrToken, 403, 1)
	assertLateFeeRLSBlocked(t, env, env.wsA, env.mgrID, env.wsA, 2)
}

func TestRentalLateFeeSettingsAccess(t *testing.T) {
	env := setupLateFeeSettings(t)
	assertLateFeeOwnerControl(t, env, env.wsA)
	denyLateFeeAccess(t, env, "", 401, 0)
	denyLateFeeAccess(t, env, env.ownerToken, 403, 0)
	grantEntitlement(t, env.boot, env.wsA, "rental.basic", "0.1.0")
	denyLateFeeAccess(t, env, env.ownerToken, 403, 0)
	activateRental(t, env)
	initial := lateFeeRequest(t, env, env.wsA, env.ownerToken, "POST", lateFeeWireChange{0, lateFeeTestDefaults}, 200)
	assertLateFeeReply(t, initial, env.wsA, 1, lateFeeTestDefaults)
	activateRentalOn(t, env, env.wsB, env.otherToken)
	other := lateFeeRequest(t, env, env.wsB, env.otherToken, "GET", nil, 200)
	assertLateFeeReply(t, other, env.wsB, 0, lateFeeTestDefaults)
	for _, token := range []string{env.mgrToken, env.cashToken, env.otherToken} {
		denyLateFeeAccess(t, env, token, 403, 1)
	}
	checkLateFeeOwnerRoleAlias(t, env)
	assertLateFeeRLSBlocked(t, env, env.wsB, env.otherID, env.wsA, 2)
	var role string
	var mutable bool
	if err := env.db.QueryRow(`SELECT current_user, has_table_privilege(current_user,'rental_late_fee_settings','UPDATE,DELETE,TRUNCATE')`).Scan(&role, &mutable); err != nil || role != "umnia_business" || mutable {
		t.Fatalf("runtime grants: role=%s mutable=%t error=%v", role, mutable, err)
	}
	if code, body := deactivateModule(t, env.srv, env.wsA, "rental.basic", env.ownerToken); code != 200 {
		t.Fatalf("deactivate Rental: %d %v", code, body)
	}
	denyLateFeeAccess(t, env, env.ownerToken, 403, 1)
	activateRental(t, env)
	revokeEntitlement(t, env.boot, env.wsA, "rental.basic")
	denyLateFeeAccess(t, env, env.ownerToken, 403, 1)
	grantEntitlement(t, env.boot, env.wsA, "rental.basic", "0.1.0")
	restored := lateFeeRequest(t, env, env.wsA, env.ownerToken, "GET", nil, 200)
	assertLateFeeReply(t, restored, env.wsA, 1, lateFeeTestDefaults)
	assertLateFeeCounts(t, env, env.wsA, 1)
	t.Run("suspended actual owner", func(t *testing.T) {
		const update = `UPDATE workspace_memberships SET status=$3 WHERE workspace_id=$1 AND subject_id=$2`
		if _, err := env.boot.Exec(update, env.wsA, env.ownerID, "suspended"); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if _, err := env.boot.Exec(update, env.wsA, env.ownerID, "active"); err != nil {
				t.Errorf("restore fixture membership: %v", err)
			}
		})
		denyLateFeeAccess(t, env, env.ownerToken, 403, 1)
	})
}

func TestRentalLateFeeSettingsStrictPayload(t *testing.T) {
	env := setupLateFeeSettings(t)
	activateRental(t, env)
	witness := lateFeeWitness{env, env.wsB, readLateFeeRows(t, env, env.wsB)}
	policy := lateFeeWirePolicy{"asset_percent", 2147483647, "whole_set", true, "dispatched"}
	valid := lateFeeJSON(t, lateFeeWireChange{0, policy})
	var fields map[string]any
	if err := json.Unmarshal([]byte(valid), &fields); err != nil {
		t.Fatal(err)
	}
	rejectRaw := func(label, raw string) {
		t.Helper()
		code, body := doRaw(t, env.srv, "POST", lateFeePath(env.wsA), env.ownerToken, raw)
		if code != 400 {
			t.Fatalf("%s: got %d (%v), want 400", label, code, body)
		}
		assertFlatError(t, body, "")
		witness.check(t)
	}
	for _, field := range []string{"method", "rate_value", "set_rule", "rounding_enabled", "expected_revision"} {
		missing := maps.Clone(fields)
		delete(missing, field)
		rejectRaw("missing "+field, lateFeeJSON(t, missing))
	}
	for _, invalid := range []struct {
		field string
		value any
	}{
		{"courier_date_basis", nil}, {"courier_date_basis", ""}, {"courier_date_basis", "returned"}, {"courier_date_basis", 0},
		{"method", "weekly"}, {"set_rule", "split_evenly"}, {"rate_value", -1}, {"rate_value", 0.5},
		{"rate_value", int64(2147483648)}, {"rate_value", "200"}, {"rate_value", nil},
		{"rounding_enabled", nil}, {"rounding_enabled", 1}, {"expected_revision", nil}, {"expected_revision", "0"},
		{"expected_revision", -1}, {"expected_revision", 0.5}, {"expected_revision", json.RawMessage("9223372036854775808")},
		{"workspace_id", env.wsB}, {"actor_subject_id", env.otherID}, {"charge", 1},
	} {
		body := maps.Clone(fields)
		body[invalid.field] = invalid.value
		rejectRaw(fmt.Sprintf("%s=%v", invalid.field, invalid.value), lateFeeJSON(t, body))
	}
	const limit = 16 << 10
	atLimit := valid + strings.Repeat(" ", limit-len(valid))
	for _, raw := range []string{"", "null", "{", "[" + valid + "]", valid + " {}", atLimit + " "} {
		rejectRaw(fmt.Sprintf("invalid document (%d bytes)", len(raw)), raw)
	}
	checkLateFeeWireBoundaries(t, witness, atLimit, policy)
}

func checkLateFeeWireBoundaries(t *testing.T, witness lateFeeWitness, atLimit string, policy lateFeeWirePolicy) {
	t.Helper()
	env := witness.env
	for _, method := range []string{"GET", "POST"} {
		var body any
		if method == "POST" {
			body = lateFeeWireChange{0, policy}
		}
		code, reply := doJSON(t, env.srv, method, lateFeePath(env.wsA)+"?workspace_id="+env.wsB, env.ownerToken, body)
		if code != 400 {
			t.Fatalf("%s with query: got %d, want 400", method, code)
		}
		assertFlatError(t, reply, "")
		witness.check(t)
	}
	code, reply := doRaw(t, env.srv, "POST", lateFeePath(env.wsA), env.ownerToken, atLimit)
	if code != 200 {
		t.Fatalf("valid 16 KiB document: got %d (%v), want 200", code, reply)
	}
	assertLateFeeReply(t, reply, env.wsA, 1, policy)
	witness.expectAppend(t, env.wsA, 1, policy)
	witness.check(t)
	witness.reject(t, env.wsA, env.ownerToken, "POST", lateFeeWireChange{1<<63 - 1, policy}, 409)
}

func TestRentalLateFeeSettingsAuditRollback(t *testing.T) {
	env := setupLateFeeSettings(t)
	activateRental(t, env)
	witness := lateFeeWitness{env, env.wsB, readLateFeeRows(t, env, env.wsB)}
	witness.save(t, env.wsA, lateFeeTestDefaults, 0, 1, true)
	updated := lateFeeWirePolicy{"rent_percent", 500, "whole_set", true, "received"}
	fault := "qa_late_fee_" + strings.ReplaceAll(env.wsA, "-", "")
	condition := fmt.Sprintf("NEW.workspace_id = '%s'::uuid AND NEW.action = '%s'", env.wsA, lateFeeTestAudit)
	installPaymentTrigger(t, env.boot, fault, fault, "audit_events", "BEFORE INSERT", condition)
	witness.reject(t, env.wsA, env.ownerToken, "POST", lateFeeWireChange{1, updated}, 500)
	witness.read(t, env.wsA, 1, lateFeeTestDefaults)
	dropPaymentTrigger(t, env.boot, fault, fault, "audit_events")
	witness.save(t, env.wsA, updated, 1, 2, true)
}

func TestRentalLateFeeSettingsWriteGuard(t *testing.T) {
	env := setupLateFeeSettings(t)
	activateRental(t, env)
	const insert = `INSERT INTO rental_late_fee_settings
		(workspace_id,revision,method,rate_value,set_rule,rounding_enabled)
		VALUES ($1,1,'fixed',10000,'cost_share',false)`
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	for _, isolation := range []sql.IsolationLevel{sql.LevelRepeatableRead, sql.LevelSerializable} {
		t.Run(isolation.String(), func(t *testing.T) {
			tx, err := env.db.BeginTx(ctx, &sql.TxOptions{Isolation: isolation})
			if err != nil {
				t.Fatal(err)
			}
			defer tx.Rollback()
			if _, err := tx.ExecContext(ctx, `SELECT set_config('app.current_workspace_id',$1,true),
				set_config('app.current_subject_id',$2,true)`, env.wsA, env.ownerID); err != nil {
				t.Fatal(err)
			}
			if _, err := tx.ExecContext(ctx, insert, env.wsA); pgCode(err) != "25000" {
				t.Fatalf("unsupported isolation: %v", err)
			}
		})
	}

	holder, err := env.boot.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer holder.Rollback()
	if err := lockWorkspace(holder, env.wsA); err != nil {
		t.Fatal(err)
	}
	if _, err := holder.ExecContext(ctx, `DELETE FROM module_entitlements
		WHERE workspace_id=$1 AND module_id='rental.basic'`, env.wsA); err != nil {
		t.Fatal(err)
	}
	writer := tenantTx(t, env.db, env.wsA, env.ownerID)
	defer writer.Rollback()
	var writerPID int
	if err := writer.QueryRowContext(ctx, "SELECT pg_backend_pid()").Scan(&writerPID); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := writer.ExecContext(ctx, insert, env.wsA)
		done <- err
	}()
	for {
		var waiting bool
		if err := holder.QueryRowContext(ctx, "SELECT pg_backend_pid() = ANY(pg_blocking_pids($1))", writerPID).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		if waiting {
			break
		}
		select {
		case err := <-done:
			t.Fatalf("write returned before workspace lock release: %v", err)
		case <-time.After(10 * time.Millisecond):
		}
	}
	if err := holder.Commit(); err != nil {
		t.Fatal(err)
	}
	if err := <-done; pgCode(err) != "42501" {
		t.Fatalf("access must be checked after lock acquisition: %v", err)
	}
}
