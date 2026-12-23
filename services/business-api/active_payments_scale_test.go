//go:build scale

package main

import (
	"fmt"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// Run only on a disposable database. Exercise approval once via HTTP, then
// bulk-load the same relationships with a different payment per customer.
func seedActivePaymentsScale(t *testing.T) (*activationEnv, custodyRefs, int) {
	t.Helper()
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

	return env, r, count
}

func TestActivePaymentsScale(t *testing.T) {
	env, r, count := seedActivePaymentsScale(t)
	base, owner := "/workspaces/"+env.wsA, env.ownerToken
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
	checkConcurrentInstallments(t, env, r, count)
}

func checkConcurrentInstallments(t *testing.T, env *activationEnv, r custodyRefs, count int) {
	t.Helper()
	ws, owner := env.wsA, env.ownerToken
	base := "/workspaces/" + ws
	// Keep the bill open so the last page has the same size in both snapshots.
	for round := 1; round <= 3; round++ {
		key := fmt.Sprintf("installment-%d", round)
		c, proposal := proposePayment(t, env.srv, ws, r.draftID, env.mgrToken, key,
			map[string]string{"method": "cash", "currency": "IDR", "amount_minor": "25000"})
		proposalID, _ := proposal["id"].(string)
		if c != 201 || proposalID == "" {
			t.Fatalf("installment proposal: %d", c)
		}
		due := 100000 - round*25000
		outstanding := 1800010000 - round*25000
		checkBalance := func(t *testing.T, amount, pending any) {
			t.Helper()
			if !(amount == strconv.Itoa(due+25000) && pending == true ||
				amount == strconv.Itoa(due) && pending == false) {
				t.Fatalf("inconsistent snapshot: due=%v pending=%v", amount, pending)
			}
		}
		var ready, done sync.WaitGroup
		start := make(chan struct{})
		launch := func(name string, run func(*testing.T)) {
			ready.Add(1)
			done.Go(func() {
				// A filtered subtest may never enter its callback.
				ready.Done()
				<-start
				t.Run(key+"/"+name, func(t *testing.T) {
					begin := time.Now()
					run(t)
					elapsed := time.Since(begin)
					t.Logf("%s time=%v", name, elapsed)
					if elapsed > 10*time.Second {
						t.Errorf("%s exceeded 10s", name)
					}
				})
			})
		}
		var codes [2]int
		var ids [2]string
		for i := range codes {
			launch(fmt.Sprintf("approve-%d", i), func(t *testing.T) {
				code, v := approvePayment(t, env.srv, ws, r.draftID, proposalID, owner, key)
				codes[i] = code
				ids[i], _ = v["id"].(string)
			})
		}
		launch("owner-report", func(t *testing.T) {
			code, v := doJSON(t, env.srv, "GET", base+"/finance/receivables?page=1000", owner, nil)
			sum := v["outstanding_minor"]
			if code != 200 || v["count"] != float64(count) || len(v["rows"].([]any)) != 20 ||
				(sum != strconv.Itoa(outstanding) && sum != strconv.Itoa(outstanding+25000)) {
				t.Fatalf("report: status=%d due=%v", code, sum)
			}
		})
		launch("manager-invoice", func(t *testing.T) {
			code, v := doJSON(t, env.srv, "GET", base+"/rental/contracts/"+r.draftID+"/documents", env.mgrToken, nil)
			if code != 200 {
				t.Fatal(code)
			}
			checkBalance(t, v["outstanding_minor"], v["payment_pending"])
		})
		launch("manager-search", func(t *testing.T) {
			code, v := doJSON(t, env.srv, "POST", base+"/customers/search?limit=100", env.mgrToken, map[string]string{"filter": "outstanding"})
			if code != 200 || len(v["items"].([]any)) != 100 {
				t.Fatalf("directory: status=%d", code)
			}
			row := v["items"].([]any)[0].(map[string]any)
			if row["id"] != r.custID {
				t.Fatal("expected first customer")
			}
			checkBalance(t, row["due_minor"], row["pending"])
		})
		launch("cashier-search", func(t *testing.T) {
			code, v := doJSON(t, env.srv, "POST", base+"/customers/search?limit=100&offset=19900", env.cashToken, map[string]string{})
			if code != 200 || v["can_view_bills"] != false || len(v["items"].([]any)) != 100 {
				t.Fatalf("cashier directory: status=%d", code)
			}
			for _, item := range v["items"].([]any) {
				row := item.(map[string]any)
				if row["email"] != nil || row["whatsapp"] != nil || row["due_minor"] != "0" || row["pending"] != false {
					t.Fatal("cashier received contact or billing data")
				}
			}
		})
		launch("other-business", func(t *testing.T) {
			code, v := doJSON(t, env.srv, "GET", base+"/finance/receivables?page=1", env.otherToken, nil)
			if code != 403 || v["rows"] != nil || v["outstanding_minor"] != nil {
				t.Fatal("cross-business report access")
			}
		})
		ready.Wait()
		close(start)
		done.Wait()
		if ids[0] == "" || ids[0] != ids[1] || (codes != [2]int{200, 201} && codes != [2]int{201, 200}) {
			t.Fatalf("expected one approval and one replay: %v", codes)
		}
		if countRows(t, env.boot, "rental_payments", ws) != count+round {
			t.Fatal("unexpected number of posted payments")
		}
		if total, paid, left := totalsFromGET(t, env, r.draftID); total != "150000" || paid != strconv.Itoa(150000-due) || left != strconv.Itoa(due) {
			t.Fatalf("after approval: total=%s paid=%s due=%s", total, paid, left)
		}
		if code, v := doJSON(t, env.srv, "GET", base+"/finance/receivables?page=1000", owner, nil); code != 200 || v["outstanding_minor"] != strconv.Itoa(outstanding) {
			t.Fatalf("after approval: report status=%d due=%v", code, v["outstanding_minor"])
		}
	}
}

// Use a disposable database and run the whole test. Each reader has one
// outstanding request at a time, independent of the other clients.
func TestSustainedBillingScale(t *testing.T) {
	env, r, count := seedActivePaymentsScale(t)
	ws, owner := env.wsA, env.ownerToken
	base := "/workspaces/" + ws
	const rounds, interval = 60, 3 * time.Second
	const initial, step = 1800010000, 1000
	var started, posted atomic.Int64
	var ready, done sync.WaitGroup
	start := make(chan struct{})
	var begin time.Time
	client := func(name string, request func(*testing.T, int)) {
		ready.Add(1)
		done.Go(func() {
			ready.Done()
			<-start
			t.Run(name, func(t *testing.T) {
				var times []time.Duration
				for i := 0; time.Since(begin) < rounds*interval; i++ {
					before := time.Now()
					request(t, i)
					elapsed := time.Since(before)
					if elapsed > 10*time.Second {
						t.Fatalf("iteration %d exceeded 10s: %v", i, elapsed)
					}
					times = append(times, elapsed)
				}
				slices.Sort(times)
				n := len(times)
				if n == 0 {
					t.Fatal("no samples")
				}
				t.Logf("%s n=%d p50=%v p95=%v max=%v", name, n, times[(n-1)/2], times[(95*n-1)/100], times[n-1])
			})
		})
	}
	// A read may include any approval that overlaps its HTTP request. It
	// must include all earlier commits and must never move backwards.
	balance := func(t *testing.T, initialDue int64, previous *int64, lower int64, value any) {
		t.Helper()
		s, _ := value.(string)
		due, err := strconv.ParseInt(s, 10, 64)
		upper := started.Load()
		if err != nil || due > initialDue-lower*step || due < initialDue-upper*step ||
			due > *previous || (initialDue-due)%step != 0 {
			t.Fatalf("inconsistent balance %v after %d, approvals %d..%d", value, *previous, lower, upper)
		}
		*previous = due
	}
	var reportDue int64 = initial
	client("receivables", func(t *testing.T, _ int) {
		lower := posted.Load()
		code, v := doJSON(t, env.srv, "GET", base+"/finance/receivables?page=1000", owner, nil)
		if code != 200 || v["count"] != float64(count) || v["partial_count"] != float64(count) || len(v["rows"].([]any)) != 20 {
			t.Fatalf("invalid report, status=%d", code)
		}
		balance(t, initial, &reportDue, lower, v["outstanding_minor"])
	})
	var invoiceDue int64 = 100000
	client("invoice", func(t *testing.T, _ int) {
		lower := posted.Load()
		code, v := doJSON(t, env.srv, "GET", base+"/rental/contracts/"+r.draftID+"/documents", env.mgrToken, nil)
		if code != 200 || v["invoice"] == nil {
			t.Fatalf("missing invoice, status=%d", code)
		}
		balance(t, 100000, &invoiceDue, lower, v["outstanding_minor"])
	})
	client("export", func(t *testing.T, i int) {
		path := fmt.Sprintf("/customers/search/export?offset=%d", (i%4)*5000)
		code, v := doJSON(t, env.srv, "POST", base+path, owner, map[string]string{"filter": "outstanding"})
		if code != 200 || len(v["items"].([]any)) != 5000 {
			t.Fatalf("incomplete batch, status=%d", code)
		}
		for _, item := range v["items"].([]any) {
			row := item.(map[string]any)
			if row["email"] != nil || row["whatsapp"] != nil || row["address"] != nil {
				t.Fatal("contact in export")
			}
		}
	})
	client("cashier", func(t *testing.T, _ int) {
		code, v := doJSON(t, env.srv, "POST", base+"/customers/search?limit=100&offset=19900", env.cashToken, map[string]string{})
		if code != 200 || v["can_view_bills"] != false || len(v["items"].([]any)) != 100 {
			t.Fatalf("invalid cashier directory, status=%d", code)
		}
	})
	ready.Wait()
	begin = time.Now()
	close(start)
	t.Run("payments", func(t *testing.T) {
		var longest time.Duration
		for i := 1; i <= rounds; i++ {
			time.Sleep(time.Until(begin.Add(time.Duration(i-1) * interval)))
			key := fmt.Sprintf("sustained-%d", i)
			before := time.Now()
			code, p := proposePayment(t, env.srv, ws, r.draftID, env.mgrToken, key,
				map[string]string{"method": "cash", "currency": "IDR", "amount_minor": strconv.Itoa(step)})
			if code != 201 {
				t.Fatalf("proposal %d: %d", i, code)
			}
			started.Store(int64(i))
			code, _ = approvePayment(t, env.srv, ws, r.draftID, p["id"].(string), owner, key)
			if code != 201 {
				t.Fatalf("approval %d: %d", i, code)
			}
			posted.Store(int64(i))
			longest = max(longest, time.Since(before))
			if time.Since(begin) > time.Duration(i)*interval {
				t.Fatal("payment missed the next scheduled installment")
			}
		}
		t.Logf("proposal and approval pairs=%d max=%v", rounds, longest)
	})
	done.Wait()
	t.Logf("load window including drain=%v", time.Since(begin))
	if posted.Load() != rounds || countRows(t, env.boot, "rental_payments", ws) != count+rounds {
		t.Fatal("unexpected number of posted payments")
	}
	if total, paid, due := totalsFromGET(t, env, r.draftID); total != "150000" || paid != "110000" || due != "40000" {
		t.Fatalf("final total=%s paid=%s due=%s", total, paid, due)
	}
	if code, v := doJSON(t, env.srv, "GET", base+"/finance/receivables?page=1000", owner, nil); code != 200 || v["outstanding_minor"] != strconv.Itoa(initial-rounds*step) {
		t.Fatalf("final report status=%d due=%v", code, v["outstanding_minor"])
	}
}
