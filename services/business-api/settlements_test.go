package main

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestAllocateReduction(t *testing.T) {
	for _, tc := range []struct{ paid, deposit int64 }{{0, 0}, {120000, 20000}, {150000, 50000}} {
		bills := []billPart{{paid: tc.paid, due: 150000 - tc.paid}}
		d, err := allocateReduction(bills, 50000)
		if err != nil || d != tc.deposit || bills[0].reduction != 50000 {
			t.Fatal(bills, d, err)
		}
	}
}
func TestLossSettlement(t *testing.T) {
	env := setupCustody(t)
	ws := env.wsA
	r := seedCustodyRefs(t, env, "LOST-F", "lost-fixture", time.Second, 5*time.Second, 23*time.Hour)
	activateFinance(t, env, ws, env.ownerToken)
	cleanLateFeeFixture(t, env, ws, "rental_bill_credits", "asset_recoveries", "rental_loss_decisions", "rental_loss_proposals", "rental_payments", "rental_payment_proposals")
	waitUntil(t, env.boot, r.starts)
	if c, v := handover(t, env.srv, ws, r.draftID, env.ownerToken, "out-loss", handoverBody(r.assetID, r.holdID)); c != 201 {
		t.Fatal(c, v)
	}
	if c, v := returnCustodyOutcome(t, env.srv, ws, r.draftID, env.ownerToken, "in-loss", "lost"); c != 200 {
		t.Fatal(c, v)
	}
	path := "/workspaces/" + ws + "/rental/contracts/" + r.draftID + "/loss-assessment"
	post := func(token string, body any, want int) map[string]any {
		t.Helper()
		c, v := doJSON(t, env.srv, "POST", path, token, body)
		if c != want {
			t.Fatal(c, v)
		}
		return v
	}
	check := func(due, paid, deposit string) {
		t.Helper()
		c, v := getPayments(t, env.srv, ws, r.draftID, env.ownerToken)
		if c != 200 || v["outstanding_minor"] != due || v["paid_minor"] != paid || v["customer_deposit_balance_minor"] != deposit {
			t.Fatal(c, v)
		}
	}
	post(env.mgrToken, map[string]any{"amount_minor": -1, "reason": "test"}, 400)
	request := map[string]any{"amount_minor": 50000, "reason": "Replacement"}
	v := post(env.mgrToken, request, 200)
	check("150000", "0", "0")
	if pending := overview(t, env, env.ownerToken)["pending"].(map[string]any); pending["loss_id"] != r.draftID || pending["losses"] != float64(1) {
		t.Fatal(pending)
	}
	decision := map[string]any{"proposal_id": v["proposal_id"], "approved": false}
	post(env.mgrToken, decision, 403)
	post(env.ownerToken, decision, 200)
	v = post(env.mgrToken, request, 200)
	decision["approved"] = true
	post(env.ownerToken, decision, 409)
	decision["proposal_id"] = v["proposal_id"]
	post(env.ownerToken, decision, 200)
	post(env.ownerToken, decision, 409)
	check("200000", "0", "0")
	if pending := overview(t, env, env.ownerToken)["pending"].(map[string]any); pending["losses"] != float64(0) {
		t.Fatal(pending)
	}
	c, p := proposePayment(t, env.srv, ws, r.draftID, env.ownerToken, "loss-payment", map[string]any{"amount_minor": "170000", "currency": "IDR", "method": "cash"})
	if c != 201 {
		t.Fatal(c, p)
	}
	if c, p = approvePayment(t, env.srv, ws, r.draftID, p["id"].(string), env.ownerToken, "loss-approve"); c != 201 {
		t.Fatal(c, p)
	}
	check("30000", "170000", "0")
	path = "/workspaces/" + ws + "/assets/" + r.assetID + "/recoveries"
	found := map[string]string{"rental_contract_id": r.draftID, "note": "Inspected"}
	cleanLateFeeFixture(t, env, ws, "finance_expenses")
	key, _ := uuidNew()
	if c, v := doDraftReq(t, env.srv, "POST", "/workspaces/"+ws+"/finance/expenses", env.ownerToken, []string{key}, map[string]string{"kind": "expense", "amount_minor": "160000", "reason": "Transport"}); c != 201 {
		t.Fatal(c, v)
	}
	if v := post(env.ownerToken, found, 409); v["projected_balance"] != "-10000" {
		t.Fatal(v)
	}
	check("30000", "170000", "0")
	req, err := http.NewRequest("POST", env.srv.URL+path, strings.NewReader(`{"rental_contract_id":"`+r.draftID+`","note":"Inspected"}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+env.ownerToken)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Approved-Balance", "-10000")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatal(resp.StatusCode)
	}
	post(env.ownerToken, found, 409)
	check("0", "150000", "20000")
}
