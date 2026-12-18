package main

import (
	"encoding/json"
	"os"
	"testing"
	"time"
)

func TestPhysicalRentalExchange(t *testing.T) {
	testExchange(t, false)
}
func TestPartialRentalExchange(t *testing.T) {
	testExchange(t, true)
}
func testExchange(t *testing.T, partial bool) {
	t.Helper()
	env := setupCustody(t)
	cleanLateFeeFixture(t, env, env.wsA, "rental_bill_credits")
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
	if partial {
		cleanLateFeeFixture(t, env, env.wsA, "rental_payments", "rental_payment_proposals")
		c, p := proposePayment(t, env.srv, env.wsA, r.draftID, env.ownerToken, "partial-exchange", map[string]any{"amount_minor": "120000", "currency": "IDR", "method": "cash"})
		if c != 201 {
			t.Fatal(c, p)
		}
		if c, p = approvePayment(t, env.srv, env.wsA, r.draftID, p["id"].(string), env.ownerToken, "partial-approve"); c != 201 {
			t.Fatal(c, p)
		}
		path := "/workspaces/" + env.wsA + "/rental/contracts/" + r.draftID + "/exchange"
		if c, v := doJSON(t, env.srv, "POST", path, env.ownerToken, map[string]string{"replacement_draft": low, "replacement_hold": h2, "deposit_minor": "50000"}); c != 409 {
			t.Fatal(c, v)
		}
		swap(r.draftID, low, h2, env.ownerToken, 200)
		swap(r.draftID, low, h2, env.ownerToken, 200)
		c, v := getPayments(t, env.srv, env.wsA, r.draftID, env.ownerToken)
		if c != 200 || v["paid_minor"] != "100000" || v["outstanding_minor"] != "0" || v["customer_deposit_balance_minor"] != "20000" {
			t.Fatal(c, v)
		}
		return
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
	check(r.draftID, r.assetID, "returned", "100000", "0")
	check(high, a1, "returned", "0", "0")
	check(low, a2, "out", "0", "0")
	t.Run("rental archive preserves later payment", func(t *testing.T) {
		if os.Getenv("UMNIA_WORKSPACE_BACKUP_DATABASE_URL") == "" {
			t.Skip("archive QA database login required")
		}
		t.Setenv("UMNIA_WORKSPACE_BACKUP_KEY", "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=")
		call := archiveTestClient(t, env)
		snap := call(env.wsA, "rental.basic", "export", env.ownerToken, "", nil, 200)
		if _, err := env.boot.Exec("DELETE FROM rental_exchanges WHERE workspace_id=$1 AND replacement_draft=$2", env.wsA, high); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			for _, table := range []string{"rental_payments", "rental_payment_proposals"} {
				if _, err := env.boot.Exec("DELETE FROM "+table+" WHERE workspace_id=$1", env.wsA); err != nil {
					t.Error(err)
				}
			}
		})
		code, p := proposePayment(t, env.srv, env.wsA, high, env.ownerToken, "archive-payment", map[string]any{"amount_minor": "10000", "currency": "IDR", "method": "cash"})
		if code != 201 {
			t.Fatal(code, p)
		}
		code, p = approvePayment(t, env.srv, env.wsA, high, p["id"].(string), env.ownerToken, "archive-approve")
		if code != 201 {
			t.Fatal(code, p)
		}
		var report archiveReport
		if err := json.Unmarshal(call(env.wsA, "rental.basic", "preview", env.ownerToken, "", snap, 200), &report); err != nil {
			t.Fatal(err)
		}
		if report.Conflicts != 1 || report.CanRestore {
			t.Fatal(report)
		}
		call(env.wsA, "rental.basic", "restore", env.ownerToken, report.Plan, snap, 409)
		code, actual := getPayments(t, env.srv, env.wsA, high, env.ownerToken)
		if code != 200 || actual["outstanding_minor"] != "140000" {
			t.Fatal(code, actual)
		}
	})

}
