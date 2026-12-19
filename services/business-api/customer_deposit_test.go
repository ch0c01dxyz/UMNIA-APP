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

func TestCustomerDepositPayment(t *testing.T) {
	env := setupPayments(t)
	ws := env.wsA
	draft, _, _ := seedPaymentChainOn(t, env, ws, env.ownerToken, "DEP", "dep", "20000", 24)
	_, fact := getAgreedPrice(t, env.srv, ws, draft, env.ownerToken)
	customer := fact["customer_id"].(string)
	cleanLateFeeFixture(t, env, ws, "customer_deposit_adjustments")
	path := "/workspaces/" + ws + "/customers/" + customer + "/deposit-"
	history := func(balance string, offset, kind string, more bool) {
		t.Helper()
		c, v := doJSON(t, env.srv, "GET", path+"history?limit=1&offset="+offset, env.mgrToken, nil)
		if c != 200 || v["balance_minor"] != balance || v["has_more"] != more || v["items"].([]any)[0].(map[string]any)["kind"] != kind {
			t.Fatal(c, v)
		}
	}
	if c, _ := doJSON(t, env.srv, "GET", path+"history", env.otherToken, nil); c != 403 {
		t.Fatal(c)
	}
	key, _ := uuidNew()
	if c, v := doDraftReq(t, env.srv, "POST", path+"adjustments", env.ownerToken, []string{key}, map[string]string{"direction": "credit", "amount_minor": "15000", "reason": "Initial"}); c != 201 {
		t.Fatal(c, v)
	}
	propose := func(key, amount string, want int) string {
		t.Helper()
		c, p := proposePayment(t, env.srv, ws, draft, env.mgrToken, key, map[string]string{"amount_minor": amount, "currency": "IDR", "method": "deposit"})
		if c != want {
			t.Fatal(c, p)
		}
		id, _ := p["id"].(string)
		return id
	}
	propose("large", "15001", 409)
	if c, _ := proposePayment(t, env.srv, ws, draft, env.mgrToken, "extra", map[string]string{"amount_minor": "100", "tendered_minor": "200", "currency": "IDR", "method": "deposit", "excess_action": "deposit"}); c != 400 {
		t.Fatal(c)
	}
	a := propose("first", "10000", 201)
	b := propose("second", "10000", 201)
	history("15000", "0", "adjustment", false)
	if c, _ := approvePayment(t, env.srv, ws, draft, a, env.mgrToken, "mgr"); c != 403 {
		t.Fatal(c)
	}
	c, p := approvePayment(t, env.srv, ws, draft, a, env.ownerToken, "pay")
	if c != 201 {
		t.Fatal(c, p)
	}
	if c, v := approvePayment(t, env.srv, ws, draft, a, env.ownerToken, "pay"); c != 200 {
		t.Fatal(c, v)
	}
	if c, v := approvePayment(t, env.srv, ws, draft, b, env.ownerToken, "pay2"); c != 409 {
		t.Fatal(c, v)
	}
	history("5000", "0", "payment", true)
	history("5000", "1", "adjustment", false)
	if c, v := getPayments(t, env.srv, ws, draft, env.ownerToken); c != 200 || v["outstanding_minor"] != "10000" || v["customer_deposit_balance_minor"] != "5000" {
		t.Fatal(c, v)
	}
	pid := p["id"].(string)
	c, r := proposeReversal(t, env.srv, ws, draft, pid, env.mgrToken, "reverse", map[string]string{"reason": "Correction"})
	if c != 201 {
		t.Fatal(c, r)
	}
	if c, v := approveReversal(t, env.srv, ws, draft, pid, r["id"].(string), env.ownerToken, "undo"); c != 201 {
		t.Fatal(c, v)
	}
	history("15000", "0", "payment_reversed", true)
}

func TestCustomerDepositAcrossRentals(t *testing.T) {
	env := setupPayments(t)
	ws, owner := env.wsA, env.ownerToken
	first, _, _ := seedPaymentChainOn(t, env, ws, owner, "MULTI", "multi", "20000", 24)
	_, f := getAgreedPrice(t, env.srv, ws, first, owner)
	c, d := createDraft(t, env.srv, ws, owner, "second-draft", draftBody(f["customer_id"].(string), f["catalog_item_id"].(string), f["starts_at"].(string), f["ends_at"].(string)))
	if c != 201 {
		t.Fatal(c, d)
	}
	next := d["id"].(string)
	if c, v := acceptPrice(t, env.srv, ws, next, owner, "second-price", acceptBody(f["price_version_id"].(string), "20000")); c != 201 {
		t.Fatal(c, v)
	}
	pay := func(draft, key, method string) string {
		t.Helper()
		body := map[string]string{"method": method, "amount_minor": "20000", "currency": "IDR"}
		if method == "transfer" {
			body["tendered_minor"] = "40000"
		}
		c, p := proposePayment(t, env.srv, ws, draft, owner, key, body)
		if c != 201 {
			t.Fatal(c, p)
		}
		c, v := approvePayment(t, env.srv, ws, draft, p["id"].(string), owner, "approve-"+key)
		if c != 201 {
			t.Fatal(c, v)
		}
		return v["id"].(string)
	}
	reverse := func(draft, pid, key string, want int) {
		t.Helper()
		c, p := proposeReversal(t, env.srv, ws, draft, pid, owner, key, map[string]string{"reason": "Correction"})
		if c != 201 && c != 200 {
			t.Fatal(c, p)
		}
		if c, v := approveReversal(t, env.srv, ws, draft, pid, p["id"].(string), owner, "approve-"+key); c != want {
			t.Fatal(c, v)
		}
	}
	original := pay(first, "original", "transfer")
	redemption := pay(next, "redemption", "deposit")
	if m := overview(t, env, owner)["finance"].(map[string]any); m["income"] != "40000" || m["cash"] != "40000" {
		t.Fatal(m)
	}
	reverse(first, original, "cancel-source", 409)
	reverse(next, redemption, "cancel-spend", 201)
	reverse(first, original, "cancel-source", 201)
	if c, v := getPayments(t, env.srv, ws, next, owner); c != 200 || v["customer_deposit_balance_minor"] != "0" || v["outstanding_minor"] != "20000" {
		t.Fatal(c, v)
	}
}
