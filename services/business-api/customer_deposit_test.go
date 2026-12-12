package main

import (
	"slices"
	"testing"
)

func TestCustomerDepositAdjustments(t *testing.T) {
	env := setupPayments(t)
	draft, _, _ := seedPaymentChainOn(t, env, env.wsA, env.ownerToken, "BALANCE", "balance", "20000", 24)
	code, f := getAgreedPrice(t, env.srv, env.wsA, draft, env.ownerToken)
	if code != 200 {
		t.Fatal(code, f)
	}
	customer := f["customer_id"].(string)
	t.Cleanup(func() {
		if _, e := env.boot.Exec("DELETE FROM customer_deposit_adjustments WHERE workspace_id=$1", env.wsA); e != nil {
			t.Error(e)
		}
	})
	adjust := func(ws, token, key, direction, amount string) (int, map[string]any) {
		return doDraftReq(t, env.srv, "POST", "/workspaces/"+ws+"/customers/"+customer+"/deposit-adjustments", token, []string{key}, map[string]string{"direction": direction, "amount_minor": amount, "reason": "Kas uji"})
	}
	key, _ := uuidNew()
	if code, _ := adjust(env.wsA, env.mgrToken, key, "credit", "100"); code != 403 {
		t.Fatal(code)
	}
	if code, _ := adjust(env.wsB, env.ownerToken, key, "credit", "100"); code != 403 {
		t.Fatal(code)
	}
	if code, _ := adjust(env.wsA, env.ownerToken, key, "debit", "1"); code != 409 {
		t.Fatal(code)
	}
	check := func(want string) {
		t.Helper()
		code, b := listCustomers(t, env.srv, env.wsA, env.ownerToken, "?limit=1")
		if code != 200 || b["can_adjust_deposit"] != true || b["items"].([]any)[0].(map[string]any)["deposit_minor"] != want {
			t.Fatal(code, b)
		}
		code, h := getPayments(t, env.srv, env.wsA, draft, env.ownerToken)
		if code != 200 || h["customer_deposit_balance_minor"] != want {
			t.Fatal(code, h)
		}
	}
	check("0")
	code, p := proposePayment(t, env.srv, env.wsA, draft, env.mgrToken, "transfer", map[string]string{"amount_minor": "20000", "tendered_minor": "20100", "currency": "IDR", "method": "transfer"})
	if code != 201 {
		t.Fatal(code, p)
	}
	code, p = approvePayment(t, env.srv, env.wsA, draft, p["id"].(string), env.ownerToken, "confirm")
	if code != 201 {
		t.Fatal(code, p)
	}
	pid := p["id"].(string)
	check("100")
	code, b := adjust(env.wsA, env.ownerToken, key, "debit", "60")
	if code != 201 || b["balance_minor"] != "40" {
		t.Fatal(code, b)
	}
	check("40")
	if code, b = adjust(env.wsA, env.ownerToken, key, "debit", "60"); code != 200 || b["balance_minor"] != "40" {
		t.Fatal(code, b)
	}
	if code, _ := adjust(env.wsA, env.ownerToken, key, "credit", "60"); code != 409 {
		t.Fatal(code)
	}
	code, p = proposeReversal(t, env.srv, env.wsA, draft, pid, env.mgrToken, "reverse", map[string]any{"reason": "Correction"})
	if code != 201 {
		t.Fatal(code, p)
	}
	rid := p["id"].(string)
	if code, p = approveReversal(t, env.srv, env.wsA, draft, pid, rid, env.ownerToken, "confirm-reversal"); code != 409 {
		t.Fatal(code, p)
	}
	key, _ = uuidNew()
	if code, b = adjust(env.wsA, env.ownerToken, key, "credit", "100"); code != 201 {
		t.Fatal(code, b)
	}
	if code, p = approveReversal(t, env.srv, env.wsA, draft, pid, rid, env.ownerToken, "confirm-reversal"); code != 201 {
		t.Fatal(code, p)
	}
	check("40")
	results := make(chan int, 2)
	for i := 0; i < 2; i++ {
		go func() { k, _ := uuidNew(); c, _ := adjust(env.wsA, env.ownerToken, k, "debit", "30"); results <- c }()
	}
	codes := []int{<-results, <-results}
	slices.Sort(codes)
	if codes[0] != 201 || codes[1] != 409 {
		t.Fatal(codes)
	}
	check("10")
	var audits int
	if err := env.boot.QueryRow("SELECT count(*) FROM audit_events WHERE workspace_id=$1 AND action='customer_deposit_adjusted'", env.wsA).Scan(&audits); err != nil || audits != 3 {
		t.Fatal(audits, err)
	}
}
