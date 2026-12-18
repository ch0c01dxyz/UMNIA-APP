package main

import (
	"testing"
	"time"
)

func overview(t *testing.T, env *activationEnv, token string) map[string]any {
	t.Helper()
	c, r := doJSON(t, env.srv, "GET", "/workspaces/"+env.wsA+"/overview", token, nil)
	if c != 200 || r["reported_at"] == nil {
		t.Fatal(c, r)
	}
	return r
}

func TestOverview(t *testing.T) {
	env := setupPayments(t)
	path := "/workspaces/" + env.wsA + "/overview"
	if r := overview(t, env, env.ownerToken); len(r) != 1 {
		t.Fatal(r)
	}
	if c, _ := doJSON(t, env.srv, "GET", path, env.otherToken, nil); c != 403 {
		t.Fatal(c)
	}
	if c, _ := doJSON(t, env.srv, "GET", path+"?id="+env.wsB, env.ownerToken, nil); c != 400 {
		t.Fatal(c)
	}
	draft, _, _ := seedPaymentChainOn(t, env, env.wsA, env.ownerToken, "OVERVIEW", "overview", "20000", 24)
	if r := overview(t, env, env.mgrToken); r["finance"] != nil || r["pending"] != nil || r["rental"] == nil {
		t.Fatal(r)
	}
	c, p := proposePayment(t, env.srv, env.wsA, draft, env.mgrToken, "overview-propose", map[string]any{"amount_minor": "20000", "currency": "IDR", "method": "cash"})
	if c != 201 {
		t.Fatal(c, p)
	}
	r := overview(t, env, env.ownerToken)
	if r["pending"].(map[string]any)["next_id"] != draft || r["finance"].(map[string]any)["income"] != "0" {
		t.Fatal(r)
	}
	if c, p = approvePayment(t, env.srv, env.wsA, draft, p["id"].(string), env.ownerToken, "overview-approve"); c != 201 {
		t.Fatal(c, p)
	}
	r = overview(t, env, env.ownerToken)
	if r["pending"].(map[string]any)["count"] != float64(0) || r["finance"].(map[string]any)["net"] != "20000" {
		t.Fatal(r)
	}
	payment := p["id"].(string)
	c, p = proposeReversal(t, env.srv, env.wsA, draft, payment, env.mgrToken, "overview-rev", map[string]any{"reason": "Salah catat"})
	if c != 201 {
		t.Fatal(c, p)
	}
	pending := overview(t, env, env.ownerToken)["pending"].(map[string]any)
	if pending["reversals"] != float64(1) || pending["reversal_id"] != draft {
		t.Fatal(pending)
	}
	if c, p = approveReversal(t, env.srv, env.wsA, draft, payment, p["id"].(string), env.ownerToken, "overview-rev-ok"); c != 201 {
		t.Fatal(c, p)
	}
	if r = overview(t, env, env.ownerToken); r["pending"].(map[string]any)["reversals"] != float64(0) {
		t.Fatal(r)
	}
	revokeEntitlement(t, env.boot, env.wsA, "finance.basic")
	if r = overview(t, env, env.ownerToken); r["pending"] != nil || r["finance"] != nil {
		t.Fatal(r)
	}
}
func TestOverviewRental(t *testing.T) {
	env := setupCustody(t)
	refs := seedCustodyRefs(t, env, "OVERVIEW", "over", 3*time.Second, 6*time.Second, 50*time.Hour)
	waitUntil(t, env.boot, refs.starts)
	if c, r := handover(t, env.srv, env.wsA, refs.draftID, env.ownerToken, "over-ho", handoverBody(refs.assetID, refs.holdID)); c != 201 {
		t.Fatal(c, r)
	}
	if r := overview(t, env, env.mgrToken)["rental"].(map[string]any); r["out"] != float64(1) || r["late"] != float64(0) {
		t.Fatal(r)
	}
}
