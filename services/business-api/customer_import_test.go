package main

import "testing"

func TestCustomerImport(t *testing.T) {
	env := setupCustody(t)
	path := "/workspaces/" + env.wsA + "/customers"
	rows := []importCustomer{{Name: "  Melati  ", Contact: customerContact{WhatsApp: "0812 3456 7890"}}, {Name: "MAWAR"}}
	run := func(token string, confirm bool, want int) map[string]any {
		t.Helper()
		c, v := doJSON(t, env.srv, "POST", path+"/import", token, map[string]any{"confirm": confirm, "rows": rows})
		if c != want {
			t.Fatal(c, v)
		}
		return v
	}
	count := func(want int) {
		t.Helper()
		c, v := listCustomers(t, env.srv, env.wsA, env.ownerToken, "")
		if c != 200 || len(v["items"].([]any)) != want {
			t.Fatal(c, v)
		}
	}
	run(env.otherToken, true, 403)
	run(env.cashToken, false, 403)
	run(env.cashToken, true, 403)
	if run(env.mgrToken, false, 200)["issues"].([]any)[0] != "" {
		t.Fatal("preview")
	}
	count(0)
	rows[1].Name = "melati"
	if run(env.ownerToken, true, 200)["issues"].([]any)[1] == "" {
		t.Fatal("duplicate")
	}
	rows[1].Name = "Mawar"
	rows[1].Contact.Email = "bad"
	if run(env.ownerToken, true, 200)["issues"].([]any)[1] == "" {
		t.Fatal("bad email")
	}
	count(0)
	rows[1].Contact.Email = "qa@example.test"
	if run(env.mgrToken, true, 201)["saved"] != float64(2) {
		t.Fatal("insert count")
	}
	rows[1].Name = "New"
	if run(env.ownerToken, true, 200)["issues"].([]any)[0] == "" {
		t.Fatal("stale preview")
	}
	count(2)
	var phone string
	if err := env.boot.QueryRow("SELECT whatsapp FROM customer_contacts WHERE workspace_id=$1 AND whatsapp<>''", env.wsA).Scan(&phone); err != nil || phone != "081234567890" {
		t.Fatal("contact")
	}
}

func TestCatalogImport(t *testing.T) {
	env := setupCustody(t)
	ws := env.wsA
	rows := []catalogInput{{" 001 ", " Kamera ", " unit "}, {"ab", "Tripod", "set"}}
	run := func(token string, confirm bool, want int) map[string]any {
		t.Helper()
		c, v := doJSON(t, env.srv, "POST", "/workspaces/"+ws+"/catalog/items/import", token, map[string]any{"confirm": confirm, "rows": rows})
		if c != want {
			t.Fatal(c, v)
		}
		return v
	}
	count := func(want int) {
		t.Helper()
		c, v := listCatalogItems(t, env.srv, ws, env.ownerToken, "")
		if c != 200 || len(v["items"].([]any)) != want || countBusinessAudits(t, env.boot, ws, "catalog_item_created") != want {
			t.Fatal("row or audit mismatch", c, want)
		}
	}
	run(env.cashToken, false, 403)
	run(env.cashToken, true, 403)
	run(env.otherToken, true, 403)
	if run(env.mgrToken, false, 200)["issues"].([]any)[0] != "" {
		t.Fatal("preview")
	}
	rows[1].SKU = "001"
	issues := run(env.ownerToken, true, 200)["issues"].([]any)
	if issues[0] == "" || issues[1] == "" {
		t.Fatal("duplicates")
	}
	rows[1] = catalogInput{"ab", "Tripod", " "}
	if run(env.ownerToken, true, 200)["issues"].([]any)[1] == "" {
		t.Fatal("unit")
	}
	count(0)
	rows[1].Unit = "set"
	if run(env.mgrToken, true, 201)["saved"] != float64(2) {
		t.Fatal("insert count")
	}
	rows[1].SKU = "AB"
	if run(env.ownerToken, true, 200)["issues"].([]any)[0] == "" {
		t.Fatal("duplicate after preview")
	}
	count(2)
	rows = rows[1:]
	run(env.ownerToken, true, 201)
	count(3)
	var normalized bool
	if err := env.boot.QueryRow("SELECT EXISTS(SELECT FROM catalog_items WHERE workspace_id=$1 AND sku='001' AND name='Kamera' AND unit='unit')", ws).Scan(&normalized); err != nil || !normalized {
		t.Fatal("normalization", err)
	}
	rows = make([]catalogInput, 201)
	run(env.ownerToken, true, 400)
	count(3)
}

func TestCatalogImportConcurrentManualCreate(t *testing.T) {
	env := setupMasterData(t)
	path := "/workspaces/" + env.wsA + "/catalog/items"
	item := catalogInput{"001", "Kamera", "unit"}
	codes, bodies := parallel(t, func() (int, map[string]any, error) {
		return callModuleAPI(env.srv, "POST", path, env.ownerToken, item)
	}, func() (int, map[string]any, error) {
		return callModuleAPI(env.srv, "POST", path+"/import", env.ownerToken, map[string]any{"confirm": true, "rows": []catalogInput{{"002", "Tripod", "set"}, item}})
	})
	want := 1
	switch {
	case codes[0] == 409 && codes[1] == 201:
		want = 2
	case codes[0] == 201 && (codes[1] == 409 || (codes[1] == 200 && bodies[1]["saved"] == float64(0))):
	default:
		t.Fatalf("unexpected result %v", codes)
	}
	if countRows(t, env.boot, "catalog_items", env.wsA) != want || countBusinessAudits(t, env.boot, env.wsA, "catalog_item_created") != want {
		t.Fatal("partial import or audit")
	}
}
