package main

import (
	"testing"
	"time"
)

func TestFinanceIncidents(t *testing.T) {
	f := newComponentFixture(t)
	env := f.env
	activateFinance(t, env, env.wsA, env.ownerToken)
	cleanLateFeeFixture(t, env, env.wsA, "rental_damage_assessments")
	f.roster(0, []assetComponent{{"A", "Lamp", 20000}, {"B", "Cable", 5000}, {"C", "Case", 0}}, 200)
	f.handOut()
	f.roster(1, []assetComponent{}, 200)
	month := dbCutoff(t, env.boot).In(time.FixedZone("WIB", 7*3600)).Format("2006-01")
	path := "/workspaces/" + env.wsA + "/finance/results?month=" + month + "&page=1"
	get := func() map[string]any {
		t.Helper()
		c, r := doJSON(t, env.srv, "GET", path, env.ownerToken, nil)
		if c != 200 || r["net_minor"] != "0" || r["cash_minor"] != "0" {
			t.Fatal(c, r)
		}
		return r
	}
	for _, token := range []string{env.mgrToken, env.otherToken} {
		if c, _ := doJSON(t, env.srv, "GET", path, token, nil); c != 403 {
			t.Fatal(c)
		}
	}
	body := map[string]any{"item_codes": []string{"A", "C"}, "method": "pickup", "outcome": "damaged"}
	f.post("damage", body, 200)
	f.post("damage", body, 200)
	if m := get()["incidents"].(map[string]any); m["damaged"] != float64(2) || m["lost"] != float64(0) || m["damaged_cost_minor"] != "20000" || m["unknown"] != float64(1) {
		t.Fatal(m)
	}
	f.post("loss", map[string]any{"item_codes": []string{"B"}, "outcome": "lost"}, 200)
	if c, v := doJSON(t, env.srv, "POST", "/workspaces/"+env.wsA+"/rental/contracts/"+f.draftID+"/damage-assessment", env.mgrToken, map[string]any{"amount_minor": 7000, "reason": "Broken lens"}); c != 200 {
		t.Fatal(c, v)
	}
	if m := get()["incidents"].(map[string]any); m["damaged"] != float64(2) || m["lost"] != float64(1) || m["lost_cost_minor"] != "5000" || m["damage_billed_minor"] != "7000" {
		t.Fatal(m)
	}
	// A later inspection must not erase the incident or introduce a payment.
	cleanLateFeeFixture(t, env, env.wsA, "asset_recoveries")
	f.call("/workspaces/"+env.wsA+"/assets/"+f.assetID+"/recoveries", "POST", env.ownerToken, "", map[string]string{"rental_contract_id": f.draftID, "note": "Inspected"}, 200)
	if m := get()["incidents"].(map[string]any); m["lost"] != float64(1) || m["damaged"] != float64(2) {
		t.Fatal(m)
	}
	revokeEntitlement(t, env.boot, env.wsA, "rental.basic")
	if m := get()["incidents"]; m != nil {
		t.Fatal(m)
	}
}
