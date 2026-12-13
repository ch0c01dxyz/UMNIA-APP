package main

import (
	"testing"
	"time"
)

func TestPhysicalRentalExchange(t *testing.T) {
	env := setupCustody(t)
	t.Cleanup(func() {
		if _, err := env.boot.Exec("DELETE FROM rental_exchanges WHERE workspace_id=$1", env.wsA); err != nil {
			t.Error(err)
		}
	})
	r := seedCustodyRefs(t, env, "EX-1", "exchange-original", time.Second, 12*time.Second, 23*time.Hour)
	activateFinance(t, env, env.wsA, env.ownerToken)
	prepare := func(key, price string) (string, string, string) {
		code, item := createCatalogItem(t, env.srv, env.wsA, env.ownerToken, map[string]string{"sku": key, "name": key, "unit": "pcs"})
		if code != 201 {
			t.Fatal(code, item)
		}
		id := item["id"].(string)
		version := seedPrice(t, env, id, key+"-price", dbCutoff(t, env.boot).Add(time.Second), r.ends.Add(time.Hour), price, "IDR")
		code, d := createDraft(t, env.srv, env.wsA, env.ownerToken, key+"-draft", draftBody(r.custID, id, r.starts.UTC().Format(time.RFC3339Nano), r.ends.UTC().Format(time.RFC3339Nano)))
		if code != 201 {
			t.Fatal(code, d)
		}
		draft := d["id"].(string)
		code, d = acceptPrice(t, env.srv, env.wsA, draft, env.ownerToken, key+"-accept", acceptBody(version, price))
		if code != 201 {
			t.Fatal(code, d)
		}
		asset := seedAsset(t, env, id, key+"-unit")
		hold, _ := seedHold(t, env, draft, asset, key+"-hold")
		return draft, hold, asset
	}
	high, h1, a1 := prepare("EX-2", "200000")
	low, h2, a2 := prepare("EX-3", "100000")
	waitUntil(t, env.boot, r.starts)
	code, v := handover(t, env.srv, env.wsA, r.draftID, env.ownerToken, "hand-original", handoverBody(r.assetID, r.holdID))
	if code != 201 {
		t.Fatal(code, v)
	}
	swap := func(src, target, hold, token string, want int) {
		code, v := doJSON(t, env.srv, "POST", "/workspaces/"+env.wsA+"/rental/contracts/"+src+"/exchange", token, map[string]string{"replacement_draft": target, "replacement_hold": hold})
		if code != want {
			t.Fatal(code, v, want)
		}
	}
	swap(r.draftID, high, h1, env.mgrToken, 403)
	swap(r.draftID, high, h2, env.ownerToken, 409)
	swap(r.draftID, high, h1, env.ownerToken, 200)
	swap(r.draftID, high, h1, env.ownerToken, 200)
	swap(high, low, h2, env.ownerToken, 200)
	check := func(draft, asset, status, due, deposit string) {
		code, v := getCustody(t, env.srv, env.wsA, draft, env.ownerToken)
		if code != 200 || v["asset_id"] != asset || v["status"] != status {
			t.Fatal(code, v)
		}
		code, v = getPayments(t, env.srv, env.wsA, draft, env.ownerToken)
		if code != 200 || v["outstanding_minor"] != due || v["customer_deposit_balance_minor"] != deposit {
			t.Fatal(code, v)
		}
	}
	check(r.draftID, r.assetID, "returned", "150000", "100000")
	check(high, a1, "returned", "50000", "100000")
	check(low, a2, "out", "0", "100000")
}
