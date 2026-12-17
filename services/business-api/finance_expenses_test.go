package main

import (
	"encoding/json"
	"os"
	"testing"
	"time"
)

func TestFinanceExpenses(t *testing.T) {
	env := setupPayments(t)
	path := "/workspaces/" + env.wsA + "/finance/"
	month := time.Now().In(time.FixedZone("WIB", 7*3600)).Format("2006-01")
	report := func(token, period string, want int) map[string]any {
		t.Helper()
		c, r := doJSON(t, env.srv, "GET", path+"results?month="+period+"&page=1", token, nil)
		if c != want {
			t.Fatal(c, r)
		}
		return r
	}
	report(env.ownerToken, month, 403)
	draft, _, _ := seedPaymentChainOn(t, env, env.wsA, env.ownerToken, "COST", "cost", "20000", 24)
	t.Cleanup(func() {
		if _, err := env.boot.Exec("DELETE FROM finance_expenses WHERE workspace_id=$1", env.wsA); err != nil {
			t.Error(err)
		}
	})
	report(env.mgrToken, month, 403)
	report(env.ownerToken, "2026-13", 400)
	post := func(token, key, amount, reason, target string, want int) string {
		t.Helper()
		c, r := doDraftReq(t, env.srv, "POST", path+"expenses", token, []string{key}, map[string]string{"amount_minor": amount, "reason": reason, "reverses_id": target})
		if c != want {
			t.Fatal(c, r)
		}
		id, _ := r["id"].(string)
		return id
	}
	key, _ := uuidNew()
	post(env.mgrToken, key, "7000", "Packing", "", 403)
	post(env.ownerToken, key, "0", "Packing", "", 400)
	post(env.ownerToken, key, "7000", "  ", "", 400)
	id := post(env.ownerToken, key, "7000", "Packing", "", 201)
	if post(env.ownerToken, key, "7000", "Packing", "", 200) != id {
		t.Fatal("duplicate")
	}
	post(env.ownerToken, key, "8000", "Packing", "", 409)
	c, p := proposePayment(t, env.srv, env.wsA, draft, env.mgrToken, "cost-pay", map[string]any{"amount_minor": "20000", "tendered_minor": "40000", "currency": "IDR", "method": "transfer"})
	if c != 201 {
		t.Fatal(c, p)
	}
	if c, p = approvePayment(t, env.srv, env.wsA, draft, p["id"].(string), env.ownerToken, "cost-approve"); c != 201 {
		t.Fatal(c, p)
	}
	check := func(period, income, cost, net string) {
		t.Helper()
		r := report(env.ownerToken, period, 200)
		if r["income_minor"] != income || r["expense_minor"] != cost || r["net_minor"] != net {
			t.Fatal(r)
		}
	}
	check(month, "20000", "7000", "13000")
	if _, err := env.boot.Exec("UPDATE finance_expenses SET recorded_at='2025-01-31 17:00:00+00' WHERE id=$1", id); err != nil {
		t.Fatal(err)
	}
	check("2025-01", "0", "0", "0")
	check("2025-02", "0", "7000", "-7000")
	key, _ = uuidNew()
	rev := post(env.ownerToken, key, "", "Wrong entry", id, 201)
	key, _ = uuidNew()
	post(env.ownerToken, key, "", "Duplicate", id, 409)
	post(env.ownerToken, key, "", "Invalid", rev, 409)
	check(month, "20000", "-7000", "27000")
	check("2025-02", "0", "7000", "-7000")
	var n int
	if err := env.boot.QueryRow("SELECT count(*) FROM audit_events WHERE workspace_id=$1 AND entity_type='finance_expense'", env.wsA).Scan(&n); err != nil || n != 2 {
		t.Fatal(n, err)
	}
	t.Run("restore", func(t *testing.T) {
		if os.Getenv("UMNIA_WORKSPACE_BACKUP_DATABASE_URL") == "" {
			t.Skip("archive QA database login required")
		}
		t.Setenv("UMNIA_WORKSPACE_BACKUP_KEY", "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=")
		call := archiveTestClient(t, env)
		snap := call(env.wsA, "finance.basic", "export", env.ownerToken, "", nil, 200)
		var legacy archiveEnvelope
		var tables []archiveTable
		if json.Unmarshal(snap, &legacy) != nil || json.Unmarshal(legacy.Snapshot, &tables) != nil || tables[len(tables)-1].Name != "finance_expenses" {
			t.Fatal("archive tables")
		}
		legacy.Snapshot, _ = json.Marshal(tables[:len(tables)-1])
		legacy.Signature = archiveSignature(make([]byte, 32), legacy)
		old, _ := json.Marshal(legacy)
		call(env.wsA, "finance.basic", "preview", env.ownerToken, "", old, 200)
		if _, err := env.boot.Exec("INSERT INTO finance_expenses(workspace_id,recorded_by,reason,request_key,reverses_id) SELECT workspace_id,recorded_by,reason,gen_random_uuid(),id FROM finance_expenses WHERE id=$1", rev); err == nil {
			t.Fatal("chained reversal allowed")
		}
		if _, err := env.boot.Exec("DELETE FROM finance_expenses WHERE workspace_id=$1", env.wsA); err != nil {
			t.Fatal(err)
		}
		post(env.ownerToken, key, "1000", "New cost", "", 201)
		var preview archiveReport
		if err := json.Unmarshal(call(env.wsA, "finance.basic", "preview", env.ownerToken, "", snap, 200), &preview); err != nil || !preview.CanRestore || preview.Missing != 2 {
			t.Fatal(preview, err)
		}
		call(env.wsA, "finance.basic", "restore", env.ownerToken, preview.Plan, snap, 200)
		check(month, "20000", "-6000", "26000")
	})
}
