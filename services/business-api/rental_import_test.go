package main

import (
	"testing"
	"time"
)

func TestRentalImport(t *testing.T) {
	env := setupPrice(t)
	ws := env.wsA
	_, cam := seedDraftRefs(t, env, "001")
	_, mic := seedDraftRefs(t, env, "002")
	_, stock := seedDraftRefs(t, env, "STOCK")
	_, archived := seedDraftRefs(t, env, "OLD")
	if _, err := env.boot.Exec("UPDATE catalog_items SET status='archived' WHERE id=$1", archived); err != nil {
		t.Fatal(err)
	}
	if _, err := env.boot.Exec("INSERT INTO inventory_items(workspace_id,catalog_item_id,unit) VALUES($1,$2,'pcs')", ws, stock); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { env.boot.Exec("DELETE FROM inventory_items WHERE workspace_id=$1", ws) })
	post := func(which, token string, rows any, confirm bool, targets any, want int) map[string]any {
		t.Helper()
		c, v := doJSON(t, env.srv, "POST", "/workspaces/"+ws+"/"+which+"/import", token, map[string]any{"rows": rows, "confirm": confirm, "targets": targets})
		if c != want {
			t.Fatalf("%s: got %d %v want %d", which, c, v, want)
		}
		return v
	}
	units := []importAsset{{SKU: "001", Serial: " 0001 "}, {SKU: "001", Serial: "0002", Condition: "ready"}}
	rates := []importRate{{SKU: "001", Amount: "10000", Period: "day"}, {SKU: "002", Amount: "200000", Period: "month"}}
	for path, rows := range map[string]any{"assets": units, "prices": rates} {
		post(path, env.cashToken, rows, false, nil, 403)
		post(path, env.otherToken, rows, true, nil, 403)
		post(path, env.ownerToken, rows, true, nil, 409)
	}
	bad := []importAsset{{SKU: "001", Serial: "01"}, {SKU: "002", Serial: "01"}, {SKU: "STOCK", Serial: "03"}, {SKU: "OLD", Serial: "04"}, {SKU: "missing", Serial: "05"}, {SKU: "001", Serial: "06", Condition: "lost"}}
	for _, issue := range post("assets", env.ownerToken, bad, true, nil, 200)["issues"].([]any) {
		if issue == "" {
			t.Fatal("invalid asset accepted")
		}
	}
	invalid := []importRate{{SKU: "001", Amount: "-1", Period: "day"}, {SKU: "002", Amount: "1000", Period: "year"}, {SKU: "OLD", Amount: "10", Period: "week"}}
	for _, issue := range post("prices", env.ownerToken, invalid, true, nil, 200)["issues"].([]any) {
		if issue == "" {
			t.Fatal("invalid rate accepted")
		}
	}
	if post("prices", env.ownerToken, []importRate{rates[0], rates[0]}, true, nil, 200)["issues"].([]any)[0] == "" {
		t.Fatal("duplicate rate")
	}
	mixed := []importAsset{units[0], bad[2]}
	if post("assets", env.ownerToken, mixed, true, nil, 200)["saved"] != float64(0) || countRows(t, env.boot, "physical_assets", ws) != 0 {
		t.Fatal("partial unit import")
	}
	stale := post("prices", env.ownerToken, rates, false, nil, 200)["targets"]
	if _, err := env.boot.Exec("UPDATE catalog_items SET revision=revision+1 WHERE id=$1", mic); err != nil {
		t.Fatal(err)
	}
	post("prices", env.ownerToken, rates, true, stale, 409)
	var prior any
	for path, rows := range map[string]any{"assets": units, "prices": rates} {
		targets := post(path, env.mgrToken, rows, false, nil, 200)["targets"]
		if targets == nil {
			t.Fatal("missing preview", path)
		}
		if path == "prices" {
			prior = targets
		}
		save := func() (int, map[string]any, error) {
			return callModuleAPI(env.srv, "POST", "/workspaces/"+ws+"/"+path+"/import", env.mgrToken, map[string]any{"rows": rows, "confirm": true, "targets": targets})
		}
		codes, bodies := parallel(t, save, save)
		if !((codes[0] == 200 && codes[1] == 201) || (codes[1] == 200 && codes[0] == 201)) || bodies[0]["saved"].(float64)+bodies[1]["saved"].(float64) != 2 {
			t.Fatalf("concurrent %s confirmation: %v", path, codes)
		}
		if post(path, env.ownerToken, rows, true, targets, 200)["issues"].([]any)[0] == "" {
			t.Fatal("stale preview accepted")
		}
		c, v := doJSON(t, env.srv, "GET", "/workspaces/"+ws+"/"+path, env.ownerToken, nil)
		if c != 200 || v["can_manage"] != true || len(v["items"].([]any)) != 2 || v["items"].([]any)[0].(map[string]any)["sku"] == nil {
			t.Fatal(c, v)
		}
	}
	if countBusinessAudits(t, env.boot, ws, "asset_registered") != 2 || countBusinessAudits(t, env.boot, ws, "price_version_created") != 2 {
		t.Fatal("audit counts")
	}
	var ok bool
	if err := env.boot.QueryRow(`SELECT EXISTS(SELECT FROM physical_assets WHERE catalog_item_id=$1 AND serial='0001' AND condition='ready') AND EXISTS(SELECT FROM price_versions WHERE catalog_item_id=$2 AND amount_minor=200000 AND billing_period='month' AND currency='IDR' AND valid_from=recorded_at AND valid_to IS NULL)`, cam, mic).Scan(&ok); err != nil || !ok {
		t.Fatal("stored fields", err)
	}
	for _, item := range []string{cam, mic} {
		var id string
		if err := env.boot.QueryRow("SELECT id FROM price_versions WHERE catalog_item_id=$1", item).Scan(&id); err != nil {
			t.Fatal(err)
		}
		if c, v := doJSON(t, env.srv, "POST", "/workspaces/"+ws+"/catalog/items/"+item+"/prices/"+id+"/remove", env.ownerToken, map[string]string{}); c != 200 {
			t.Fatal(c, v)
		}
	}
	post("prices", env.ownerToken, rates, true, prior, 409)
	next := post("prices", env.ownerToken, rates, false, nil, 200)["targets"]
	post("prices", env.ownerToken, rates, true, next, 201)

	_, future := seedDraftRefs(t, env, "FUTURE")
	start := dbCutoff(t, env.boot).Add(48 * time.Hour)
	if c, v := createPrice(t, env.srv, ws, future, env.ownerToken, "scheduled", priceBody(start, start.Add(time.Hour), "100", "IDR")); c != 201 {
		t.Fatal(c, v)
	}
	scheduled := []importRate{{SKU: "FUTURE", Amount: "1", Period: "week"}}
	if post("prices", env.ownerToken, scheduled, false, nil, 200)["issues"].([]any)[0] == "" {
		t.Fatal("import allowed over scheduled rate")
	}
}
