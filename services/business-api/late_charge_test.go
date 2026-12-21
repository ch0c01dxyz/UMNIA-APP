package main

import (
	"os"
	"testing"
)

func TestFixedLateChargeOnPartialReturn(t *testing.T) {
	f := newComponentFixture(t)
	f.roster(0, []assetComponent{{"A", "Lampu", 20000}, {"B", "Kabel", 5000}}, 200)
	policy := map[string]any{"expected_revision": 0, "method": "fixed", "rate_value": 5000, "set_rule": "cost_share", "rounding_enabled": false, "courier_date_basis": "dispatched"}
	lateFeeRequest(t, f.env, f.env.wsA, f.env.ownerToken, "POST", policy, 200)
	f.handOut()
	policy["expected_revision"], policy["rate_value"] = 1, 10000
	lateFeeRequest(t, f.env, f.env.wsA, f.env.ownerToken, "POST", policy, 200)
	prev := f.previousCourierDay()
	// Position the isolated rental's agreed end date two Jakarta calendar days before receipt.
	if _, err := f.env.boot.Exec(`UPDATE rental_agreed_prices SET starts_at=($1::date-3)::timestamp AT TIME ZONE 'Asia/Jakarta', ends_at=($1::date-1)::timestamp AT TIME ZONE 'Asia/Jakarta' WHERE id=$2`, prev, f.factID); err != nil {
		t.Fatal(err)
	}
	check := func(want string) {
		t.Helper()
		code, h := getPayments(t, f.env.srv, f.env.wsA, f.draftID, f.env.ownerToken)
		if code != 200 || h["late_minor"] != want {
			t.Fatal(code, h, want)
		}
	}
	check("0")
	body := map[string]any{"method": "shipping", "item_codes": []string{"A"}, "courier_handover_date": prev}
	f.post("return-a", body, 200)
	check("5000")
	f.post("return-a", body, 200)
	check("5000")
	f.post("return-b", receiptBody("B"), 200)
	check("15000")
	t.Run("recover pinned late fees", func(t *testing.T) {
		checkComponentArchive(t, f, "15000")
	})
}

func TestWorkspaceArchiveComponentsWithoutFees(t *testing.T) {
	if os.Getenv("UMNIA_WORKSPACE_BACKUP_DATABASE_URL") == "" {
		t.Skip("archive QA database login required")
	}
	f := newComponentFixture(t)
	f.roster(0, []assetComponent{{"A", "Lampu", 20000}, {"B", "Kabel", 5000}}, 200)
	f.handOut()
	f.post("return-a", receiptBody("A"), 200)
	f.post("return-b", receiptBody("B"), 200)
	checkComponentArchive(t, f, "0")
}

func checkComponentArchive(t *testing.T, f componentFixture, late string) {
	t.Helper()
	if os.Getenv("UMNIA_WORKSPACE_BACKUP_DATABASE_URL") == "" {
		t.Skip("archive QA database login required")
	}
	t.Setenv("UMNIA_WORKSPACE_BACKUP_KEY", "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=")
	env := f.env
	ws, owner := env.wsA, env.ownerToken
	activateFinance(t, env, ws, owner)
	cleanLateFeeFixture(t, env, ws, "rental_payments", "rental_payment_proposals")
	call := archiveTestClient(t, env)
	rental := call(ws, "rental.basic", "export", owner, "", nil, 200)
	c, p := proposePayment(t, env.srv, ws, f.draftID, owner, "pay", map[string]string{"amount_minor": "1000", "currency": "IDR", "method": "transfer"})
	if c != 201 {
		t.Fatal(c, p)
	}
	if c, v := approvePayment(t, env.srv, ws, f.draftID, p["id"].(string), owner, "approve"); c != 201 {
		t.Fatal(c, v)
	}
	if late == "0" {
		// A signed snapshot can itself be missing an item. Repairing only A
		// must not leave a closed rental with B still unaccounted for.
		removeItem := func(code string) {
			t.Helper()
			if _, err := env.boot.Exec("DELETE FROM rental_component_receipt_items WHERE workspace_id=$1 AND rental_contract_id=$2 AND code=$3", ws, f.draftID, code); err != nil {
				t.Fatal(err)
			}
		}
		removeItem("B")
		partial := call(ws, "rental.basic", "export", owner, "", nil, 200)
		removeItem("A")
		bad := archiveTestPreview(t, env, "rental.basic", partial)
		if bad.CanRestore || bad.Conflicts != 1 || bad.Records[0].Table != "rental_component_receipt_items" {
			t.Fatal(bad)
		}
		call(ws, "rental.basic", "restore", owner, bad.Plan, partial, 409)
	}
	full := call(ws, "all.data", "export", owner, "", nil, 200)
	for _, table := range []string{"rental_component_receipt_items", "rental_component_receipts", "rental_custody_sets", "rental_fixed_fee_snapshots"} {
		if _, err := env.boot.Exec("DELETE FROM "+table+" WHERE workspace_id=$1 AND rental_contract_id=$2", ws, f.draftID); err != nil {
			t.Fatal(err)
		}
	}
	report := archiveTestPreview(t, env, "rental.basic", rental)
	if late == "0" {
		if !report.CanRestore || report.Missing != 5 {
			t.Fatal(report)
		}
		call(ws, "rental.basic", "restore", owner, report.Plan, rental, 200)
	} else {
		if report.CanRestore || report.Conflicts != 4 || report.Missing != 2 {
			t.Fatal(report)
		}
		call(ws, "rental.basic", "restore", owner, report.Plan, rental, 409)
		report = archiveTestPreview(t, env, "all.data", full)
		if !report.CanRestore || report.Missing != 6 {
			t.Fatal(report)
		}
		call(ws, "all.data", "restore", owner, report.Plan, full, 200)
	}
	if c, v := getPayments(t, env.srv, ws, f.draftID, owner); c != 200 || v["late_minor"] != late || v["paid_minor"] != "1000" {
		t.Fatal(c, v)
	}
}
