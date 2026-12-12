package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"testing"
)

func TestWorkspaceArchiveRestore(t *testing.T) {
	if os.Getenv("UMNIA_WORKSPACE_BACKUP_DATABASE_URL") == "" {
		t.Skip("archive QA database login required")
	}
	env := setupPayments(t)
	t.Setenv("UMNIA_WORKSPACE_BACKUP_KEY", "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=")
	call := func(ws, scope, action, token, plan string, body []byte, want int) []byte {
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
