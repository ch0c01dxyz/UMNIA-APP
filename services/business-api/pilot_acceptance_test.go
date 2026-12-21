package main

import (
	"os"
	"testing"
	"time"
)

func setupPilotDamage(t *testing.T) (*activationEnv, custodyRefs) {
	t.Helper()
	env := setupCustody(t)
	ws, owner, manager := env.wsA, env.ownerToken, env.mgrToken
	r := seedCustodyRefs(t, env, "PILOT", "pilot", time.Second, 6*time.Second, 23*time.Hour)
	activateFinance(t, env, ws, owner)
	cleanLateFeeFixture(t, env, ws, "rental_payment_reversals", "rental_payment_reversal_proposals", "rental_payments", "rental_payment_proposals", "rental_damage_assessments")
	draft := r.draftID
	base := "/workspaces/" + ws
	contract := base + "/rental/contracts/" + draft
	waitUntil(t, env.boot, r.starts)
	if c, v := handover(t, env.srv, ws, draft, manager, "start", handoverBody(r.assetID, r.holdID)); c != 201 {
		t.Fatal(c, v)
	}
	if c, v := returnCustodyOutcome(t, env.srv, ws, draft, manager, "return", "damaged"); c != 200 {
		t.Fatal(c, v)
	}
	if c, v := doJSON(t, env.srv, "POST", contract+"/damage-assessment", manager, map[string]any{"amount_minor": 5000, "reason": "Layar retak"}); c != 200 {
		t.Fatal(c, v)
	}
	return env, r
}

func TestPilotRolesAndSettlement(t *testing.T) {
	env, r := setupPilotDamage(t)
	ws, owner, manager, cashier := env.wsA, env.ownerToken, env.mgrToken, env.cashToken
	draft := r.draftID
	base := "/workspaces/" + ws
	contract := base + "/rental/contracts/" + draft
	pay := map[string]string{"amount_minor": "155000", "tendered_minor": "175000", "method": "transfer", "currency": "IDR"}
	if c, _ := proposePayment(t, env.srv, ws, draft, cashier, "denied", pay); c != 403 {
		t.Fatal("cashier write", c)
	}
	c, p := proposePayment(t, env.srv, ws, draft, manager, "pay", pay)
	if c != 201 {
		t.Fatal(c, p)
	}
	prop := p["id"].(string)
	if c, v := approvePayment(t, env.srv, ws, draft, prop, manager, "self"); c != 403 {
		t.Fatal("manager approval", c, v)
	}
	check := func(t *testing.T, paid, due, dep string, n int) {
		t.Helper()
		if c, v := getPayments(t, env.srv, ws, draft, cashier); c != 200 || v["outstanding_minor"] != due || v["damage_minor"] != "5000" {
			t.Fatal("cashier history", c, v)
		}
		if c, v := doJSON(t, env.srv, "GET", contract+"/documents", owner, nil); c != 200 || v["invoice"] == nil || v["total_minor"] != "155000" || v["paid_minor"] != paid || v["outstanding_minor"] != due || len(v["receipts"].([]any)) != n {
			t.Fatal("invoice", c, v)
		}
		if c, v := doJSON(t, env.srv, "GET", base+"/finance/receivables?page=1", owner, nil); c != 200 || v["outstanding_minor"] != due {
			t.Fatal("due", c, v)
		}
		month := dbCutoff(t, env.boot).UTC().Add(7 * time.Hour).Format("2006-01")
		if c, v := doJSON(t, env.srv, "GET", base+"/finance/deposits?month="+month+"&page=1", owner, nil); c != 200 || v["closing_minor"] != dep || v["issues"] != float64(0) {
			t.Fatal("deposit", c, v)
		}
		if cash := overview(t, env, owner)["finance"].(map[string]any)["cash"]; cash != paid {
			t.Fatal("cash", cash)
		}
	}
	check(t, "0", "155000", "0", 0)
	c, v := approvePayment(t, env.srv, ws, draft, prop, owner, "approved")
	if c != 201 {
		t.Fatal(c, v)
	}
	id := v["id"].(string)
	check(t, "155000", "0", "20000", 1)
	var before []byte
	if os.Getenv("UMNIA_WORKSPACE_BACKUP_DATABASE_URL") != "" {
		t.Setenv("UMNIA_WORKSPACE_BACKUP_KEY", "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=")
		before = archiveTestClient(t, env)(ws, "all.data", "export", owner, "", nil, 200)
	}
	c, v = proposeReversal(t, env.srv, ws, draft, id, manager, "reverse", map[string]string{"reason": "Salah transfer"})
	if c != 201 {
		t.Fatal(c, v)
	}
	if c, v := approveReversal(t, env.srv, ws, draft, id, v["id"].(string), owner, "approve-reverse"); c != 201 {
		t.Fatal(c, v)
	}
	check(t, "0", "155000", "0", 0)
	pay["tendered_minor"] = "155000"
	c, p = proposePayment(t, env.srv, ws, draft, owner, "settle", pay)
	if c != 201 {
		t.Fatal(c, p)
	}
	if c, v := approvePayment(t, env.srv, ws, draft, p["id"].(string), owner, "settled"); c != 201 {
		t.Fatal(c, v)
	}
	check(t, "155000", "0", "0", 1)

	t.Run("checkpoint preserves corrections and independent payments", func(t *testing.T) {
		if before == nil {
			t.Skip("archive QA database login required")
		}
		call := archiveTestClient(t, env)
		// Reopening a pre-correction checkpoint must never undo a reversal.
		old := archiveTestPreview(t, env, "all.data", before)
		if !old.CanRestore || old.Missing != 0 {
			t.Fatal(old)
		}
		call(ws, "all.data", "restore", owner, old.Plan, before, 200)
		check(t, "155000", "0", "0", 1)
		corrected := call(ws, "all.data", "export", owner, "", nil, 200)
		later, _, _ := seedPaymentChainOn(t, env, ws, owner, "LATER", "later", "20000", 24)
		c, next := proposePayment(t, env.srv, ws, later, owner, "next", map[string]string{"amount_minor": "20000", "tendered_minor": "30000", "method": "transfer", "currency": "IDR"})
		if c != 201 {
			t.Fatal(c, next)
		}
		if c, v := approvePayment(t, env.srv, ws, later, next["id"].(string), owner, "next-approved"); c != 201 {
			t.Fatal(c, v)
		}

		// Simulate loss of the assessment and correction in the isolated test DB.
		for _, table := range []string{"rental_damage_assessments", "rental_payment_reversals"} {
			res, err := env.boot.Exec("DELETE FROM "+table+" WHERE workspace_id=$1 AND rental_contract_id=$2", ws, draft)
			if err != nil {
				t.Fatal(err)
			}
			if n, err := res.RowsAffected(); err != nil || n != 1 {
				t.Fatal(table, n, err)
			}
		}
		report := archiveTestPreview(t, env, "all.data", corrected)
		if !report.CanRestore || report.Missing != 2 {
			t.Fatal(report)
		}
		call(ws, "all.data", "restore", manager, report.Plan, corrected, 403)
		call(ws, "all.data", "restore", cashier, report.Plan, corrected, 403)
		if countRows(t, env.boot, "rental_payment_reversals", ws) != 0 || countRows(t, env.boot, "rental_damage_assessments", ws) != 0 {
			t.Fatal("preview or unauthorized restore wrote data")
		}
		call(ws, "all.data", "restore", owner, report.Plan, corrected, 200)
		call(ws, "all.data", "restore", owner, report.Plan, corrected, 409)
		replay := archiveTestPreview(t, env, "all.data", corrected)
		if !replay.CanRestore || replay.Missing != 0 {
			t.Fatal(replay)
		}
		call(ws, "all.data", "restore", owner, replay.Plan, corrected, 200)
		if countBusinessAudits(t, env.boot, ws, "workspace_backup_restored") != 1 {
			t.Fatal("expected one committed repair")
		}

		if c, v := getPayments(t, env.srv, ws, later, owner); c != 200 || v["paid_minor"] != "20000" || v["customer_deposit_balance_minor"] != "10000" {
			t.Fatal(c, v)
		}
		if c, v := getPayments(t, env.srv, ws, draft, owner); c != 200 || v["paid_minor"] != "155000" || v["customer_deposit_balance_minor"] != "0" || v["damage_minor"] != "5000" {
			t.Fatal(c, v)
		}
		c, summary := getFinanceSummary(t, env.srv, ws, owner)
		if c != 200 {
			t.Fatal(c, summary)
		}
		assertSummaryCurrency(t, summary, "IDR", "175000", "175000", "0", 3, 1, 0, 0)
		if cash := overview(t, env, owner)["finance"].(map[string]any)["cash"]; cash != "175000" {
			t.Fatal("cash", cash)
		}
	})
}

