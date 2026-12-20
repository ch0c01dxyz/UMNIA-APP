package main

import (
	"testing"
	"time"
)

func TestPilotRolesAndSettlement(t *testing.T) {
	env := setupCustody(t)
	ws, owner, manager, cashier := env.wsA, env.ownerToken, env.mgrToken, env.cashToken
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
	check := func(paid, due, dep string, n int) {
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
	check("0", "155000", "0", 0)
	c, v := approvePayment(t, env.srv, ws, draft, prop, owner, "approved")
	if c != 201 {
		t.Fatal(c, v)
	}
	id := v["id"].(string)
	check("155000", "0", "20000", 1)
	c, v = proposeReversal(t, env.srv, ws, draft, id, manager, "reverse", map[string]string{"reason": "Salah transfer"})
	if c != 201 {
		t.Fatal(c, v)
	}
	if c, v := approveReversal(t, env.srv, ws, draft, id, v["id"].(string), owner, "approve-reverse"); c != 201 {
		t.Fatal(c, v)
	}
	check("0", "155000", "0", 0)
	pay["tendered_minor"] = "155000"
	c, p = proposePayment(t, env.srv, ws, draft, owner, "settle", pay)
	if c != 201 {
		t.Fatal(c, p)
	}
	if c, v := approvePayment(t, env.srv, ws, draft, p["id"].(string), owner, "settled"); c != 201 {
		t.Fatal(c, v)
	}
	check("155000", "0", "0", 1)
}
