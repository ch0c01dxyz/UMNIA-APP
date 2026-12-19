package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestRentalCollections(t *testing.T) {
	env := setupCustody(t)
	ws, owner := env.wsA, env.ownerToken
	r := seedCustodyRefs(t, env, "COL", "col", time.Second, 7*time.Second, 23*time.Hour)
	path := "/workspaces/" + ws + "/rental/contracts/" + r.draftID + "/collections"
	request := func(token, query string, body any, want int) map[string]any {
		t.Helper()
		method := http.MethodGet
		if body != nil {
			method = http.MethodPost
		}
		c, v := doJSON(t, env.srv, method, path+query, token, body)
		if c != want {
			t.Fatal(want, c, v)
		}
		return v
	}
	request(owner, "", nil, 403)
	var timestampWritable bool
	if err := env.boot.QueryRow("SELECT has_column_privilege('umnia_business','rental_collections','recorded_at','INSERT')").Scan(&timestampWritable); err != nil || timestampWritable {
		t.Fatal(err, timestampWritable)
	}
	activateFinance(t, env, ws, owner)
	cleanLateFeeFixture(t, env, ws, "rental_collections", "rental_payments", "rental_payment_proposals")
	request(owner, "", nil, 409)
	request(owner, "?page=0", nil, 400)
	waitUntil(t, env.boot, r.starts)
	if c, v := handover(t, env.srv, ws, r.draftID, owner, "out", handoverBody(r.assetID, r.holdID)); c != 201 {
		t.Fatal(c, v)
	}
	today := request(owner, "", nil, 200)["today"].(string)
	input := map[string]any{"revision": 0, "note": "Menghubungi pelanggan", "follow_up": today, "promised_on": "2000-01-01", "outstanding_minor": "150000"}
	request(env.otherToken, "", input, 403)
	request(env.otherToken, "", nil, 403)
	request(owner, "", input, 400)
	input["promised_on"] = today
	input["note"] = "  "
	request(owner, "", input, 400)
	input["note"] = "Kontak QA"
	v := request(env.mgrToken, "", input, 201)
	if v["revision"] != float64(1) || v["rows"].([]any)[0].(map[string]any)["mine"] != true {
		t.Fatal(v)
	}
	request(owner, "", input, 409)
	c, report := doJSON(t, env.srv, "GET", "/workspaces/"+ws+"/finance/receivables?page=1", owner, nil)
	raw, _ := json.Marshal(report)
	if c != 200 || report["action_count"] != float64(1) || report["rows"].([]any)[0].(map[string]any)["promised_on"] != today || strings.Contains(string(raw), "Kontak QA") {
		t.Fatal(c, report)
	}
	t.Setenv("UMNIA_WORKSPACE_BACKUP_KEY", "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=")
	call := archiveTestClient(t, env)
	snap := call(ws, "rental.basic", "export", owner, "", nil, 200)
	input["follow_up"] = ""
	input["promised_on"] = ""
	for i := 1; i < 11; i++ {
		input["revision"] = i
		request(owner, "", input, 201)
	}
	if _, err := env.boot.Exec("DELETE FROM rental_collections WHERE workspace_id=$1 AND revision=1", ws); err != nil {
		t.Fatal(err)
	}
	var preview archiveReport
	if err := json.Unmarshal(call(ws, "rental.basic", "preview", owner, "", snap, 200), &preview); err != nil || preview.Missing != 1 || !preview.CanRestore {
		t.Fatal(err, preview)
	}
	if v := request(owner, "", nil, 200); v["has_more"] != false {
		t.Fatal(v)
	}
	call(ws, "rental.basic", "restore", owner, preview.Plan, snap, 200)
	if v := request(owner, "", nil, 200); v["has_more"] != true {
		t.Fatal(v)
	}
	v = request(owner, "?page=2", nil, 200)
	if len(v["rows"].([]any)) != 1 || v["rows"].([]any)[0].(map[string]any)["mine"] != false || v["promised_on"] != "" || v["revision"] != float64(11) {
		t.Fatal(v)
	}
	if _, err := env.boot.Exec("UPDATE rental_collections SET note='Other timeline' WHERE workspace_id=$1 AND revision=1", ws); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(call(ws, "rental.basic", "preview", owner, "", snap, 200), &preview); err != nil || preview.Conflicts != 1 || preview.CanRestore {
		t.Fatal(err, preview)
	}
	input["revision"] = 11
	c, p := proposePayment(t, env.srv, ws, r.draftID, env.mgrToken, "partial", map[string]string{"amount_minor": "120000", "currency": "IDR", "method": "cash"})
	if c != 201 {
		t.Fatal(c, p)
	}
	request(owner, "", input, 409)
	if c, v := approvePayment(t, env.srv, ws, r.draftID, p["id"].(string), owner, "partial-ok"); c != 201 {
		t.Fatal(c, v)
	}
	request(owner, "", input, 409)
	combined := call(ws, "all.data", "export", owner, "", nil, 200)
	input["outstanding_minor"] = "30000"
	request(owner, "", input, 201)
	if _, err := env.boot.Exec("DELETE FROM rental_payments WHERE workspace_id=$1", ws); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(call(ws, "all.data", "preview", owner, "", combined, 200), &preview); err != nil || !preview.CanRestore || preview.Missing != 1 {
		t.Fatal(err, preview)
	}
	call(ws, "all.data", "restore", owner, preview.Plan, combined, 200)
	c, p = proposePayment(t, env.srv, ws, r.draftID, owner, "final", map[string]string{"amount_minor": "30000", "currency": "IDR", "method": "cash"})
	if c != 201 {
		t.Fatal(c, p)
	}
	if c, v := approvePayment(t, env.srv, ws, r.draftID, p["id"].(string), owner, "final-ok"); c != 201 {
		t.Fatal(c, v)
	}
	input["revision"] = 12
	input["outstanding_minor"] = "0"
	request(owner, "", input, 409)
	if v := request(owner, "", nil, 200); v["outstanding_minor"] != "0" || len(v["rows"].([]any)) != 10 {
		t.Fatal(v)
	}
	revokeEntitlement(t, env.boot, ws, "rental.basic")
	request(owner, "", nil, 403)
}
