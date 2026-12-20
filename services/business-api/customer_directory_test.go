package main

import (
	"encoding/json"
	"slices"
	"testing"
	"time"
)

func TestContactArchiveScope(t *testing.T) {
	for _, scope := range []string{"core.data", "all.data", "inventory.basic", "rental.basic", "finance.basic"} {
		if slices.Contains(archiveScope(scope), "customer_contacts") != (scope == "core.data" || scope == "all.data") {
			t.Fatal(scope)
		}
	}
}

func TestCustomerDirectory(t *testing.T) {
	env := setupCustody(t)
	ws, owner := env.wsA, env.ownerToken
	base := "/workspaces/" + ws + "/customers"
	search := func(token, q, filter string, want int) []any {
		t.Helper()
		c, v := doJSON(t, env.srv, "POST", base+"/search?limit=1", token, map[string]string{"search": q, "filter": filter})
		if c != want {
			t.Fatal(c, v)
		}
		if c != 200 {
			return nil
		}
		return v["items"].([]any)
	}
	contact := map[string]string{"whatsapp": "+62 812-0000-0000", "email": "bad", "address": "Jalan Melati"}
	input := map[string]any{"display_name": "A%_B", "contact": contact}
	if c, _ := createCustomer(t, env.srv, ws, owner, input); c != 400 {
		t.Fatal(c)
	}
	contact["email"] = "qa@example.test"
	c, v := createCustomer(t, env.srv, ws, owner, input)
	if c != 201 {
		t.Fatal(c, v)
	}
	id := v["id"].(string)
	path := base + "/" + id
	// Read both tables directly, without relying on endpoint authorization.
	for _, tc := range []struct {
		actor, scope      string
		parties, contacts int
	}{
		{env.ownerID, ws, 1, 1}, {env.mgrID, ws, 1, 1}, {env.cashID, ws, 1, 0},
		{env.otherID, ws, 0, 0}, {env.otherID, env.wsB, 0, 0}, {env.ownerID, env.wsB, 0, 0},
	} {
		tx, err := beginTenantSnapshot(t.Context(), env.db, tc.actor, tc.scope)
		if err != nil {
			t.Fatal(err)
		}
		var parties, contacts int
		err = tx.QueryRow("SELECT (SELECT count(*) FROM parties WHERE id=$1),(SELECT count(*) FROM customer_contacts WHERE customer_id=$1)", id).Scan(&parties, &contacts)
		tx.Rollback()
		if err != nil || parties != tc.parties || contacts != tc.contacts {
			t.Fatal("unexpected directory visibility", parties, contacts, err)
		}
	}
	profile := func(token string) map[string]any {
		c, v := doJSON(t, env.srv, "GET", path+"/profile?page=1", token, nil)
		if c != 200 {
			t.Fatal(c, v)
		}
		return v
	}
	for _, term := range []string{"%_", "QA@EXAMPLE", "812 0000", "0812-0000", "melati"} {
		rows := search(env.mgrToken, term, "contact", 200)
		if len(rows) != 1 || rows[0].(map[string]any)["whatsapp"] != "+6281200000000" {
			t.Fatal(rows)
		}
	}
	for _, who := range []struct {
		token string
		want  int
	}{{owner, 1}, {env.cashToken, 0}} {
		code, v := doJSON(t, env.srv, "POST", base+"/search/export?offset=0", who.token, map[string]string{"search": "melati"})
		if code != 200 || len(v["items"].([]any)) != who.want {
			t.Fatal(code, v)
		}
		for _, item := range v["items"].([]any) {
			row := item.(map[string]any)
			if row["id"] != id || row["email"] != nil || row["whatsapp"] != nil || row["address"] != nil {
				t.Fatal("invalid export")
			}
		}
	}
	search(env.otherToken, "", "all", 403)
	search(env.cashToken, "", "contact", 403)
	search(owner, "", "overdue", 403)
	if len(search(env.cashToken, "melati", "all", 200)) != 0 || profile(env.cashToken)["contact"] != nil {
		t.Fatal("contact exposed")
	}
	if c, v := listCustomers(t, env.srv, ws, owner, ""); c != 200 || v["items"].([]any)[0].(map[string]any)["email"] != nil {
		t.Fatal(c, v)
	}
	update := func(token string, want int) {
		t.Helper()
		if c, v := doJSON(t, env.srv, "POST", path+"/contact", token, contact); c != want {
			t.Fatal(c, v)
		}
	}
	contact["revision"] = profile(owner)["contact"].(map[string]any)["revision"].(string)
	update(env.cashToken, 403)
	update(env.otherToken, 403)
	t.Setenv("UMNIA_WORKSPACE_BACKUP_KEY", "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=")
	call := archiveTestClient(t, env)
	snap := call(ws, "core.data", "export", owner, "", nil, 200)
	var old archiveEnvelope
	var tables []archiveTable
	if json.Unmarshal(snap, &old) != nil || json.Unmarshal(old.Snapshot, &tables) != nil || len(tables) != 3 || tables[2].Name != "customer_contacts" {
		t.Fatal("archive")
	}
	old.Snapshot, _ = json.Marshal(tables[:2])
	old.Signature = archiveSignature(make([]byte, 32), old)
	legacy, _ := json.Marshal(old)
	call(ws, "core.data", "preview", owner, "", legacy, 200)
	if _, err := env.boot.Exec("DELETE FROM customer_contacts WHERE workspace_id=$1", ws); err != nil {
		t.Fatal(err)
	}
	var plan archiveReport
	if err := json.Unmarshal(call(ws, "core.data", "preview", owner, "", snap, 200), &plan); err != nil || !plan.CanRestore || plan.Missing != 1 {
		t.Fatal(err, plan)
	}
	call(ws, "core.data", "restore", owner, plan.Plan, snap, 200)
	contact["email"] = ""
	update(env.mgrToken, 200)
	update(owner, 409)
	if err := json.Unmarshal(call(ws, "core.data", "preview", owner, "", snap, 200), &plan); err != nil || plan.CanRestore || plan.Conflicts != 1 {
		t.Fatal(err, plan)
	}
	r := seedCustodyRefs(t, env, "DIR", "directory", time.Second, 5*time.Second, 10*time.Second)
	activateFinance(t, env, ws, owner)
	cleanLateFeeFixture(t, env, ws, "rental_payments", "rental_payment_proposals")
	if len(search(owner, "", "outstanding", 200)) != 0 {
		t.Fatal("undelivered")
	}
	waitUntil(t, env.boot, r.starts)
	if c, v := handover(t, env.srv, ws, r.draftID, owner, "out", handoverBody(r.assetID, r.holdID)); c != 201 {
		t.Fatal(c, v)
	}
	if len(search(owner, "", "overdue", 200)) != 0 || len(search(owner, "", "outstanding", 200)) != 1 {
		t.Fatal("before end")
	}
	waitUntil(t, env.boot, r.ends)
	if rows := search(owner, "", "overdue", 200); len(rows) != 1 || rows[0].(map[string]any)["overdue_minor"] != "150000" {
		t.Fatal(rows)
	}
	c, p := proposePayment(t, env.srv, ws, r.draftID, env.mgrToken, "cash", map[string]string{"amount_minor": "150000", "currency": "IDR", "method": "cash"})
	if c != 201 {
		t.Fatal(c, p)
	}
	if len(search(env.mgrToken, "", "pending", 200)) != 1 {
		t.Fatal("missing pending")
	}
	if c, v := approvePayment(t, env.srv, ws, r.draftID, p["id"].(string), owner, "approve"); c != 201 {
		t.Fatal(c, v)
	}
	if len(search(owner, "", "overdue", 200)) != 0 {
		t.Fatal("paid")
	}
}
