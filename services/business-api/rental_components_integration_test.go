package main

import (
	"fmt"
	"net/http"
	"reflect"
	"testing"
	"time"
)

type componentFixture struct {
	t   *testing.T
	env *activationEnv
	custodyRefs
	rosterPath, returnsPath string
}

func newComponentFixture(t *testing.T) componentFixture {
	t.Helper()
	env := setupCustody(t)
	cleanLateFeeFixture(t, env, env.wsA, "rental_component_receipt_items", "rental_component_receipts",
		"rental_custody_sets", "asset_component_rosters", "rental_late_fee_settings")
	refs := seedCustodyRefs(t, env, "SKU-SET", "fixture-set", 3*time.Second, 6*time.Second, 50*time.Hour)
	return componentFixture{t, env, refs, "/workspaces/" + env.wsA + "/assets/" + refs.assetID + "/components",
		"/workspaces/" + env.wsA + "/rental/contracts/" + refs.draftID + "/component-returns"}
}

func (f componentFixture) call(path, method, token, key string, body any, status int) map[string]any {
	f.t.Helper()
	var keys []string
	if key != "" {
		keys = []string{key}
	}
	code, res := doDraftReq(f.t, f.env.srv, method, path, token, keys, body)
	if code != status {
		f.t.Fatalf("%s %s: want %d, got %d %v", method, path, status, code, res)
	}
	return res
}

func (f componentFixture) roster(rev int, items any, want int) map[string]any {
	f.t.Helper()
	return f.call(f.rosterPath, "POST", f.env.ownerToken, "", map[string]any{"expected_revision": rev, "items": items}, want)
}

func (f componentFixture) handOut() {
	f.t.Helper()
	waitUntil(f.t, f.env.boot, f.starts)
	code, resp := handover(f.t, f.env.srv, f.env.wsA, f.draftID, f.env.mgrToken, "hand-out", handoverBody(f.assetID, f.holdID))
	if code != 201 {
		f.t.Fatalf("manager handover: got %d %v", code, resp)
	}
}

func (f componentFixture) post(key string, body any, want int) map[string]any {
	f.t.Helper()
	return f.call(f.returnsPath, "POST", f.env.mgrToken, key, body, want)
}

func receiptBody(codes ...string) map[string]any {
	return map[string]any{"item_codes": codes, "method": "pickup"}
}

func (f componentFixture) resultItem(reply map[string]any, code string) map[string]any {
	f.t.Helper()
	items, ok := reply["items"].([]any)
	if !ok || reply["workspace_id"] != f.env.wsA || reply["draft_id"] != f.draftID {
		f.t.Fatalf("bad component response: %v", reply)
	}
	for _, v := range items {
		item, ok := v.(map[string]any)
		if ok && item["code"] == code {
			return item
		}
	}
	f.t.Fatalf("missing component %s in %v", code, reply)
	return nil
}

func (f componentFixture) assertCounts(receipts, items, parent int, action string) {
	f.t.Helper()
	for table, want := range map[string]int{"rental_component_receipts": receipts, "rental_component_receipt_items": items} {
		if got := countRows(f.t, f.env.boot, table, f.env.wsA); got != want {
			f.t.Fatalf("%s: want %d, got %d", table, want, got)
		}
	}
	for event, want := range map[string]int{"rental_component_receipt_recorded": receipts, action: parent} {
		if got := countBusinessAudits(f.t, f.env.boot, f.env.wsA, event); got != want {
			f.t.Fatalf("%s: want %d, got %d", event, want, got)
		}
	}
}

func (f componentFixture) assertParent(status, condition string) {
	f.t.Helper()
	var gotStatus, gotCondition string
	var physical, resolved bool
	err := f.env.boot.QueryRow(`SELECT c.status,a.condition,c.returned_at IS NOT NULL,c.resolved_at IS NOT NULL
		FROM rental_custody c JOIN physical_assets a ON (a.workspace_id,a.id)=(c.workspace_id,c.asset_id)
		WHERE c.workspace_id=$1 AND c.rental_contract_id=$2`, f.env.wsA, f.draftID).Scan(&gotStatus, &gotCondition, &physical, &resolved)
	if err != nil || gotStatus != status || gotCondition != condition || resolved != (status != "out") || physical != (status == "returned" || status == "damaged") {
		f.t.Fatalf("parent %s/%s physical=%t resolved=%t err=%v; want %s/%s", gotStatus, gotCondition, physical, resolved, err, status, condition)
	}
}

// Backdate the bootstrap-owned fixture to distinguish courier and receipt
// dates in WIB without waiting overnight or accepting a client receipt clock.
func (f componentFixture) previousCourierDay() string {
	f.t.Helper()
	var previous string
	if err := f.env.boot.QueryRow(`UPDATE rental_custody SET handed_out_at=clock_timestamp()-interval '3 days'
		WHERE workspace_id=$1 AND rental_contract_id=$2 RETURNING ((clock_timestamp() AT TIME ZONE 'Asia/Jakarta')::date-1)::text`,
		f.env.wsA, f.draftID).Scan(&previous); err != nil {
		f.t.Fatal(err)
	}
	return previous
}

