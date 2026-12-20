package main

import (
	"encoding/json"
	"testing"
	"time"
)

func TestRentalReceivables(t *testing.T) {
	env := setupCustody(t)
	ws, owner := env.wsA, env.ownerToken
	r := seedCustodyRefs(t, env, "DUE", "due", time.Second, 6*time.Second, 15*time.Second)
	base := "/workspaces/" + ws + "/finance/receivables"
	read := func(token, query string, want int) map[string]any {
		t.Helper()
		c, v := doJSON(t, env.srv, "GET", base+query, token, nil)
		if c != want {
			t.Fatal(c, v)
		}
		return v
	}
	report := func() map[string]any { return read(owner, "?page=1", 200) }
	read(owner, "?page=1", 403)
	activateFinance(t, env, ws, owner)
	read(env.otherToken, "?page=1", 403)
	read(env.mgrToken, "/export?page=1", 403)
	read(owner, "?page=0", 400)
	read(owner, "/export?page=2", 400)
	if v := report(); v["count"] != float64(0) {
		t.Fatal(v)
	}
	cleanLateFeeFixture(t, env, ws, "rental_payments", "rental_payment_proposals")
	waitUntil(t, env.boot, r.starts)
	if c, v := handover(t, env.srv, ws, r.draftID, owner, "out", handoverBody(r.assetID, r.holdID)); c != 201 {
		t.Fatal(c, v)
	}
	checkInvoice := func(pending bool, balance string) {
		t.Helper()
		for _, token := range []string{owner, env.mgrToken} {
			c, v := doJSON(t, env.srv, "GET", "/workspaces/"+ws+"/rental/contracts/"+r.draftID+"/documents", token, nil)
			if c != 200 || v["payment_pending"] != pending || v["outstanding_minor"] != balance || v["invoice"] == nil {
				t.Fatal(c, v)
			}
		}
	}
	checkInvoice(false, "150000")
	if v := report(); v["outstanding_minor"] != "150000" || v["upcoming_count"] != float64(1) {
		t.Fatal(v)
	}
	if c, v := proposePayment(t, env.srv, ws, r.draftID, env.mgrToken, "stale", map[string]string{"method": "cash", "currency": "IDR", "amount_minor": "150000"}); c != 201 {
		t.Fatal(c, v)
	}
	c, p := proposePayment(t, env.srv, ws, r.draftID, env.mgrToken, "partial", map[string]string{"method": "cash", "currency": "IDR", "amount_minor": "120000"})
	if c != 201 {
		t.Fatal(c, p)
	}
	if v := report(); v["outstanding_minor"] != "150000" || v["rows"].([]any)[0].(map[string]any)["pending"] != true {
		t.Fatal(v)
	}
	checkInvoice(true, "150000")
	if v := overview(t, env, owner)["pending"].(map[string]any); v["rent_id"] != nil {
		t.Fatal(v)
	}
	if c, v := approvePayment(t, env.srv, ws, r.draftID, p["id"].(string), owner, "partial-ok"); c != 201 {
		t.Fatal(c, v)
	}
	if c, v := returnCustody(t, env.srv, ws, r.draftID, owner, "return"); c != 200 {
		t.Fatal(c, v)
	}
	if v := report(); v["matured_minor"] != "0" || v["outstanding_minor"] != "30000" || v["partial_count"] != float64(1) {
		t.Fatal(v)
	}
	checkInvoice(false, "30000") // The previous full-price proposal is now too large.
	waitUntil(t, env.boot, r.ends)
	tx, err := beginTenantSnapshot(t.Context(), env.db, env.ownerID, ws)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := chatReceivableSummary(t.Context(), tx, ws)
	tx.Rollback()
	var summary map[string]any
	if err != nil || json.Unmarshal(raw, &summary) != nil || summary["jatuh_tempo_IDR"] != "30000" || summary["menunggu_persetujuan"] != float64(0) || summary["jatuh_tempo_tanpa_usulan_IDR"] != "30000" {
		t.Fatal(err, summary)
	}
	v := read(owner, "/export?page=1", 200)
	if v["rows"].([]any)[0].(map[string]any)["pending"] != false || v["matured_minor"] != "30000" || v["rows"].([]any)[0].(map[string]any)["paid_minor"] != "120000" {
		t.Fatal(v)
	}
	if v := overview(t, env, owner)["pending"].(map[string]any); v["count"] != float64(0) || v["rent_due"] != float64(1) || v["rent_id"] != r.draftID {
		t.Fatal(v)
	}
	c, p = proposePayment(t, env.srv, ws, r.draftID, owner, "balance", map[string]string{"method": "transfer", "currency": "IDR", "amount_minor": "30000"})
	if c != 201 {
		t.Fatal(c, p)
	}
	checkInvoice(true, "30000")
	if c, v := approvePayment(t, env.srv, ws, r.draftID, p["id"].(string), owner, "balance-ok"); c != 201 {
		t.Fatal(c, v)
	}
	checkInvoice(false, "0")
	if v := report(); v["count"] != float64(0) || v["outstanding_minor"] != "0" {
		t.Fatal(v)
	}
	revokeEntitlement(t, env.boot, ws, "rental.basic")
	read(owner, "?page=1", 403)
}
