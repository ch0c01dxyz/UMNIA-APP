package main

import (
	"encoding/json"
	"net/http"
	"os"
	"strings"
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
		body := map[string]string{"amount_minor": amount, "reason": reason, "reverses_id": target}
		if reason == "Packing" && (amount == "7000" || amount == "8000") {
			body["approved_balance"] = "-7000"
		}
		c, r := doDraftReq(t, env.srv, "POST", path+"expenses", token, []string{key}, body)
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
	flow := report(env.ownerToken, month, 200)
	if flow["opening_minor"] != "0" || flow["incoming_minor"] != "20000" || flow["outgoing_minor"] != "7000" || flow["closing_minor"] != "13000" {
		t.Fatal(flow)
	}
	t.Run("legacy snapshot without party", func(t *testing.T) {
		tx, err := env.boot.Begin()
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback()
		ctx := t.Context()
		sc, err := archiveColumns(ctx, tx, "finance_expenses")
		if err != nil {
			t.Fatal(err)
		}
		var raw json.RawMessage
		if err = tx.QueryRow(`SELECT to_jsonb(e)-'party'-'due_date'-'category' FROM finance_expenses e WHERE workspace_id=$1`, env.wsA).Scan(&raw); err != nil {
			t.Fatal(err)
		}
		blob, err := json.Marshal([]archiveTable{{Name: "finance_expenses", Schema: sc.beforeParty, Rows: []json.RawMessage{raw}}})
		if err != nil {
			t.Fatal(err)
		}
		report, err := archiveMerge(ctx, tx, env.wsA, []string{"finance_expenses"}, blob)
		if err != nil || report.Unchanged != 1 || !report.CanRestore {
			t.Fatal(report, err)
		}
	})
	rows := flow["annual"].([]any)
	if len(rows) != int(time.Now().In(time.FixedZone("WIB", 7*3600)).Month()) {
		t.Fatal(rows)
	}
	row := rows[len(rows)-1].(map[string]any)
	if row["income_minor"] != "20000" || row["expense_minor"] != "7000" || row["month"] != month {
		t.Fatal(row)
	}
	paymentID := p["id"].(string)
	if c, p = proposeReversal(t, env.srv, env.wsA, draft, paymentID, env.mgrToken, "cost-correct", map[string]any{"reason": "Wrong payment"}); c != 201 {
		t.Fatal(c, p)
	}
	proposalID := p["id"].(string)
	if c, p = approveReversal(t, env.srv, env.wsA, draft, paymentID, proposalID, env.ownerToken, "cost-confirm"); c != 409 || p["projected_balance"] != "-7000" {
		t.Fatal(c, p)
	}
	check(month, "20000", "7000", "13000")
	if _, err := env.boot.Exec("UPDATE finance_expenses SET recorded_at='2025-01-31 17:00:00+00' WHERE id=$1", id); err != nil {
		t.Fatal(err)
	}
	check("2025-01", "0", "0", "0")
	annual := report(env.ownerToken, "2026-12", 200)["annual"].([]any)
	if len(annual) != 12 || annual[0].(map[string]any)["previous_expense_minor"] != "0" || annual[1].(map[string]any)["previous_expense_minor"] != "7000" {
		t.Fatal(annual)
	}
	if prior := report(env.ownerToken, "2025-03", 200); prior["opening_minor"] != "-7000" || prior["closing_minor"] != "-7000" || prior["outgoing_minor"] != "0" {
		t.Fatal(prior)
	}
	check("2025-02", "0", "7000", "-7000")
	key, _ = uuidNew()
	rev := post(env.ownerToken, key, "", "Wrong entry", id, 201)
	key, _ = uuidNew()
	post(env.ownerToken, key, "", "Duplicate", id, 409)
	post(env.ownerToken, key, "", "Invalid", rev, 409)
	check(month, "20000", "-7000", "27000")
	if current := report(env.ownerToken, month, 200); current["opening_minor"] != "-7000" || current["incoming_minor"] != "27000" || current["closing_minor"] != "20000" {
		t.Fatal(current)
	}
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
		if json.Unmarshal(snap, &legacy) != nil || json.Unmarshal(legacy.Snapshot, &tables) != nil || tables[len(tables)-1].Name != "correction_evidence" || tables[len(tables)-2].Name != "finance_budgets" || tables[len(tables)-3].Name != "finance_expenses" {
			t.Fatal("archive tables")
		}
		for _, omit := range []int{1, 2, 3} {
			legacy.Snapshot, _ = json.Marshal(tables[:len(tables)-omit])
			legacy.Signature = archiveSignature(make([]byte, 32), legacy)
			old, _ := json.Marshal(legacy)
			call(env.wsA, "finance.basic", "preview", env.ownerToken, "", old, 200)
		}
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
		req, err := http.NewRequest("POST", env.srv.URL+"/workspaces/"+env.wsA+"/rental/contracts/"+draft+"/payments/"+paymentID+"/reversal-proposals/"+proposalID+"/approvals", strings.NewReader("{}"))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+env.ownerToken)
		req.Header.Set("Idempotency-Key", "cost-confirm")
		req.Header.Set("X-Approved-Balance", "-1000")
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != 201 {
			t.Fatal(resp.StatusCode)
		}
		check(month, "0", "-6000", "6000")
	})
}