func TestRentalComponentPartialReturns(t *testing.T) {
	f := newComponentFixture(t)
	env := f.env
	items := []assetComponent{{"T", "Tunik", 800000}, {"B", "Bros", 200000}, {"S", "Sepatu", 500000}}
	f.call(f.returnsPath, "GET", env.ownerToken, "", nil, 404)
	f.call(f.rosterPath, "GET", env.otherToken, "", nil, 403)
	if base := f.call(f.rosterPath, "GET", env.cashToken, "", nil, 200); base["revision"] != 0.0 || len(base["items"].([]any)) != 0 {
		t.Fatalf("new roster %v", base)
	}
	f.call(f.rosterPath, "POST", env.cashToken, "", map[string]any{"expected_revision": 0, "items": items}, 403)
	f.roster(0, []assetComponent{items[1], items[1]}, 400)
	f.roster(0, []assetComponent{{"B", "Bros", -1}}, 400)
	f.roster(0, []map[string]any{{"code": "B", "name": "Bros"}}, 400)
	first := f.roster(0, items, 200)
	if first["revision"] != 1.0 {
		t.Fatalf("revision after set save: %v", first)
	}
	if retry := f.roster(0, []assetComponent{items[2], items[1], items[0]}, 200); !reflect.DeepEqual(first, retry) {
		t.Fatalf("non-idempotent roster: %v vs %v", first, retry)
	}
	f.roster(0, []assetComponent{}, 409)
	policy := map[string]any{"expected_revision": 0, "method": "fixed", "rate_value": 10000, "set_rule": "cost_share",
		"rounding_enabled": false, "courier_date_basis": "dispatched"}
	lateFeeRequest(t, env, env.wsA, env.ownerToken, "POST", policy, 200)
	f.handOut()
	policy["expected_revision"], policy["courier_date_basis"] = 1, "received"
	lateFeeRequest(t, env, env.wsA, env.ownerToken, "POST", policy, 200)
	f.roster(1, []assetComponent{}, 200)
	if got := countBusinessAudits(t, env.boot, env.wsA, "asset_components_saved"); got != 2 {
		t.Fatalf("expected two roster changes, got %d", got)
	}
	snapshot := f.call(f.returnsPath, "GET", env.cashToken, "", nil, 200)
	b := f.resultItem(snapshot, "B")
	if snapshot["courier_date_basis"] != "dispatched" || b["name"] != "Bros" || b["asset_cost_idr"] != 200000.0 || b["received_at"] != nil || b["outcome"] != nil {
		t.Fatalf("handover snapshot %v", snapshot)
	}
	f.call(f.returnsPath, "GET", env.otherToken, "", nil, 403)
	f.call(f.returnsPath, "POST", env.cashToken, "return", receiptBody("B"), 403)
	f.call(f.returnsPath, "POST", env.mgrToken, "", receiptBody("B"), 400)
	for _, outcome := range []string{"returned", "damaged", "lost"} {
		f.call("/workspaces/"+env.wsA+"/rental/contracts/"+f.draftID+"/return", "POST", env.ownerToken, "legacy-"+outcome, map[string]string{"outcome": outcome}, 409)
	}

	previous := f.previousCourierDay()
	revokeEntitlement(t, env.boot, env.wsA, "rental.basic")
	f.roster(2, items, 403)
	f.call(f.returnsPath, "GET", env.mgrToken, "", nil, 200)
	f.post("duplicate-code", receiptBody("B", "B"), 400)
	f.post("unknown", receiptBody("absent"), 400)
	shipping := map[string]any{"item_codes": []string{"T", "B"}, "method": "shipping", "outcome": "damaged"}
	f.post("parts", shipping, 400)
	for _, bad := range []string{"0000-01-01", "2001-01-01", "9999-12-31", "2026-02-30"} {
		shipping["courier_handover_date"] = bad
		f.post("parts", shipping, 400)
	}
	shipping["courier_handover_date"] = previous
	partial := f.post("parts", shipping, 200)
	b = f.resultItem(partial, "B")
	received, err := time.Parse(time.RFC3339Nano, fmt.Sprint(b["received_at"]))
	if err != nil || b["resolved_at"] != b["received_at"] || b["effective_date"] != previous ||
		b["outcome"] != "damaged" || received.In(time.FixedZone("WIB", 7*3600)).Format(time.DateOnly) <= previous {
		t.Fatalf("partial courier receipt %v", b)
	}
	if f.resultItem(partial, "S")["resolved_at"] != nil {
		t.Fatal("unselected item resolved")
	}
	shipping["item_codes"] = []string{"B", "T"}
	if replay := f.post("parts", shipping, 200); !reflect.DeepEqual(partial, replay) {
		t.Fatalf("reordered replay changed the receipt: %v", replay)
	}
	f.post("parts", receiptBody("S"), 409)
	f.post("overlap", receiptBody("B", "S"), 409)
	f.assertCounts(1, 2, 0, "rental_loss_declared")
	f.assertParent("out", "ready")
	lost := map[string]any{"item_codes": []string{"S"}, "outcome": "lost", "method": "shipping"}
	f.post("loss", lost, 400)
	delete(lost, "method")
	final := f.post("loss", lost, 200)
	last := f.resultItem(final, "S")
	if last["outcome"] != "lost" || last["resolved_at"] == nil || last["received_at"] != nil || last["effective_date"] != nil {
		t.Fatalf("declared loss: %v", last)
	}
	if replay := f.post("parts", shipping, 200); !reflect.DeepEqual(final, replay) {
		t.Fatal("could not replay partial receipt after terminal resolution")
	}
	f.assertParent("lost", "lost")
	f.assertCounts(2, 3, 1, "rental_loss_declared")
}

