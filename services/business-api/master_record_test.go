package main

import "testing"

func TestChangeMasterRecords(t *testing.T) {
	env := setupMasterData(t)
	code, customer := createCustomer(t, env.srv, env.wsA, env.ownerToken, map[string]string{"display_name": "Alpha"})
	if code != 201 {
		t.Fatal(code, customer)
	}
	code, item := createCatalogItem(t, env.srv, env.wsA, env.ownerToken, map[string]string{"name": "Tripod", "sku": "TRI", "unit": "set"})
	if code != 201 {
		t.Fatal(code, item)
	}
	customerPath := "/workspaces/" + env.wsA + "/customers/" + customer["id"].(string)
	itemPath := "/workspaces/" + env.wsA + "/catalog/items/" + item["id"].(string)
	post := func(path, token string, body any, want int) {
		t.Helper()
		code, result := doJSON(t, env.srv, "POST", path, token, body)
		if code != want {
			t.Fatalf("%s: expected %d, got %d (%v)", path, want, code, result)
		}
	}
	edit := map[string]any{"prior_name": "Alpha", "name": "Beta"}
	post(customerPath+"/edit", env.cashToken, edit, 403)
	post(customerPath+"/edit", env.otherToken, edit, 403)
	post(customerPath+"/edit", env.mgrToken, edit, 200)
	post(customerPath+"/edit", env.mgrToken, edit, 409)
	itemEdit := map[string]any{"prior_revision": 0, "name": "Tripod Mini", "sku": "TRI-MINI", "unit": "paket"}
	post(itemPath+"/edit", env.ownerToken, itemEdit, 200)
	post(itemPath+"/edit", env.ownerToken, itemEdit, 409)
	var contract string
	err := env.boot.QueryRow(`INSERT INTO rental_contracts(workspace_id,customer_id,catalog_item_id,client_request_id,starts_at,ends_at)
         VALUES ($1,$2,$3,'master-test',now(),now()+interval '1 day') RETURNING id`, env.wsA, customer["id"], item["id"]).Scan(&contract)
	if err != nil {
		t.Fatal(err)
	}
	post(customerPath+"/delete", env.ownerToken, map[string]string{"prior_name": "Beta"}, 409)
	post(itemPath+"/delete", env.ownerToken, map[string]int{"prior_revision": 1}, 409)
	if _, err = env.boot.Exec("DELETE FROM rental_contracts WHERE id=$1", contract); err != nil {
		t.Fatal(err)
	}
	post(customerPath+"/delete", env.ownerToken, map[string]string{"prior_name": "Beta"}, 200)
	if _, err = env.boot.Exec("INSERT INTO inventory_items(workspace_id,catalog_item_id,unit) VALUES($1,$2,'paket')", env.wsA, item["id"]); err != nil {
		t.Fatal(err)
	}
	itemEdit["prior_revision"], itemEdit["unit"] = 1, "botol"
	post(itemPath+"/edit", env.ownerToken, itemEdit, 409)
	post(itemPath+"/delete", env.ownerToken, map[string]int{"prior_revision": 1}, 409)
	if _, err = env.boot.Exec("DELETE FROM inventory_items WHERE workspace_id=$1 AND catalog_item_id=$2", env.wsA, item["id"]); err != nil {
		t.Fatal(err)
	}
	post(itemPath+"/delete", env.ownerToken, map[string]int{"prior_revision": 1}, 200)
	var count int
	err = env.boot.QueryRow("SELECT count(*) FROM audit_events WHERE workspace_id=$1 AND action IN ('customer_updated','catalog_item_updated','customer_deleted','catalog_item_deleted')", env.wsA).Scan(&count)
	if err != nil || count != 4 {
		t.Fatalf("expected 4 committed audits, got %d (%v)", count, err)
	}
}