func TestFinanceDeficit(t *testing.T) {
	env := setupPayments(t)
	seedPaymentChainOn(t, env, env.wsA, env.ownerToken, "CASH", "cash", "20000", 24)
	t.Cleanup(func() {
		if _, e := env.boot.Exec("DELETE FROM finance_expenses WHERE workspace_id=$1", env.wsA); e != nil {
			t.Error(e)
		}
	})
	path := "/workspaces/" + env.wsA + "/finance/"
	due := ""
	party := ""
	post := func(kind, amount, approval, target string, want int) string {
		t.Helper()
		key, _ := uuidNew()
		body := map[string]string{"due_date": due, "party": party, "kind": kind, "amount_minor": amount, "reason": "Test", "approved_balance": approval, "reverses_id": target}
		c, r := doDraftReq(t, env.srv, "POST", path+"expenses", env.ownerToken, []string{key}, body)
		if c != want {
			t.Fatal(kind, c, r)
		}
		id, _ := r["id"].(string)
		return id
	}
	check := func(cash, debt, receivable, net string) {
		t.Helper()
		month := time.Now().In(time.FixedZone("WIB", 7*3600)).Format("2006-01")
		c, r := doJSON(t, env.srv, "GET", path+"results?month="+month+"&page=1", env.ownerToken, nil)
		if c != 200 || r["cash_minor"] != cash || r["debt_minor"] != debt || r["receivable_minor"] != receivable || r["net_minor"] != net {
			t.Fatal(c, r)
		}
	}
	post("expense", "-100", "", "", 400)
	post("expense", "7000", "", "", 409)
	post("expense", "7000", "-1", "", 409)
	check("0", "0", "0", "0")
	post("expense", "7000", "-7000", "", 201)
	post("expense", "7000", "-7000", "", 409)
	check("-7000", "0", "0", "-7000")
	capital := post("capital", "8000", "", "", 201)
	party = "Tanpa nama (saldo lama)"
	post("borrow", "100", "", "", 400)
	party = ""
	post("borrow", "100", "", "", 400)
	post("lend", "100", "", "", 400)
	legacyKey, _ := uuidNew()
	if _, err := env.boot.Exec("INSERT INTO finance_expenses(workspace_id,recorded_by,request_key,kind,reason,amount_minor) SELECT workspace_id,recorded_by,$2,'borrow','Old',100 FROM finance_expenses WHERE workspace_id=$1 LIMIT 1", env.wsA, legacyKey); err != nil {
		t.Fatal(err)
	}
	if c, _ := doDraftReq(t, env.srv, "POST", path+"expenses", env.ownerToken, []string{legacyKey}, map[string]string{"kind": "borrow", "amount_minor": "100", "reason": "Old"}); c != 200 {
		t.Fatal(c)
	}
	post("repay", "100", "", "", 201)
	party = "A"
	today := time.Now().In(time.FixedZone("WIB", 7*3600))
	due = "2026-02-30"
	post("borrow", "3000", "", "", 400)
	due = today.AddDate(0, 0, -1).Format(time.DateOnly)
	loan := post("borrow", "3000", "", "", 201)
	due = ""
	party = "B"
	post("repay", "1", "", "", 409)
	post("borrow", "", "", loan, 409)
	party = "A"
	due = today.AddDate(0, 0, 7).Format(time.DateOnly)
	post("lend", "2000", "", "", 201)
	due = ""
	schedule := func() []any {
		t.Helper()
		c, r := doJSON(t, env.srv, "GET", path+"results?month="+today.Format("2006-01")+"&page=1", env.ownerToken, nil)
		if c != 200 {
			t.Fatal(c, r)
		}
		trend := r["trend"].([]any)
		if len(trend) != 6 || trend[5].(map[string]any)["change_minor"] != r["cash_minor"] {
			t.Fatal(trend, r)
		}
		return r["schedule"].([]any)
	}
	if rows := schedule(); len(rows) != 2 || rows[0].(map[string]any)["days_left"] != float64(-1) || rows[1].(map[string]any)["days_left"] != float64(7) {
		t.Fatal(rows)
	}
	t.Run("older undated principal is paid first", func(t *testing.T) {
		party = "C"
		undated := post("borrow", "500", "", "", 201)
		t.Run("033 snapshot preserves named party", func(t *testing.T) {
			tx, err := env.boot.Begin()
			if err != nil {
				t.Fatal(err)
			}
			defer tx.Rollback()
			sc, err := archiveColumns(t.Context(), tx, "finance_expenses")
			if err != nil {
				t.Fatal(err)
			}
			var raw json.RawMessage
			if err = tx.QueryRow(`SELECT to_jsonb(e)-'due_date'-'category' FROM finance_expenses e WHERE workspace_id=$1 AND id=$2`, env.wsA, undated).Scan(&raw); err != nil {
				t.Fatal(err)
			}
			blob, err := json.Marshal([]archiveTable{{Name: "finance_expenses", Schema: sc.beforeDue, Rows: []json.RawMessage{raw}}})
			if err != nil {
				t.Fatal(err)
			}
			report, err := archiveMerge(t.Context(), tx, env.wsA, []string{"finance_expenses"}, blob)
			if err != nil || report.Unchanged != 1 || !report.CanRestore {
				t.Fatal(report, err)
			}
		})
		due = today.Format(time.DateOnly)
		post("borrow", "700", "", "", 201)
		due = ""
		post("repay", "600", "", "", 201)
		if rows := schedule(); len(rows) != 3 || rows[1].(map[string]any)["remaining_minor"] != "600" || rows[1].(map[string]any)["days_left"] != float64(0) {
			t.Fatal(rows)
		}
		post("repay", "600", "", "", 201)
		if rows := schedule(); len(rows) != 2 {
			t.Fatal(rows)
		}
	})
	check("2000", "3000", "2000", "-7000")
	party = "B"
	post("collect", "1", "", "", 409)
	party = "A"
	post("collect", "2001", "", "", 409)
	post("repay", "3001", "", "", 409)
	post("collect", "1000", "", "", 201)
	post("repay", "3000", "", "", 201)
	if rows := schedule(); len(rows) != 1 || rows[0].(map[string]any)["remaining_minor"] != "1000" {
		t.Fatal(rows)
	}
	post("borrow", "", "", loan, 409)
	party = ""
	post("capital", "", "", capital, 409)
	post("capital", "", "-8000", capital, 201)
	check("-8000", "0", "1000", "-7000")
	t.Run("reject double repayment on restore", func(t *testing.T) {
		if os.Getenv("UMNIA_WORKSPACE_BACKUP_DATABASE_URL") == "" {
			t.Skip("archive QA database login required")
		}
		t.Setenv("UMNIA_WORKSPACE_BACKUP_KEY", "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=")
		call := archiveTestClient(t, env)
		post("capital", "10000", "", "", 201)
		// Another party has enough debt to mask an invalid merged repayment.
		party = "B"
		post("borrow", "4000", "", "", 201)
		snap := call(env.wsA, "finance.basic", "export", env.ownerToken, "", nil, 200)
		if _, err := env.boot.Exec("DELETE FROM finance_expenses WHERE workspace_id=$1 AND kind='repay' AND party='A'", env.wsA); err != nil {
			t.Fatal(err)
		}
		party = "A"
		post("repay", "3000", "", "", 201)
		var preview archiveReport
		if err := json.Unmarshal(call(env.wsA, "finance.basic", "preview", env.ownerToken, "", snap, 200), &preview); err != nil || preview.CanRestore || preview.Conflicts != 1 {
			t.Fatal(preview, err)
		}
		call(env.wsA, "finance.basic", "restore", env.ownerToken, preview.Plan, snap, 409)
		check("6000", "4000", "1000", "-7000")
	})
}
