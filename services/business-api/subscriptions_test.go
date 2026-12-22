package main

import "testing"

func TestOwnerSubscriptionAccess(t *testing.T) {
	e := setupActivation(t, nil)
	path := "/workspaces/" + e.wsA + "/subscriptions"
	selection := map[string]string{"id": e.wsA, "channel": e.wsB}
	check := func(method, suffix, token string, body any, want int) {
		t.Helper()
		code, _ := doJSON(t, e.srv, method, path+suffix, token, body)
		if code != want {
			t.Fatalf("%s %s status %d want %d", method, suffix, code, want)
		}
	}
	check("GET", "", "", nil, 401)
	for _, token := range []string{e.cashToken, e.mgrToken, e.otherToken} {
		check("GET", "?page=1", token, nil, 403)
		check("POST", "/quote", token, selection, 403)
		check("POST", "/trial", token, map[string]string{"id": e.wsB}, 403)
		check("POST", "/cancel", token, map[string]string{"id": e.wsB}, 403)
		check("POST", "/checkout", token, map[string]string{"id": e.wsA, "channel": e.wsB, "amount": "0", "revision": "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "reference": "QA1"}, 403)
	}
	for _, suffix := range []string{"?page=0", "?page=1&page=1", "?page=1&subject=" + e.ownerID} {
		check("GET", suffix, e.ownerToken, nil, 400)
	}
	check("POST", "/checkout", e.ownerToken, selection, 400)
	check("POST", "/cancel", e.ownerToken, selection, 400)
	check("POST", "/trial", e.ownerToken, selection, 400)
	check("POST", "/trial", e.ownerToken, map[string]string{"id": e.wsB, "trial_days": "100"}, 400)
	selection["voucher"] = "SAVE"
	selection["discount"] = e.wsA
	check("POST", "/quote", e.ownerToken, selection, 400)
	delete(selection, "discount")
	selection["workspace"] = e.wsB
	check("POST", "/quote", e.ownerToken, selection, 400)
	var installed bool
	if err := e.boot.QueryRow("SELECT to_regprocedure('app.owner_subscription(uuid,text,jsonb)') IS NOT NULL").Scan(&installed); err != nil {
		t.Fatal(err)
	}
	if installed {
		check("GET", "", e.ownerToken, nil, 200)
	} else {
		check("GET", "", e.ownerToken, nil, 503)
	}
}
