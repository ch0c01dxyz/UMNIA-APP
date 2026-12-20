package main

import (
	"bytes"
	"encoding/json"
	"testing"
)

func TestFinanceEditionPreview(t *testing.T) {
	env := setupPayments(t)
	ws, owner := env.wsA, env.ownerToken
	path := "/workspaces/" + ws + "/finance/"
	read := func(token string, want int) map[string]any {
		t.Helper()
		c, v := doJSON(t, env.srv, "GET", path+"edition-preview", token, nil)
		if c != want {
			t.Fatal(c, v)
		}
		if data, err := json.Marshal(v); err != nil || bytes.Contains(data, []byte("Confidential")) {
			t.Fatal("preview must exclude private expense reasons")
		}
		return v
	}
	read(owner, 403)
	seedPaymentChainOn(t, env, ws, owner, "PRE", "preview", "20000", 24)
	read(env.mgrToken, 403)
	read(env.cashToken, 403)
	read(env.otherToken, 403)
	before, _ := readInstallation(t, env.boot, ws, "finance.basic")
	if v := read(owner, 200); v["entitled"] != false || v["dependency_conflict"] != false {
		t.Fatal(v)
	}
	grantEntitlement(t, env.boot, ws, "finance.advanced", "0.1.0")
	cleanLateFeeFixture(t, env, ws, "finance_expenses")
	add := func(amount, reverse string) string {
		key, _ := uuidNew()
		body := map[string]string{"amount_minor": amount, "reason": "Confidential", "reverses_id": reverse}
		if reverse == "" {
			body["approved_balance"] = "-7000"
		}
		c, v := doDraftReq(t, env.srv, "POST", path+"expenses", owner, []string{key}, body)
		if c != 201 {
			t.Fatal(c, v)
		}
		if data, err := json.Marshal(v); err != nil || bytes.Contains(data, []byte("Confidential")) {
			t.Fatal("preview must exclude private expense reasons")
		}
		return v["id"].(string)
	}
	id := add("7000", "")
	v := read(owner, 200)
	report := v["report"].(map[string]any)
	if v["entitled"] != true || report["cash_minor"] != "-7000" || report["entries"].([]any)[0].(map[string]any)["amount_minor"] != "7000" {
		t.Fatal(v)
	}
	add("", id)
	report = read(owner, 200)["report"].(map[string]any)
	if report["cash_minor"] != "0" || report["reversals"] != float64(1) || len(report["entries"].([]any)) != 0 {
		t.Fatal(report)
	}
	after, _ := readInstallation(t, env.boot, ws, "finance.basic")
	if _, found := readInstallation(t, env.boot, ws, "finance.advanced"); found || before != after {
		t.Fatal("preview changed edition")
	}
	revokeEntitlement(t, env.boot, ws, "finance.basic")
	read(owner, 403)
}
