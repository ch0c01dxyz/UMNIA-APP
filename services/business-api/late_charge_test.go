package main

import "testing"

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
}
