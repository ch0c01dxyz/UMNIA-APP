package main

import (
	"strings"
	"testing"
	"time"
)

func TestRentalDocuments(t *testing.T) {
	env := setupCustody(t)
	ws, owner := env.wsA, env.ownerToken
	r := seedCustodyRefs(t, env, "DOC", "doc", time.Second, 7*time.Second, 23*time.Hour)
	path := "/workspaces/" + ws + "/rental/contracts/" + r.draftID + "/documents"
	get := func(token string, want int) map[string]any {
		t.Helper()
		c, v := doJSON(t, env.srv, "GET", path, token, nil)
		if c != want {
			t.Fatal(c, v)
		}
		return v
	}
	get(owner, 403)
	activateFinance(t, env, ws, owner)
	cleanLateFeeFixture(t, env, ws, "rental_payment_reversals", "rental_payment_reversal_proposals", "rental_payments", "rental_payment_proposals")
	get(env.otherToken, 403)
	c, p := proposePayment(t, env.srv, ws, r.draftID, env.mgrToken, "propose", map[string]string{"amount_minor": "150000", "tendered_minor": "175000", "currency": "IDR", "method": "transfer"})
	if c != 201 {
		t.Fatal(c, p)
	}
	if v := get(owner, 200); v["invoice"] != nil || len(v["receipts"].([]any)) != 0 {
		t.Fatal(v)
	}
	c, p = approvePayment(t, env.srv, ws, r.draftID, p["id"].(string), owner, "approve")
	if c != 201 {
		t.Fatal(c, p)
	}
	id := p["id"].(string)
	cleanLateFeeFixture(t, env, ws, "rental_document_profiles")
	profilePath := "/workspaces/" + ws + "/rental/document-profile"
	_, profile := doJSON(t, env.srv, "GET", profilePath, owner, nil)
	profile["note"] = "Dokumen QA"
	profile["bank"], profile["account"], profile["holder"] = "Bank QA", "001234", "QA"
	if status, v := doJSON(t, env.srv, "POST", profilePath, owner, profile); status != 200 {
		t.Fatal(status, v)
	}
	docs := get(env.mgrToken, 200)
	if d := docs["profile"].(map[string]any); d["account"] != nil || d["note"] != "Dokumen QA" || d["revision"] != nil || d["workspace_id"] != nil {
		t.Fatal(d)
	}
	receipt := docs["receipts"].([]any)[0].(map[string]any)
	if receipt["number"] != "KWT-"+strings.ToUpper(strings.ReplaceAll(id, "-", "")) || receipt["tendered_minor"] != "175000" || receipt["excess_action"] != "deposit" {
		t.Fatal(receipt)
	}
	waitUntil(t, env.boot, r.starts)
	if c, v := handover(t, env.srv, ws, r.draftID, owner, "out", handoverBody(r.assetID, r.holdID)); c != 201 {
		t.Fatal(c, v)
	}
	doc := get(owner, 200)
	if doc["profile"].(map[string]any)["bank"] != nil || doc["invoice"] == nil || doc["outstanding_minor"] != "0" || doc["paid_minor"] != "150000" || doc["serial"] == nil {
		t.Fatal(doc)
	}
	c, p = proposeReversal(t, env.srv, ws, r.draftID, id, owner, "reverse", map[string]string{"reason": "Correction"})
	if c != 201 {
		t.Fatal(c, p)
	}
	if c, v := approveReversal(t, env.srv, ws, r.draftID, id, p["id"].(string), owner, "undo"); c != 201 {
		t.Fatal(c, v)
	}
	if v := get(owner, 200); v["profile"].(map[string]any)["account"] != "001234" || v["invoice"] != doc["invoice"] || v["outstanding_minor"] != "150000" || len(v["receipts"].([]any)) != 0 {
		t.Fatal(v)
	}
	revokeEntitlement(t, env.boot, ws, "rental.basic")
	get(owner, 403)
}
