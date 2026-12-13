package main

import (
	"testing"
	"time"
)

func TestDamageAssessmentRevokedRental(t *testing.T) {
	env := setupCustody(t)
	a := seedCustodyRefs(t, env, "DMG-ACCESS", "damage-access", 3*time.Second, 6*time.Second, 50*time.Hour)
	waitUntil(t, env.boot, a.starts)
	if status, body := handover(t, env.srv, env.wsA, a.draftID, env.ownerToken, "dmghandover", handoverBody(a.assetID, a.holdID)); status != 201 {
		t.Fatal(status, body)
	}
	if status, body := returnCustodyOutcome(t, env.srv, env.wsA, a.draftID, env.ownerToken, "dmgreturn", "damaged"); status != 200 {
		t.Fatal(status, body)
	}
	endpoint := "/workspaces/" + env.wsA + "/rental/contracts/" + a.draftID + "/damage-assessment"
	body := map[string]any{"amount_minor": 5000, "reason": "Layar pecah"}
	revokeEntitlement(t, env.boot, env.wsA, "rental.basic")
	if status, res := doJSON(t, env.srv, "GET", endpoint, env.mgrToken, nil); status != 200 || res["eligible"] != false {
		t.Fatal(status, res)
	}
	if status, res := doJSON(t, env.srv, "POST", endpoint, env.mgrToken, body); status != 403 {
		t.Fatal(status, res)
	}
	tx, err := beginTenant(env.db, env.mgrID, env.wsA)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	_, err = tx.Exec(`INSERT INTO rental_damage_assessments(workspace_id,rental_contract_id,amount_minor,reason,assessed_by) VALUES($1,$2,5000,'Layar pecah',$3)`, env.wsA, a.draftID, env.mgrID)
	if pgCode(err) != "42501" {
		t.Fatalf("revoked RLS insert: %v", err)
	}
	tx.Rollback()
	grantEntitlement(t, env.boot, env.wsA, "rental.basic", "0.1.0")
	t.Cleanup(func() { env.boot.Exec("DELETE FROM rental_damage_assessments WHERE workspace_id=$1", env.wsA) })
	if status, res := doJSON(t, env.srv, "POST", endpoint, env.mgrToken, body); status != 200 {
		t.Fatal(status, res)
	}
	revokeEntitlement(t, env.boot, env.wsA, "rental.basic")
	if status, res := doJSON(t, env.srv, "POST", endpoint, env.mgrToken, body); status != 403 {
		t.Fatal(status, res)
	}
	if status, res := doJSON(t, env.srv, "GET", endpoint, env.mgrToken, nil); status != 200 || res["reason"] != "Layar pecah" {
		t.Fatal(status, res)
	}
}
