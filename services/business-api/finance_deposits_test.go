package main

import (
	"strconv"
	"testing"
	"time"
)

func TestFinanceDepositReport(t *testing.T) {
	env := setupPayments(t)
	ws := env.wsA
	path := "/workspaces/" + ws + "/finance/deposits"
	report := func(token, query string, want int) map[string]any {
		t.Helper()
		c, v := doJSON(t, env.srv, "GET", path+query, token, nil)
		if c != want {
			t.Fatal(c, v)
		}
		return v
	}
	query := "?month=2026-01&page=1"
	report(env.ownerToken, query, 403)
	seedPaymentChainOn(t, env, ws, env.ownerToken, "DEP-REPORT", "dep-report", "20000", 24)
	report(env.mgrToken, query, 403)
	report(env.mgrToken, "/export"+query, 403)
	report(env.otherToken, query, 403)
	report(env.ownerToken, "?month=2026-13&page=1", 400)
	report(env.ownerToken, "/export?month=2026-01&page=2", 400)
	if v := report(env.ownerToken, query, 200); v["closing_minor"] != "0" || len(v["rows"].([]any)) != 0 {
		t.Fatal(v)
	}
	cleanLateFeeFixture(t, env, ws, "customer_deposit_adjustments")
	for i := 0; i < 21; i++ {
		c, p := createCustomer(t, env.srv, ws, env.ownerToken, map[string]string{"display_name": "Pelanggan " + strconv.Itoa(i)})
		if c != 201 {
			t.Fatal(c, p)
		}
		add := func(delta int, at string) {
			t.Helper()
			_, err := env.boot.Exec(`INSERT INTO customer_deposit_adjustments(workspace_id,customer_id,request_key,delta_minor,reason,recorded_by,recorded_at,balance_after)
 VALUES($1,$2,gen_random_uuid(),$3,'Fixture',$4,$5,0)`, ws, p["id"], delta, env.ownerID, at)
			if err != nil {
				t.Fatal(err)
			}
		}
		if i == 0 {
			add(15000, "2025-12-31 16:59:59Z")
			add(-5000, "2026-01-31 16:59:59Z")
			add(7000, "2026-01-31 17:00:00Z")
		} else {
			add(100, "2025-12-31 17:00:00Z")
		}
	}
	v := report(env.ownerToken, query, 200)
	if v["opening_minor"] != "15000" || v["incoming_minor"] != "2000" || v["outgoing_minor"] != "5000" || v["closing_minor"] != "12000" || v["issues"] != float64(0) || v["customers"] != float64(21) || len(v["rows"].([]any)) != 20 {
		t.Fatal(v)
	}
	if rows := report(env.ownerToken, "?month=2026-01&page=2", 200)["rows"].([]any); len(rows) != 1 {
		t.Fatal(rows)
	}
	if rows := report(env.ownerToken, "/export"+query, 200)["rows"].([]any); len(rows) != 21 || rows[0].(map[string]any)["closing_minor"] != "10000" {
		t.Fatal(rows)
	}
	if _, err := env.boot.Exec(`UPDATE customer_deposit_adjustments SET delta_minor=-20000 WHERE workspace_id=$1 AND delta_minor=-5000`, ws); err != nil {
		t.Fatal(err)
	}
	if v := report(env.ownerToken, query, 200); v["issues"] != float64(1) {
		t.Fatal(v)
	}
	revokeEntitlement(t, env.boot, ws, "finance.basic")
	report(env.ownerToken, query, 403)
}

func TestFinanceDepositReversal(t *testing.T) {
	env := setupPayments(t)
	ws, owner := env.wsA, env.ownerToken
	draft, _, _ := seedPaymentChainOn(t, env, ws, owner, "REPORT", "report", "20000", 24)
	c, p := proposePayment(t, env.srv, ws, draft, owner, "transfer", map[string]string{"method": "transfer", "amount_minor": "20000", "tendered_minor": "40000", "currency": "IDR"})
	if c != 201 {
		t.Fatal(c, p)
	}
	c, p = approvePayment(t, env.srv, ws, draft, p["id"].(string), owner, "post")
	if c != 201 {
		t.Fatal(c, p)
	}
	payID := p["id"].(string)
	c, r := proposeReversal(t, env.srv, ws, draft, payID, owner, "reverse", map[string]string{"reason": "Correction"})
	if c != 201 {
		t.Fatal(c, r)
	}
	if c, v := approveReversal(t, env.srv, ws, draft, payID, r["id"].(string), owner, "undo"); c != 201 {
		t.Fatal(c, v)
	}
	month := dbCutoff(t, env.boot).In(time.FixedZone("WIB", 7*3600)).Format("2006-01")
	c, v := doJSON(t, env.srv, "GET", "/workspaces/"+ws+"/finance/deposits?month="+month+"&page=1", owner, nil)
	if c != 200 || v["incoming_minor"] != "20000" || v["outgoing_minor"] != "20000" || v["closing_minor"] != "0" || v["issues"] != float64(0) || len(v["sources"].([]any)) != 2 {
		t.Fatal(c, v)
	}
}
