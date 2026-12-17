package main

import (
	"encoding/json"
	"os"
	"testing"
	"time"
)

func TestFinanceBudget(t *testing.T) {
	env := setupPayments(t)
	seedPaymentChainOn(t, env, env.wsA, env.ownerToken, "BUDGET", "budget", "20000", 24)
	t.Cleanup(func() {
		for _, table := range []string{"finance_budgets", "finance_expenses"} {
			if _, err := env.boot.Exec("DELETE FROM "+table+" WHERE workspace_id=$1", env.wsA); err != nil {
				t.Error(err)
			}
		}
	})
	month := time.Now().In(time.FixedZone("WIB", 7*3600)).Format("2006-01")
	path := "/workspaces/" + env.wsA + "/finance/"
	post := func(token, key, route string, body map[string]any, want int) string {
		t.Helper()
		c, r := doDraftReq(t, env.srv, "POST", path+route, token, []string{key}, body)
		if c != want {
			t.Fatal(c, r)
		}
		id, _ := r["id"].(string)
		return id
	}
	key, _ := uuidNew()
	budget := map[string]any{"month": month, "amount_minor": "5000", "revision": 0}
	post(env.mgrToken, key, "budgets", budget, 403)
	post(env.ownerToken, key, "budgets", budget, 201)
	post(env.ownerToken, key, "budgets", budget, 200)
	budget["amount_minor"] = "9000"
	post(env.ownerToken, key, "budgets", budget, 409)
	key, _ = uuidNew()
	post(env.ownerToken, key, "budgets", budget, 409)
	expense := map[string]any{"category": "unknown", "amount_minor": "7000", "approved_balance": "-7000", "reason": "Delivery"}
	post(env.ownerToken, key, "expenses", expense, 400)
	expense["category"] = "transport"
	id := post(env.ownerToken, key, "expenses", expense, 201)
	expense["category"] = "rent"
	post(env.ownerToken, key, "expenses", expense, 409)
	check := func(available any, spent string) {
		t.Helper()
		c, r := doJSON(t, env.srv, "GET", path+"results?month="+month+"&page=1", env.ownerToken, nil)
		if c != 200 || r["available_minor"] != available {
			t.Fatal(c, r)
		}
		rows := r["categories"].([]any)
		if len(rows) != 1 || rows[0].(map[string]any)["code"] != "transport" || rows[0].(map[string]any)["spent_minor"] != spent {
			t.Fatal(rows)
		}
	}
	check("-2000", "7000")
	key, _ = uuidNew()
	post(env.ownerToken, key, "expenses", map[string]any{"reverses_id": id, "reason": "Correction"}, 201)
	check("5000", "0")
	budget["revision"] = 1
	budget["amount_minor"] = "0"
	post(env.ownerToken, key, "budgets", budget, 201)
	check(nil, "0")
	t.Run("restore old budget without replacing later revision", func(t *testing.T) {
		if os.Getenv("UMNIA_WORKSPACE_BACKUP_DATABASE_URL") == "" {
			t.Skip("archive login required")
		}
		t.Setenv("UMNIA_WORKSPACE_BACKUP_KEY", "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=")
		call := archiveTestClient(t, env)
		snap := call(env.wsA, "finance.basic", "export", env.ownerToken, "", nil, 200)
		key, _ = uuidNew()
		budget["revision"] = 2
		budget["amount_minor"] = "8000"
		post(env.ownerToken, key, "budgets", budget, 201)
		if _, err := env.boot.Exec("DELETE FROM finance_budgets WHERE workspace_id=$1 AND revision=1", env.wsA); err != nil {
			t.Fatal(err)
		}
		var preview archiveReport
		if err := json.Unmarshal(call(env.wsA, "finance.basic", "preview", env.ownerToken, "", snap, 200), &preview); err != nil || !preview.CanRestore || preview.Missing != 1 {
			t.Fatal(preview, err)
		}
		call(env.wsA, "finance.basic", "restore", env.ownerToken, preview.Plan, snap, 200)
		check("8000", "0")
	})
}
