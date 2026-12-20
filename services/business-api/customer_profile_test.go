package main

import (
	"testing"
	"time"
)

func TestCustomerProfile(t *testing.T) {
	env := setupCustody(t)
	ws, owner := env.wsA, env.ownerToken
	r := seedCustodyRefs(t, env, "PRO", "profile", time.Second, 7*time.Second, 23*time.Hour)
	cleanLateFeeFixture(t, env, ws, "rental_collections", "rental_payment_reversals", "rental_payment_reversal_proposals", "rental_payments", "rental_payment_proposals", "rental_damage_assessments")
	c, other := createCustomer(t, env.srv, ws, owner, map[string]string{"display_name": "Pelanggan Rental"})
	if c != 201 {
		t.Fatal(c, other)
	}
	read := func(token, id, section string, want int) map[string]any {
		t.Helper()
		c, v := doJSON(t, env.srv, "GET", "/workspaces/"+ws+"/customers/"+id+"/"+section, token, nil)
		if c != want {
			t.Fatal(section, want, c, v)
		}
		return v
	}
	profile := func() map[string]any { return read(owner, r.custID, "profile?page=1", 200)["data"].(map[string]any) }
	checkDue := func(want string) {
		t.Helper()
		v := profile()
		if v["summary"].(map[string]any)["due_minor"] != want {
			t.Fatal(v)
		}
	}
	read(env.otherToken, r.custID, "profile?page=1", 403)
	read(owner, r.custID, "profile?page=0", 400)
	read(owner, r.draftID, "profile?page=1", 404)
	if v := profile()["rows"].([]any)[0].(map[string]any); v["status"] != "priced" || v["paid_minor"] != nil {
		t.Fatal(v)
	}
	read(owner, r.custID, "payments?page=1", 403)
	activateFinance(t, env, ws, owner)
	read(env.cashToken, r.custID, "collections?page=1", 403)
	if v := read(env.cashToken, r.custID, "profile?page=1", 200); v["data"] != nil {
		t.Fatal(v)
	}
	checkDue("0")
	waitUntil(t, env.boot, r.starts)
	if c, v := handover(t, env.srv, ws, r.draftID, owner, "out", handoverBody(r.assetID, r.holdID)); c != 201 {
		t.Fatal(c, v)
	}
	checkDue("150000")
	for i := 0; i < 11; i++ {
		if c, v := doJSON(t, env.srv, "POST", "/workspaces/"+ws+"/rental/contracts/"+r.draftID+"/collections", owner, map[string]any{"revision": i, "note": "Internal QA", "follow_up": "2099-01-01", "promised_on": "", "outstanding_minor": "150000"}); c != 201 {
			t.Fatal(c, v)
		}
	}
	history := func(id, section string) map[string]any {
		return read(env.mgrToken, id, section, 200)["data"].(map[string]any)
	}
	if v := history(r.custID, "collections?page=1"); v["has_more"] != true || len(v["rows"].([]any)) != 10 {
		t.Fatal(v)
	}
	if v := history(r.custID, "collections?page=2"); v["has_more"] != false || len(v["rows"].([]any)) != 1 {
		t.Fatal(v)
	}
	c, p := proposePayment(t, env.srv, ws, r.draftID, env.mgrToken, "cash", map[string]string{"amount_minor": "120000", "currency": "IDR", "method": "cash"})
	if c != 201 {
		t.Fatal(c, p)
	}
	if v := profile()["rows"].([]any)[0].(map[string]any); v["pending"] != true || v["paid_minor"] != "0" || v["follow_up"] != "2099-01-01" {
		t.Fatal(v)
	}
	c, p = approvePayment(t, env.srv, ws, r.draftID, p["id"].(string), owner, "approve")
	if c != 201 {
		t.Fatal(c, p)
	}
	id := p["id"].(string)
	checkDue("30000")
	if c, v := returnCustodyOutcome(t, env.srv, ws, r.draftID, owner, "return", "damaged"); c != 200 {
		t.Fatal(c, v)
	}
	checkDue("30000")
	if c, v := doJSON(t, env.srv, "POST", "/workspaces/"+ws+"/rental/contracts/"+r.draftID+"/damage-assessment", env.mgrToken, map[string]any{"amount_minor": 5000, "reason": "QA"}); c != 200 {
		t.Fatal(c, v)
	}
	checkDue("35000")
	if v := profile()["rows"].([]any)[0].(map[string]any); v["damage_minor"] != "5000" || v["status"] != "damaged" {
		t.Fatal(v)
	}
	for _, section := range []string{"payments", "profile", "collections"} {
		if v := history(other["id"].(string), section+"?page=1"); len(v["rows"].([]any)) != 0 {
			t.Fatal(v)
		}
	}
	c, p = proposeReversal(t, env.srv, ws, r.draftID, id, owner, "reverse", map[string]string{"reason": "QA"})
	if c != 201 {
		t.Fatal(c, p)
	}
	if c, v := approveReversal(t, env.srv, ws, r.draftID, id, p["id"].(string), owner, "undo"); c != 201 {
		t.Fatal(c, v)
	}
	checkDue("155000")
	if v := history(r.custID, "payments?page=1")["rows"].([]any)[0].(map[string]any); v["reversed_at"] == nil || v["amount_minor"] != "120000" {
		t.Fatal(v)
	}
	revokeEntitlement(t, env.boot, ws, "rental.basic")
	if v := read(owner, r.custID, "profile?page=1", 200); v["data"] != nil || v["balance_minor"] != "0" {
		t.Fatal(v)
	}
	read(owner, r.custID, "payments?page=1", 403)
}
