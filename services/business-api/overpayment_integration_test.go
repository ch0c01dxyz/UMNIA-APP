package main

import (
	"testing"
)

func TestRentalOverpaymentAllocation(t *testing.T) {
	env := setupPayments(t)
	draft, _, _ := seedPaymentChainOn(t, env, env.wsA, env.ownerToken, "OVERPAY", "overpay", "20000", 24)
	code, fact := getAgreedPrice(t, env.srv, env.wsA, draft, env.ownerToken)
	if code != 200 {
		t.Fatal(code, fact)
	}
	newDraft := func(customer, key string) string {
		t.Helper()
		code, d := createDraft(t, env.srv, env.wsA, env.ownerToken, key+"-draft", draftBody(customer, fact["catalog_item_id"].(string), fact["starts_at"].(string), fact["ends_at"].(string)))
		if code != 201 {
			t.Fatal(code, d)
		}
		id := d["id"].(string)
		code, accepted := acceptPrice(t, env.srv, env.wsA, id, env.ownerToken, key+"-accept", acceptBody(fact["price_version_id"].(string), "20000"))
		if code != 201 {
			t.Fatal(code, accepted)
		}
		return id
	}
	same := newDraft(fact["customer_id"].(string), "repeat")
	code, customer := createCustomer(t, env.srv, env.wsA, env.ownerToken, map[string]string{"display_name": "Other"})
	if code != 201 {
		t.Fatal(code, customer)
	}
	other := newDraft(customer["id"].(string), "other")
	check := func(id, paid, deposit string) {
		t.Helper()
		code, history := getPayments(t, env.srv, env.wsA, id, env.ownerToken)
		if code != 200 || history["paid_minor"] != paid || history["customer_deposit_balance_minor"] != deposit {
			t.Fatal(code, history)
		}
	}
	propose := func(id, key string, b map[string]any, want int) map[string]any {
		t.Helper()
		code, p := proposePayment(t, env.srv, env.wsA, id, env.mgrToken, key, b)
		if code != want {
			t.Fatalf("propose %s: %d %v, want %d", key, code, p, want)
		}
		return p
	}
	approve := func(id, proposal, key string, want int) map[string]any {
		t.Helper()
		code, p := approvePayment(t, env.srv, env.wsA, id, proposal, env.ownerToken, key)
		if code != want {
			t.Fatalf("approve %s: %d %v, want %d", key, code, p, want)
		}
		return p
	}

	// Three IDR 20,000 bills. Neither change nor customer deposits settle another bill.
	checkSummary := func(paid, outstanding string, posted, reversed, pending, pendingReversals int) {
		t.Helper()
		code, report := getFinanceSummary(t, env.srv, env.wsA, env.ownerToken)
		if code != 200 {
			t.Fatal(code, report)
		}
		assertSummaryCurrency(t, report, "IDR", "60000", paid, outstanding, posted, reversed, pending, pendingReversals)
	}

	body := map[string]any{"amount_minor": "20000", "tendered_minor": "40000", "currency": "IDR", "method": "cash"}
	propose(draft, "missing-choice", body, 400)
	body["excess_action"] = "change"
	change := propose(draft, "change", body, 201)
	body["excess_action"] = "deposit"
	propose(draft, "change", body, 409)
	cashDeposit := propose(same, "cash-deposit", body, 201)
	body["method"] = "transfer"
	body["excess_action"] = "change"
	propose(other, "transfer-change", body, 400)
	delete(body, "excess_action")
	transfer := propose(same, "transfer", body, 201)
	if transfer["excess_action"] != "deposit" || transfer["tendered_minor"] != "40000" {
		t.Fatal(transfer)
	}
	check(same, "0", "0")
	checkSummary("0", "60000", 0, 0, 3, 0)
	pay := approve(draft, change["id"].(string), "post-change", 201)
	if pay["excess_action"] != "change" || pay["amount_minor"] != "20000" || pay["tendered_minor"] != "40000" {
		t.Fatal(pay)
	}
	check(draft, "20000", "0")
	checkSummary("20000", "40000", 1, 0, 2, 0)

	pay = approve(same, transfer["id"].(string), "post-transfer", 201)
	approve(same, transfer["id"].(string), "post-transfer", 200)
	propose(same, "transfer", body, 200)
	propose(same, "already-paid", body, 409)
	approve(same, cashDeposit["id"].(string), "stale", 409)
	check(same, "20000", "20000")
	check(draft, "20000", "20000")
	check(other, "0", "0")
	checkSummary("40000", "20000", 2, 0, 1, 0)

	payment := pay["id"].(string)
	code, rev := proposeReversal(t, env.srv, env.wsA, same, payment, env.mgrToken, "reverse", map[string]any{"reason": "Received in error"})
	if code != 201 {
		t.Fatal(code, rev)
	}
	check(same, "20000", "20000")
	checkSummary("40000", "20000", 2, 0, 1, 1)
	code, rev = approveReversal(t, env.srv, env.wsA, same, payment, rev["id"].(string), env.ownerToken, "reverse-confirm")
	if code != 201 {
		t.Fatal(code, rev)
	}
	check(draft, "20000", "0")
	check(same, "0", "0")
	checkSummary("20000", "40000", 2, 1, 1, 0)
	approve(same, cashDeposit["id"].(string), "post-cash-deposit", 201)
	check(same, "20000", "20000")
	checkSummary("40000", "20000", 3, 1, 0, 0)
}
