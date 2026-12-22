package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"slices"
	"testing"
	"time"
)

func TestWorkspaceArchiveLimits(t *testing.T) {
	for _, scope := range []string{"finance.basic", "finance.advanced", "all.data", "rental.basic", "core.data", "inventory.basic"} {
		snapshot, request := archiveLimits(scope)
		if (snapshot > archiveMaxData) != slices.Contains(archiveScope(scope), "correction_evidence") || base64.StdEncoding.EncodedLen(snapshot)+1024 > request {
			t.Fatal(scope, snapshot, request)
		}
	}
	for _, tc := range []struct {
		table string
		max   int
	}{{"correction_evidence", archiveMaxEvidence}, {"finance_expenses", archiveMaxData}} {
		var budget archiveBudget
		if budget.add(tc.table, tc.max) != nil || !errors.Is(budget.add(tc.table, 1), errArchiveSize) {
			t.Fatal(tc.table)
		}
	}
	budget := archiveBudget{rows: archiveMaxRows - 1}
	if budget.add("correction_evidence", 1) != nil || budget.add("parties", 1) != errArchiveSize {
		t.Fatal("row cap must span both allowances")
	}
	if checkArchiveSize(nil, archiveMaxData+1) != errArchiveSize {
		t.Fatal("non-image data exceeded allowance")
	}
}

func TestWorkspaceArchiveRestore(t *testing.T) {
	if os.Getenv("UMNIA_WORKSPACE_BACKUP_DATABASE_URL") == "" {
		t.Skip("archive QA database login required")
	}
	env := setupPayments(t)
	t.Setenv("UMNIA_WORKSPACE_BACKUP_KEY", "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=")
	call := archiveTestClient(t, env)
	makeCustomer := func(name string) string {
		t.Helper()
		code, row := createCustomer(t, env.srv, env.wsA, env.ownerToken, map[string]string{"display_name": name})
		if code != 201 {
			t.Fatal(code)
		}
		return row["id"].(string)
	}
	a, b := makeCustomer("Satu"), makeCustomer("Dua")
	for _, scope := range []string{"finance.basic", "inventory.basic", "rental.basic", "all.data"} {
		call(env.wsA, scope, "export", env.ownerToken, "", nil, 200)
	}
	snap := call(env.wsA, "core.data", "export", env.ownerToken, "", nil, 200)
	call(env.wsA, "core.data", "export", env.mgrToken, "", nil, 403)
	call(env.wsB, "core.data", "preview", env.otherToken, "", snap, 400)
	var bad archiveEnvelope
	if err := json.Unmarshal(snap, &bad); err != nil {
		t.Fatal(err)
	}
	bad.Created += "x"
	damaged, _ := json.Marshal(bad)
	call(env.wsA, "core.data", "preview", env.ownerToken, "", damaged, 400)
	later := makeCustomer("Transaksi baru")
	remove := func(id string) {
		t.Helper()
		if _, err := env.boot.Exec("DELETE FROM parties WHERE workspace_id=$1 AND id=$2", env.wsA, id); err != nil {
			t.Fatal(err)
		}
	}
	preview := func() archiveReport {
		t.Helper()
		var r archiveReport
		if err := json.Unmarshal(call(env.wsA, "core.data", "preview", env.ownerToken, "", snap, 200), &r); err != nil {
			t.Fatal(err)
		}
		return r
	}
	remove(a)
	first := preview()
	if first.Missing != 1 || !first.CanRestore || first.Plan == "" {
		t.Fatalf("preview %+v", first)
	}
	remove(b)
	call(env.wsA, "core.data", "restore", env.ownerToken, first.Plan, snap, 409)
	next := preview()
	if next.Missing != 2 {
		t.Fatal(next)
	}
	call(env.wsA, "core.data", "restore", env.ownerToken, next.Plan, snap, 200)
	replay := preview()
	if replay.Missing != 0 || replay.Unchanged != 2 {
		t.Fatal(replay)
	}
	call(env.wsA, "core.data", "restore", env.ownerToken, replay.Plan, snap, 200)
	remove(a)
	if _, err := env.boot.Exec("UPDATE parties SET display_name='Sudah diubah' WHERE workspace_id=$1 AND id=$2", env.wsA, b); err != nil {
		t.Fatal(err)
	}
	conflict := preview()
	if conflict.Conflicts != 1 || conflict.CanRestore {
		t.Fatal(conflict)
	}
	call(env.wsA, "core.data", "restore", env.ownerToken, conflict.Plan, snap, 409)
	var kept, overwritten bool
	if err := env.boot.QueryRow("SELECT EXISTS(SELECT FROM parties WHERE id=$1),EXISTS(SELECT FROM parties WHERE id=$2)", later, a).Scan(&kept, &overwritten); err != nil || !kept || overwritten {
		t.Fatalf("unexpected final state %v %v %v", kept, overwritten, err)
	}

	draft, _, total := seedPaymentChain(t, env, "ARCH-PAY", "archive-pay")
	code, proposal := proposePayment(t, env.srv, env.wsA, draft, env.ownerToken, "archive-p", map[string]string{
		"amount_minor": total, "currency": "IDR", "method": "cash",
	})
	if code != http.StatusCreated {
		t.Fatal(code, proposal)
	}
	code, payment := approvePayment(t, env.srv, env.wsA, draft, proposal["id"].(string), env.ownerToken, "archive-a")
	if code != http.StatusCreated {
		t.Fatal(code, payment)
	}
	finance := call(env.wsA, "finance.basic", "export", env.ownerToken, "", nil, 200)
	if _, err := env.boot.Exec("DELETE FROM rental_payments WHERE workspace_id=$1 AND id=$2", env.wsA, payment["id"]); err != nil {
		t.Fatal(err)
	}
	var recovery archiveReport
	if err := json.Unmarshal(call(env.wsA, "finance.basic", "preview", env.ownerToken, "", finance, 200), &recovery); err != nil || recovery.Missing != 1 || !recovery.CanRestore {
		t.Fatalf("payment preview: %+v error %v", recovery, err)
	}
	call(env.wsA, "finance.basic", "restore", env.ownerToken, recovery.Plan, finance, 200)
	if _, paid, outstanding := totalsFromGET(t, env, draft); paid != total || outstanding != "0" {
		t.Fatalf("restored payment: paid=%s outstanding=%s", paid, outstanding)
	}
}

