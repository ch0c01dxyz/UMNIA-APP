//go:build scale

package main

import (
	"fmt"
	"testing"
	"time"
)

// Run explicitly on a disposable database. Load real customer, contact and
// draft rows, plus one handed-over rental through the normal API.
func TestCustomerDirectoryScale(t *testing.T) {
	env := setupCustody(t)
	ws, owner := env.wsA, env.ownerToken
	r := seedCustodyRefs(t, env, "SCALE", "scale", time.Second, 5*time.Second, 23*time.Hour)
	activateFinance(t, env, ws, owner)
	waitUntil(t, env.boot, r.starts)
	if c, v := handover(t, env.srv, ws, r.draftID, owner, "out", handoverBody(r.assetID, r.holdID)); c != 201 {
		t.Fatal(c, v)
	}
	_, err := env.boot.Exec(`WITH customers AS (
 INSERT INTO parties(workspace_id,display_name) SELECT $1,'QA-'||i FROM generate_series(1,20000) i RETURNING id,display_name
 ), contacts AS (
 INSERT INTO customer_contacts(workspace_id,customer_id,email,whatsapp,address)
 SELECT $1,id,display_name||'@example.test','','' FROM customers
 )
 INSERT INTO rental_contracts(workspace_id,customer_id,catalog_item_id,client_request_id,starts_at,ends_at)
 SELECT $1,id,$2,display_name,now(),now()+interval '1 day' FROM customers`, ws, r.itemID)
	if err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"parties", "customer_contacts", "rental_contracts"} {
		if _, err = env.boot.Exec("ANALYZE " + table); err != nil {
			t.Fatal(err)
		}
	}
	search := func(q, filter string, offset, want int) []any {
		t.Helper()
		start := time.Now()
		code, v := doJSON(t, env.srv, "POST", fmt.Sprintf("/workspaces/%s/customers/search?limit=100&offset=%d", ws, offset), owner, map[string]string{"search": q, "filter": filter})
		t.Logf("directory filter=%s offset=%d time=%v", filter, offset, time.Since(start))
		if code != 200 {
			t.Fatal(code, v)
		}
		rows := v["items"].([]any)
		if len(rows) != want {
			t.Fatal(len(rows), want)
		}
		return rows
	}
	start := time.Now()
	exported := map[string]bool{}
	for offset := 0; offset <= 20000; offset += 5000 {
		code, v := doJSON(t, env.srv, "POST", fmt.Sprintf("/workspaces/%s/customers/search/export?offset=%d", ws, offset), owner, map[string]string{})
		if code != 200 {
			t.Fatal(code, v)
		}
		for _, item := range v["items"].([]any) {
			row := item.(map[string]any)
			id := row["id"].(string)
			if exported[id] || row["email"] != nil || row["whatsapp"] != nil || row["address"] != nil || row["deposit_minor"] != "0" {
				t.Fatal("invalid export")
			}
			exported[id] = true
		}
	}
	if len(exported) != 20001 {
		t.Fatal(len(exported))
	}
	t.Logf("directory export 20001 rows time=%v", time.Since(start))
	first := search("", "all", 0, 100)
	second := search("", "all", 100, 100)
	last := search("", "all", 20000, 1)
	seen := map[string]bool{}
	for _, page := range [][]any{first, second, last} {
		for _, row := range page {
			id := row.(map[string]any)["id"].(string)
			if seen[id] {
				t.Fatal("duplicate")
			}
			seen[id] = true
		}
	}
	if search("20000@example", "contact", 0, 1)[0].(map[string]any)["display_name"] != "QA-20000" {
		t.Fatal("contact search")
	}
	if search("", "outstanding", 0, 1)[0].(map[string]any)["due_minor"] != "150000" {
		t.Fatal("unpaid amount")
	}
}
