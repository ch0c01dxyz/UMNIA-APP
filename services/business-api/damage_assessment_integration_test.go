package main

import (
	"strconv"
	"testing"
	"time"
)

func TestDamageAssessmentRentalBill(t *testing.T) {
	env := setupCustody(t)
	a := seedCustodyRefs(t, env, "DMG-BILL", "damagebill", 3*time.Second, 6*time.Second, 50*time.Hour)
	waitUntil(t, env.boot, a.starts)
	if code, out := handover(t, env.srv, env.wsA, a.draftID, env.ownerToken, "handover-damage", handoverBody(a.assetID, a.holdID)); code != 201 {
		t.Fatal(code, out)
	}
	path := "/workspaces/" + env.wsA + "/rental/contracts/" + a.draftID + "/damage-assessment"
	post := func(amount int, expect int) {
		t.Helper()
		code, out := doJSON(t, env.srv, "POST", path, env.mgrToken, map[string]any{"amount_minor": amount, "reason": "Layar pecah"})
		if code != expect {
			t.Fatal(code, out)
		}
	}
	post(5000, 403)
	if code, out := returnCustodyOutcome(t, env.srv, env.wsA, a.draftID, env.ownerToken, "returned-damage", "damaged"); code != 200 {
		t.Fatal(code, out)
	}
	t.Cleanup(func() {
		for _, table := range []string{"rental_payment_reversals", "rental_payment_reversal_proposals", "rental_payments", "rental_payment_proposals", "rental_damage_assessments"} {
			if _, err := env.boot.Exec("DELETE FROM "+table+" WHERE workspace_id=$1", env.wsA); err != nil {
				t.Error(err)
			}
		}
	})
	post(5000, 200)
	post(5000, 200)
	post(6000, 409)
	code, h := getPayments(t, env.srv, env.wsA, a.draftID, env.ownerToken)
	if code != 200 {
		t.Fatal(code, h)
	}
	base, err := strconv.ParseInt(h["total_minor"].(string), 10, 64)
	if err != nil || h["outstanding_minor"] != strconv.FormatInt(base+5000, 10) || h["damage_minor"] != "5000" {
		t.Fatal(h)
	}
	activateFinance(t, env, env.wsA, env.ownerToken)
	checkCash := func(want string) {
		t.Helper()
		finance := overview(t, env, env.ownerToken)["finance"].(map[string]any)
		if finance["cash"] != want {
			t.Fatalf("cash = %v, want %s", finance["cash"], want)
		}
	}
	checkCash("0")
	due := strconv.FormatInt(base+5000, 10)
	code, prop := proposePayment(t, env.srv, env.wsA, a.draftID, env.mgrToken, "assess-prop", map[string]any{"amount_minor": due, "currency": "IDR", "method": "cash"})
	if code != 201 {
		t.Fatal(code, prop)
	}
	code, paid := approvePayment(t, env.srv, env.wsA, a.draftID, prop["id"].(string), env.ownerToken, "assess-pay")
	if code != 201 {
		t.Fatal(code, paid)
	}
	code, report := getFinanceSummary(t, env.srv, env.wsA, env.ownerToken)
	if code != 200 {
		t.Fatal(code, report)
	}
	assertSummaryCurrency(t, report, "IDR", due, due, "0", 1, 0, 0, 0)
	checkCash(due)

	// Reversing a mistaken payment reopens the full bill, including damage.
	payment := paid["id"].(string)
	code, rev := proposeReversal(t, env.srv, env.wsA, a.draftID, payment, env.mgrToken, "assess-reverse", map[string]any{"reason": "Incorrect payment"})
	if code != 201 {
		t.Fatal(code, rev)
	}
	checkCash(due)
	if code, out := approveReversal(t, env.srv, env.wsA, a.draftID, payment, rev["id"].(string), env.ownerToken, "assess-reverse-ok"); code != 201 {
		t.Fatal(code, out)
	}
	checkCash("0")
	code, report = getFinanceSummary(t, env.srv, env.wsA, env.ownerToken)
	if code != 200 {
		t.Fatal(code, report)
	}
	assertSummaryCurrency(t, report, "IDR", due, "0", due, 1, 1, 0, 0)
}