func archiveTestPreview(t *testing.T, env *activationEnv, scope string, data []byte) archiveReport {
	t.Helper()
	var report archiveReport
	raw := archiveTestClient(t, env)(env.wsA, scope, "preview", env.ownerToken, "", data, 200)
	if err := json.Unmarshal(raw, &report); err != nil {
		t.Fatal(err)
	}
	return report
}

func archiveTestClient(t *testing.T, env *activationEnv) func(string, string, string, string, string, []byte, int) []byte {
	t.Helper()
	return func(ws, scope, action, token, plan string, body []byte, want int) []byte {
		t.Helper()
		req, err := http.NewRequest("POST", env.srv.URL+"/workspaces/"+ws+"/backup/"+scope+"/"+action, bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("X-Restore-Plan", plan)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		data, err := io.ReadAll(res.Body)
		if err != nil {
			t.Fatal(err)
		}
		if res.StatusCode != want {
			t.Fatalf("%s: got %d want %d: %.200s", action, res.StatusCode, want, data)
		}
		return data
	}
}

func TestWorkspaceArchiveTracking(t *testing.T) {
	if os.Getenv("UMNIA_WORKSPACE_BACKUP_DATABASE_URL") == "" {
		t.Skip("archive QA database login required")
	}
	env := setupAsset(t)
	t.Setenv("UMNIA_WORKSPACE_BACKUP_KEY", "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=")
	call := archiveTestClient(t, env)
	_, item := createCatalogItem(t, env.srv, env.wsA, env.ownerToken, map[string]string{"sku": "ARCH-STOCK", "name": "Asset", "unit": "pcs"})
	id := item["id"].(string)
	t.Cleanup(func() {
		if _, err := env.boot.Exec("DELETE FROM inventory_items WHERE workspace_id=$1", env.wsA); err != nil {
			t.Error(err)
		}
	})
	exec := func(query string) {
		t.Helper()
		if _, err := env.boot.Exec(query, env.wsA, id); err != nil {
			t.Fatal(err)
		}
	}
	const insertStock = "INSERT INTO inventory_items(workspace_id,catalog_item_id,unit) VALUES ($1,$2,'pcs')"
	const insertAsset = "INSERT INTO physical_assets(workspace_id,catalog_item_id,serial) VALUES ($1,$2,'archive-asset')"
	exec(insertStock)
	stock := call(env.wsA, "inventory.basic", "export", env.ownerToken, "", nil, 200)
	exec("DELETE FROM inventory_items WHERE workspace_id=$1 AND catalog_item_id=$2")
	assertConflict := func(scope string, snap []byte) {
		t.Helper()
		var report archiveReport
		if err := json.Unmarshal(call(env.wsA, scope, "preview", env.ownerToken, "", snap, 200), &report); err != nil {
			t.Fatal(err)
		}
		if report.Conflicts != 1 || report.CanRestore {
			t.Fatal(report)
		}
		call(env.wsA, scope, "restore", env.ownerToken, report.Plan, snap, 409)
	}
	exec(insertAsset)
	assertConflict("inventory.basic", stock)
	assets := call(env.wsA, "rental.basic", "export", env.ownerToken, "", nil, 200)
	exec("DELETE FROM physical_assets WHERE workspace_id=$1 AND catalog_item_id=$2")
	var before archiveReport
	if err := json.Unmarshal(call(env.wsA, "rental.basic", "preview", env.ownerToken, "", assets, 200), &before); err != nil || !before.CanRestore || before.Missing != 1 {
		t.Fatalf("initial plan %+v %v", before, err)
	}
	writer, err := env.boot.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Rollback()
	if _, err := writer.Exec(insertStock, env.wsA, id); err != nil {
		t.Fatal(err)
	}
	// Commit the classification only after the restore is actually waiting for it.
	var holderPID int
	if err := writer.QueryRow("SELECT pg_backend_pid()").Scan(&holderPID); err != nil {
		t.Fatal(err)
	}
	committed := make(chan error, 1)
	go func() {
		deadline := time.Now().Add(4 * time.Second)
		for time.Now().Before(deadline) {
			var waiting bool
			err := env.boot.QueryRow("SELECT EXISTS(SELECT FROM pg_stat_activity WHERE usename='umnia_workspace_archive' AND $1=ANY(pg_blocking_pids(pid)))", holderPID).Scan(&waiting)
			if err != nil {
				committed <- err
				return
			}
			if waiting {
				committed <- writer.Commit()
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		writer.Rollback()
		committed <- errors.New("restore did not wait for the stock writer")
	}()
	call(env.wsA, "rental.basic", "restore", env.ownerToken, before.Plan, assets, 409)
	if err := <-committed; err != nil {
		t.Fatal(err)
	}
	assertConflict("rental.basic", assets)
	var stockCount, assetCount int
	if err := env.boot.QueryRow("SELECT (SELECT count(*) FROM inventory_items WHERE workspace_id=$1),(SELECT count(*) FROM physical_assets WHERE workspace_id=$1)", env.wsA).Scan(&stockCount, &assetCount); err != nil || stockCount != 1 || assetCount != 0 {
		t.Fatalf("final tracking %d %d %v", stockCount, assetCount, err)
	}
}
