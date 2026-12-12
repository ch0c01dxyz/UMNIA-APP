package main

import "testing"

func TestOwnerSimulationSnapshot(t *testing.T) {
	env := setupPayments(t)
	seedPaymentChainOn(t, env, env.wsA, env.ownerToken, "SIM", "snap", "12000", 24)
	path := "/workspaces/" + env.wsA + "/simulation-snapshot/"
	for _, token := range []string{env.mgrToken, env.otherToken} {
		if code, out := doJSON(t, env.srv, "GET", path+"rental.basic", token, nil); code != 403 {
			t.Fatal(code, out)
		}
	}
	code, out := doJSON(t, env.srv, "GET", path+"rental.basic", env.ownerToken, nil)
	if code != 200 {
		t.Fatal(code, out)
	}
	rows := out["items"].([]any)
	if len(rows) != 1 {
		t.Fatal(rows)
	}
	row := rows[0].(map[string]any)
	if len(row) != 3 || row["label"] != "Sewa 1" || row["quantity"] != float64(1) || row["unitPrice"] != float64(12000) {
		t.Fatal(row)
	}
	if code, out = doJSON(t, env.srv, "GET", path+"finance.basic", env.ownerToken, nil); code != 200 {
		t.Fatal(code, out)
	}
	if code, out = doJSON(t, env.srv, "GET", path+"inventory.basic", env.ownerToken, nil); code != 403 {
		t.Fatal(code, out)
	}
}