func TestWorkspaceArchiveDamageAfterPayment(t *testing.T) {
	if os.Getenv("UMNIA_WORKSPACE_BACKUP_DATABASE_URL") == "" {
		t.Skip("archive QA database login required")
	}
	env, r := setupPilotDamage(t)
	t.Setenv("UMNIA_WORKSPACE_BACKUP_KEY", "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=")
	ws, owner := env.wsA, env.ownerToken
	call := archiveTestClient(t, env)
	snap := call(ws, "rental.basic", "export", owner, "", nil, 200)
	finance := call(ws, "finance.basic", "export", owner, "", nil, 200)
	all := call(ws, "all.data", "export", owner, "", nil, 200)
	if _, err := env.boot.Exec("DELETE FROM rental_damage_assessments WHERE workspace_id=$1 AND rental_contract_id=$2", ws, r.draftID); err != nil {
		t.Fatal(err)
	}
	initial := archiveTestPreview(t, env, "rental.basic", snap)
	if !initial.CanRestore || initial.Missing != 1 {
		t.Fatal(initial)
	}
	c, p := proposePayment(t, env.srv, ws, r.draftID, env.mgrToken, "transfer", map[string]string{"amount_minor": "150000", "tendered_minor": "170000", "currency": "IDR", "method": "transfer"})
	if c != 201 {
		t.Fatal(c, p)
	}
	if pending := archiveTestPreview(t, env, "rental.basic", snap); pending.CanRestore || pending.Conflicts != 1 {
		t.Fatal(pending)
	}
	if c, v := approvePayment(t, env.srv, ws, r.draftID, p["id"].(string), owner, "confirm"); c != 201 {
		t.Fatal(c, v)
	}
	call(ws, "rental.basic", "restore", owner, initial.Plan, snap, 409)
	for scope, data := range map[string][]byte{"finance.basic": finance, "all.data": all, "rental.basic": snap} {
		report := archiveTestPreview(t, env, scope, data)
		if report.CanRestore || report.Conflicts != 1 || report.Records[0].Table != "rental_damage_assessments" {
			t.Fatal(scope, report)
		}
		call(ws, scope, "restore", owner, report.Plan, data, 409)
	}
	if c, v := getPayments(t, env.srv, ws, r.draftID, owner); c != 200 || v["outstanding_minor"] != "0" || v["paid_minor"] != "150000" || v["customer_deposit_balance_minor"] != "20000" {
		t.Fatal(c, v)
	}
	if countBusinessAudits(t, env.boot, ws, "workspace_backup_restored") != 0 {
		t.Fatal("unexpected restore audit")
	}
}
