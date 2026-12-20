//go:build scale

package main

import (
	"fmt"
	"strconv"
	"testing"
	"time"
)

// Run only on a disposable database. Exercise approval once via HTTP, then
// bulk-load the same relationships with a different payment per customer.
func TestActivePaymentsScale(t *testing.T) {
	env := setupCustody(t)
	ws, owner := env.wsA, env.ownerToken
	r := seedCustodyRefs(t, env, "ACTIVE", "active", time.Second, 5*time.Second, 23*time.Hour)
	activateFinance(t, env, ws, owner)
	cleanLateFeeFixture(t, env, ws, "rental_payments", "rental_payment_proposals")
	waitUntil(t, env.boot, r.starts)
	if c, v := handover(t, env.srv, ws, r.draftID, owner, "out", handoverBody(r.assetID, r.holdID)); c != 201 {
		t.Fatal(c, v)
	}
	c, p := proposePayment(t, env.srv, ws, r.draftID, env.mgrToken, "partial", map[string]string{"method": "cash", "currency": "IDR", "amount_minor": "50000"})
	if c != 201 {
		t.Fatal(c, p)
	}
	if c, v := approvePayment(t, env.srv, ws, r.draftID, p["id"].(string), owner, "approved"); c != 201 {
		t.Fatal(c, v)
	}

	const count = 20000
	_, err := env.boot.Exec(`WITH customers AS (
 INSERT INTO parties(workspace_id,display_name)
 SELECT $1,i::text FROM generate_series(1,$2::int-1) i RETURNING id,display_name
 ), contacts AS (
 INSERT INTO customer_contacts(workspace_id,customer_id,email,whatsapp,address)
 SELECT $1,id,display_name||'@example.test','','' FROM customers
 ), assets AS (
 INSERT INTO physical_assets(workspace_id,catalog_item_id,serial)
 SELECT $1,$3,display_name FROM customers RETURNING id,serial
 ), drafts AS (
 INSERT INTO rental_contracts(workspace_id,customer_id,catalog_item_id,client_request_id,starts_at,ends_at)
 SELECT $1,id,$3,display_name,$4,$5 FROM customers RETURNING id,client_request_id,customer_id
 ), holds AS (
 INSERT INTO rental_holds(workspace_id,draft_id,asset_id,client_request_id,status,starts_at,ends_at,expires_at)
 SELECT $1,d.id,a.id,a.serial,'consumed',$4,$5,$5 FROM drafts d JOIN assets a ON a.serial=d.client_request_id
 RETURNING id,draft_id,asset_id
 ), prices AS (
 INSERT INTO rental_agreed_prices(workspace_id,rental_contract_id,price_version_id,pricing_rule_version_id,catalog_item_id,
 customer_id,client_request_id,amount_minor,currency,units,total_minor,starts_at,ends_at,accepted_at,accepted_by)
 SELECT $1,id,$6,'elapsed_24h_ceil_v1',$3,customer_id,client_request_id,150000,'IDR',1,150000,$4,$5,now(),$7
 FROM drafts RETURNING id,rental_contract_id,client_request_id
 ), custody AS (
 INSERT INTO rental_custody(workspace_id,rental_contract_id,rental_agreed_price_id,asset_id,hold_id,client_request_id,status,handed_out_at,handed_out_by)
 SELECT $1,h.draft_id,f.id,h.asset_id,h.id,f.client_request_id,'out',now(),$7
 FROM prices f JOIN holds h ON h.draft_id=f.rental_contract_id
 ), proposals AS (
 INSERT INTO rental_payment_proposals(workspace_id,rental_contract_id,rental_agreed_price_id,client_request_id,amount_minor,currency,method,proposed_by,proposed_at)
 SELECT $1,rental_contract_id,id,client_request_id,50000+client_request_id::int,'IDR','cash',$8,now() FROM prices
 RETURNING *
 )
 INSERT INTO rental_payments(workspace_id,rental_contract_id,rental_agreed_price_id,proposal_id,client_request_id,
 amount_minor,currency,method,proposed_by,proposed_at,approved_by,approved_at)
 SELECT $1,rental_contract_id,rental_agreed_price_id,id,client_request_id,amount_minor,currency,method,proposed_by,proposed_at,$7,now()
 FROM proposals`, ws, count, r.itemID, r.starts, r.ends, r.priceID, env.ownerID, env.mgrID)
	if err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"parties", "customer_contacts", "rental_contracts", "rental_agreed_prices", "rental_custody", "rental_payment_proposals", "rental_payments"} {
		if _, err := env.boot.Exec("ANALYZE " + table); err != nil {
			t.Fatal(err)
		}
	}

	base := "/workspaces/" + ws
	request := func(method, path string, body any, want int) map[string]any {
		t.Helper()
		start := time.Now()
		code, v := doJSON(t, env.srv, method, base+path, owner, body)
		elapsed := time.Since(start)
		t.Logf("%s %s status=%d time=%v", method, path, code, elapsed)
		if code != want {
			t.Fatalf("%s returned %d, want %d: %v", path, code, want, v["error"])
		}
		if elapsed > 10*time.Second {
			t.Errorf("%s exceeded 10s: %v", path, elapsed)
		}
		return v
	}
	search := func(path string, want int) []any {
		t.Helper()
		v := request("POST", "/customers/search"+path, map[string]string{"filter": "outstanding"}, 200)
		rows := v["items"].([]any)
		if len(rows) != want {
			t.Fatalf("got %d customers, want %d", len(rows), want)
		}
		for _, item := range rows {
			row := item.(map[string]any)
			i := 0
			if row["id"] != r.custID {
				n, err := strconv.Atoi(row["display_name"].(string))
				if err != nil || n < 1 || n >= count {
					t.Fatal("unexpected customer", row["display_name"])
				}
				i = n
			}
			if row["due_minor"] != strconv.Itoa(100000-i) || row["pending"] != false || row["deposit_minor"] != "0" {
				t.Fatalf("incorrect balance for customer %d: due=%v pending=%v deposit=%v", i, row["due_minor"], row["pending"], row["deposit_minor"])
			}
		}
		return rows
	}
	last := search("?limit=100&offset=19900", 100)
	seen := map[string]bool{}
	for offset := 0; offset < count; offset += 5000 {
		for j, item := range search(fmt.Sprintf("/export?offset=%d", offset), 5000) {
			row := item.(map[string]any)
			id := row["id"].(string)
			if seen[id] || row["email"] != nil || row["whatsapp"] != nil || row["address"] != nil {
				t.Fatal("duplicate customer or contact in export")
			}
			seen[id] = true
			if i := offset + j - (count - len(last)); i >= 0 && last[i].(map[string]any)["id"] != id {
				t.Fatal("page and export order differ", i)
			}
		}
	}

	report := request("GET", "/finance/receivables?page=1000", nil, 200)
	if report["count"] != float64(count) || report["partial_count"] != float64(count) ||
		report["outstanding_minor"] != "1800010000" || len(report["rows"].([]any)) != 20 {
		t.Fatalf("unexpected receivables: count=%v partial=%v due=%v rows=%d", report["count"], report["partial_count"], report["outstanding_minor"], len(report["rows"].([]any)))
	}
	request("GET", "/finance/receivables/export?page=1", nil, 409)
}