func TestRentalComponentConcurrentReturns(t *testing.T) {
	f := newComponentFixture(t)
	f.roster(0, []assetComponent{{"A", "Atasan", 400000}, {"B", "Bros", 200000}}, 200)
	f.handOut()
	previous := f.previousCourierDay()
	type result struct {
		status int
		body   map[string]any
		err    error
	}
	results := make(chan result, 2)
	start := make(chan struct{})
	for i, code := range []string{"A", "B"} {
		go func() {
			body := receiptBody(code)
			if i == 1 {
				body["outcome"] = "damaged"
				body["method"] = "shipping"
				body["courier_handover_date"] = previous
			}
			<-start
			status, res, err := callDraftAPI(f.env.srv, "POST", f.returnsPath, f.env.mgrToken, []string{"close-" + code}, body)
			results <- result{status, res, err}
		}()
	}
	close(start)
	counts := map[int]int{}
	for range 2 {
		r := <-results
		if r.err != nil || r.status != 200 {
			t.Fatalf("concurrent receipt %d %v %v", r.status, r.body, r.err)
		}
		n := 0
		for _, code := range []string{"A", "B"} {
			if f.resultItem(r.body, code)["outcome"] != nil {
				n++
			}
		}
		counts[n]++
	}
	if counts[1] != 1 || counts[2] != 1 {
		t.Fatalf("unexpected partial/final counts %v", counts)
	}
	report := f.call(f.returnsPath, "GET", f.env.cashToken, "", nil, 200)
	shipped := f.resultItem(report, "B")
	received, err := time.Parse(time.RFC3339Nano, fmt.Sprint(shipped["received_at"]))
	if err != nil || report["courier_date_basis"] != "received" ||
		shipped["effective_date"] != received.In(time.FixedZone("WIB", 7*3600)).Format(time.DateOnly) || shipped["effective_date"] == previous {
		t.Fatalf("expected the physical receipt date to apply for this workspace: %v", shipped)
	}
	f.assertParent("damaged", "damaged")
	f.assertCounts(2, 2, 1, "rental_returned_damaged")
}

func TestRentalComponentAuditAndLegacy(t *testing.T) {
	t.Run("audit rollback", func(t *testing.T) {
		f := newComponentFixture(t)
		f.roster(0, []assetComponent{{"B", "Bros", 200000}}, 200)
		f.handOut()
		constraint := "qa_component_audit_" + f.env.wsA[:8]
		clear := func() {
			if _, err := f.env.boot.Exec("ALTER TABLE audit_events DROP CONSTRAINT IF EXISTS " + constraint); err != nil {
				t.Fatal(err)
			}
		}
		t.Cleanup(clear)
		for _, action := range []string{"rental_component_receipt_recorded", "rental_returned"} {
			_, err := f.env.boot.Exec(fmt.Sprintf("ALTER TABLE audit_events ADD CONSTRAINT %s CHECK (workspace_id <> '%s'::uuid OR action <> '%s') NOT VALID", constraint, f.env.wsA, action))
			if err != nil {
				t.Fatal(err)
			}
			f.post("all", receiptBody("B"), 500)
			f.assertParent("out", "ready")
			f.assertCounts(0, 0, 0, "rental_returned")
			clear()
		}
		f.post("all", receiptBody("B"), 200)
		f.assertParent("returned", "ready")
		f.assertCounts(1, 1, 1, "rental_returned")
	})
	t.Run("existing custody without a roster", func(t *testing.T) {
		f := newComponentFixture(t)
		f.handOut()
		f.roster(0, []assetComponent{{"NEW", "Added later", 0}}, 200)
		reply := f.call(f.returnsPath, "GET", f.env.ownerToken, "", nil, 200)
		if reply["courier_date_basis"] != "received" || len(reply["items"].([]any)) != 0 {
			t.Fatalf("single-asset custody gained a snapshot: %v", reply)
		}
		f.post("new", receiptBody("NEW"), 409)
		f.call("/workspaces/"+f.env.wsA+"/rental/contracts/"+f.draftID+"/return", "POST", f.env.ownerToken, "legacy", map[string]string{"outcome": "damaged"}, http.StatusOK)
		f.assertParent("damaged", "damaged")
		f.assertCounts(0, 0, 1, "rental_returned_damaged")
	})
}
