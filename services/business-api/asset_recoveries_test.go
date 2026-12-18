package main

import (
	"encoding/json"
	"os"
	"testing"
	"time"
)

func TestAssetRecovery(t *testing.T) {
	env := setupCustody(t)
	ws := env.wsA
	lost := seedCustodyRefs(t, env, "LOST-R", "rec-l", 3*time.Second, 6*time.Second, 15*time.Second)
	damaged := seedCustodyRefs(t, env, "DAMAGED-R", "rec-d", 3*time.Second, 6*time.Second, 50*time.Hour)
	start := lost.ends.Add(time.Second)
	c, second := createDraft(t, env.srv, ws, env.ownerToken, "next-draft", draftBody(lost.custID, lost.itemID, start.UTC().Format(time.RFC3339Nano), lost.ends.Add(24*time.Hour).UTC().Format(time.RFC3339Nano)))
	if c != 201 {
		t.Fatal(c, second)
	}
	draft := second["id"].(string)
	c, quote := getQuote(t, env.srv, ws, draft, env.ownerToken)
	if c != 200 {
		t.Fatal(c, quote)
	}
	if c, v := acceptPrice(t, env.srv, ws, draft, env.ownerToken, "next-price", acceptBody(lost.priceID, quote["total_minor"].(string))); c != 201 {
		t.Fatal(c, v)
	}
	hold, _ := seedHold(t, env, draft, lost.assetID, "next-hold")
	waitUntil(t, env.boot, damaged.starts)
	clearHistory := func() {
		if _, err := env.boot.Exec("DELETE FROM asset_recoveries WHERE workspace_id=$1", ws); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(clearHistory)
	for _, ref := range []custodyRefs{lost, damaged} {
		outcome := "lost"
		if ref.assetID == damaged.assetID {
			outcome = "damaged"
		}
		if c, v := handover(t, env.srv, ws, ref.draftID, env.ownerToken, "out-"+outcome, handoverBody(ref.assetID, ref.holdID)); c != 201 {
			t.Fatal(c, v)
		}
		if c, v := returnCustodyOutcome(t, env.srv, ws, ref.draftID, env.ownerToken, "in-"+outcome, outcome); c != 200 {
			t.Fatal(c, v)
		}
		path := "/workspaces/" + ws + "/assets/" + ref.assetID + "/recoveries"
		get := func(token string) map[string]any {
			t.Helper()
			c, v := doJSON(t, env.srv, "GET", path, token, nil)
			if c != 200 {
				t.Fatal(c, v)
			}
			return v
		}
		post := func(token, draft string, want int) {
			t.Helper()
			c, v := doJSON(t, env.srv, "POST", path, token, map[string]string{"rental_contract_id": draft, "note": "Inspected"})
			if c != want {
				t.Fatal(c, v, want)
			}
		}
		if v := get(env.ownerToken); v["condition"] != outcome || v["can_recover"] != true || v["rental_contract_id"] != ref.draftID {
			t.Fatal(v)
		}
		if get(env.mgrToken)["can_recover"] != false {
			t.Fatal("manager")
		}
		if c, _ := doJSON(t, env.srv, "GET", path, env.otherToken, nil); c != 403 {
			t.Fatal(c)
		}
		available := func(want bool) {
			t.Helper()
			c, v := getAvailability(t, env.srv, ws, ref.assetID, env.ownerToken, availQuery(ref.starts.Format(time.RFC3339Nano), ref.ends.Format(time.RFC3339Nano)))
			if c != 200 || v["available"] != want {
				t.Fatal(c, v, want)
			}
		}
		available(false)
		post(env.mgrToken, ref.draftID, 403)
		post(env.ownerToken, ref.assetID, 409)
		post(env.ownerToken, ref.draftID, 200)
		post(env.ownerToken, ref.draftID, 409)
		available(true)
		v := get(env.ownerToken)
		entry := v["history"].([]any)[0].(map[string]any)
		if v["condition"] != "ready" || entry["note"] != "Inspected" || entry["status"] != outcome || entry["recorded_at"] == nil {
			t.Fatal(v)
		}
		if c, v := getCustody(t, env.srv, ws, ref.draftID, env.ownerToken); c != 200 || v["status"] != outcome {
			t.Fatal(c, v)
		}
	}
	var n int
	if err := env.boot.QueryRow("SELECT count(*) FROM audit_events WHERE workspace_id=$1 AND action='asset_recovered'", ws).Scan(&n); err != nil || n != 2 {
		t.Fatal(err, n)
	}
	// A retry for a previous loss must not clear a second loss of the same unit.
	waitUntil(t, env.boot, start)
	if c, v := handover(t, env.srv, ws, draft, env.ownerToken, "next-out", handoverBody(lost.assetID, hold)); c != 201 {
		t.Fatal(c, v)
	}
	if c, v := returnCustodyOutcome(t, env.srv, ws, draft, env.ownerToken, "next-loss", "lost"); c != 200 {
		t.Fatal(c, v)
	}
	path := "/workspaces/" + ws + "/assets/" + lost.assetID + "/recoveries"
	if c, v := doJSON(t, env.srv, "POST", path, env.ownerToken, map[string]string{"rental_contract_id": lost.draftID, "note": "Old request"}); c != 409 {
		t.Fatal(c, v)
	}
	if state, _ := readAssetCondition(t, env.boot, ws, lost.assetID); state != "lost" {
		t.Fatal(state)
	}
	t.Run("restore inspections", func(t *testing.T) {
		if os.Getenv("UMNIA_WORKSPACE_BACKUP_DATABASE_URL") == "" {
			t.Skip("archive login required")
		}
		t.Setenv("UMNIA_WORKSPACE_BACKUP_KEY", "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=")
		call := archiveTestClient(t, env)
		snap := call(ws, "rental.basic", "export", env.ownerToken, "", nil, 200)
		// Pre-036 signed rental backups ended at exchanges.
		var old archiveEnvelope
		var tables []archiveTable
		if json.Unmarshal(snap, &old) != nil || json.Unmarshal(old.Snapshot, &tables) != nil || tables[len(tables)-4].Name != "asset_recoveries" {
			t.Fatal("archive")
		}
		old.Snapshot, _ = json.Marshal(tables[:len(tables)-4])
		old.Signature = archiveSignature(make([]byte, 32), old)
		legacy, _ := json.Marshal(old)
		call(ws, "rental.basic", "preview", env.ownerToken, "", legacy, 200)
		clearHistory()
		var report archiveReport
		if err := json.Unmarshal(call(ws, "rental.basic", "preview", env.ownerToken, "", snap, 200), &report); err != nil || report.Missing != 2 {
			t.Fatal(report, err)
		}
		call(ws, "rental.basic", "restore", env.ownerToken, report.Plan, snap, 200)
		if state, _ := readAssetCondition(t, env.boot, ws, lost.assetID); state != "lost" {
			t.Fatal(state)
		}
		if err := env.boot.QueryRow("SELECT count(*) FROM asset_recoveries WHERE workspace_id=$1", ws).Scan(&n); err != nil || n != 2 {
			t.Fatal(err, n)
		}
	})
}
