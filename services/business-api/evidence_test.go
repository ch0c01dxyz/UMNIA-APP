package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/png"
	"io"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"testing"
)

func TestCorrectionEvidence(t *testing.T) {
	env := setupPayments(t)
	ws, owner, mgr := env.wsA, env.ownerToken, env.mgrToken
	t.Cleanup(func() {
		if _, err := env.boot.Exec("DELETE FROM correction_evidence WHERE workspace_id=$1", ws); err != nil {
			t.Error(err)
		}
	})
	draft, _, total := seedPaymentChainOn(t, env, ws, owner, "PROOF", "proof", "20000", 24)
	c, p := proposePayment(t, env.srv, ws, draft, mgr, "request", map[string]string{"amount_minor": total, "currency": "IDR", "method": "cash"})
	if c != 201 {
		t.Fatal(c, p)
	}
	c, p = approvePayment(t, env.srv, ws, draft, p["id"].(string), owner, "confirm")
	if c != 201 {
		t.Fatal(c, p)
	}
	payment := p["id"].(string)
	c, p = proposeReversal(t, env.srv, ws, draft, payment, mgr, "reverse", map[string]string{"reason": "Correction"})
	if c != 201 {
		t.Fatal(c, p)
	}
	proposal := p["id"].(string)
	path := "/workspaces/" + ws + "/reversal-proposals/" + proposal + "/evidence"
	call := func(token string, body any, want int, state string) map[string]any {
		t.Helper()
		method := "GET"
		if body != nil {
			method = "POST"
		}
		code, out := doJSON(t, env.srv, method, path, token, body)
		if code != want || state != "" && out["state"] != state || want >= 400 && out["png"] != nil {
			t.Fatalf("got %d %v %v want %d %s", code, out["state"], out["error"], want, state)
		}
		return out
	}
	proof := func(w int) map[string]string {
		var buf bytes.Buffer
		if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, w, 5))); err != nil {
			t.Fatal(err)
		}
		return map[string]string{"png": base64.StdEncoding.EncodeToString(buf.Bytes())}
	}
	upload := proof(6)
	endpoint := os.Getenv("UMNIA_EVIDENCE_ENDPOINT")
	t.Setenv("UMNIA_EVIDENCE_ENDPOINT", "")
	call(mgr, upload, 503, "")
	if os.Getenv("UMNIA_EVIDENCE_QA") != "1" {
		var mu sync.Mutex
		var data []byte
		srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			defer mu.Unlock()
			if r.Header.Get("Authorization") == "" {
				t.Error("unsigned")
			}
			switch r.Method {
			case "PUT":
				if r.Header.Get("If-None-Match") != "*" {
					t.Error("unsafe put")
				}
				if data != nil {
					w.WriteHeader(412)
					return
				}
				data, _ = io.ReadAll(r.Body)
			case "GET":
				if data == nil {
					w.WriteHeader(404)
					return
				}
				w.Write(data)
			case "DELETE":
				data = nil
				w.WriteHeader(204)
			default:
				t.Error("unexpected request")
			}
		}))
		defer srv.Close()
		prev := evidenceHTTP
		defer func() { evidenceHTTP = prev }()
		evidenceHTTP = srv.Client()
		endpoint = srv.URL
		t.Setenv("UMNIA_EVIDENCE_KEY", "qa")
		t.Setenv("UMNIA_EVIDENCE_SECRET", "qa")
	}
	t.Setenv("UMNIA_EVIDENCE_ENDPOINT", endpoint)
	if call(mgr, nil, 200, "empty")["can_upload"] != true {
		t.Fatal("author blocked")
	}
	call(owner, upload, 409, "")
	call(mgr, map[string]string{"png": "invalid"}, 400, "")
	call(mgr, proof(513), 400, "")
	if code, v := deactivateModule(t, env.srv, ws, "rental.basic", owner); code != 200 {
		t.Fatal(code, v)
	}
	first := call(mgr, upload, 201, "verified")
	call(mgr, upload, 200, "verified")
	if countBusinessAudits(t, env.boot, ws, "correction_evidence_added") != 1 || countBusinessAudits(t, env.boot, ws, "correction_evidence_publish_requested") != 1 {
		t.Fatal("incorrect upload audit")
	}
	t.Setenv("UMNIA_EVIDENCE_ENDPOINT", "")
	if call(owner, nil, 200, "offline")["png"] != first["png"] {
		t.Fatal("recovery unavailable")
	}
	t.Setenv("UMNIA_EVIDENCE_ENDPOINT", endpoint)
	call(mgr, proof(7), 409, "")
	call(env.cashToken, nil, 403, "")
	call(env.otherToken, nil, 403, "")
	if call(owner, nil, 200, "verified")["png"] != first["png"] {
		t.Fatal("owner view changed")
	}
	if c, v := approveReversal(t, env.srv, ws, draft, payment, proposal, owner, "undo"); c != 201 {
		t.Fatal(c, v)
	}
	call(owner, nil, 200, "verified")
	var id string
	if err := env.boot.QueryRow("SELECT object_id FROM correction_evidence WHERE workspace_id=$1 AND proposal_id=$2", ws, proposal).Scan(&id); err != nil {
		t.Fatal(err)
	}
	st, _ := configuredEvidenceStore()
	ctx := t.Context()
	if code, _, err := st.request(ctx, "DELETE", ws, id, nil); err != nil || code != 204 {
		t.Fatal(code, err)
	}
	defer st.request(ctx, "DELETE", ws, id, nil)
	if os.Getenv("UMNIA_WORKSPACE_BACKUP_DATABASE_URL") != "" {
		t.Setenv("UMNIA_WORKSPACE_BACKUP_KEY", "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=")
		archive := archiveTestClient(t, env)
		snap := archive(ws, "finance.basic", "export", owner, "", nil, 200)
		for _, scope := range []string{"all.data", "rental.basic", "core.data"} {
			body := archive(ws, scope, "export", owner, "", nil, 200)
			var envelope archiveEnvelope
			if err := json.Unmarshal(body, &envelope); err != nil {
				t.Fatal(err)
			}
			if bytes.Contains(envelope.Snapshot, []byte(first["sha256"].(string))) != (scope == "all.data") {
				t.Fatalf("wrong evidence scope %s", scope)
			}
		}
		if _, err := env.boot.Exec("DELETE FROM correction_evidence WHERE workspace_id=$1", ws); err != nil {
			t.Fatal(err)
		}
		call(mgr, upload, 409, "")
		var report archiveReport
		if err := json.Unmarshal(archive(ws, "finance.basic", "preview", owner, "", snap, 200), &report); err != nil || report.Missing != 1 || !report.CanRestore {
			t.Fatal(err, report)
		}
		archive(ws, "finance.basic", "restore", owner, report.Plan, snap, 200)

		t.Run("large evidence archive", func(t *testing.T) {
			archive := archiveTestClient(t, env)
			// Use real, poorly compressible PNGs so the envelope also exceeds 8 MiB.
			img := image.NewGray(image.Rect(0, 0, 340, 340))
			rng := rand.New(rand.NewPCG(42, 77))
			for i := range img.Pix {
				img.Pix[i] = byte(rng.Uint32())
			}
			var buf bytes.Buffer
			if err := png.Encode(&buf, img); err != nil {
				t.Fatal(err)
			}
			encoded := base64.StdEncoding.EncodeToString(buf.Bytes())
			add := func(n int) {
				_, err := env.boot.Exec(`WITH proposals AS (
                INSERT INTO rental_payment_reversal_proposals(workspace_id,rental_contract_id,payment_id,client_request_id,reason,proposed_by,proposed_at)
                SELECT workspace_id,rental_contract_id,payment_id,gen_random_uuid()::text,reason,proposed_by,proposed_at
                FROM rental_payment_reversal_proposals CROSS JOIN generate_series(1,$3::int) WHERE workspace_id=$1 AND id=$2
                RETURNING workspace_id,id,proposed_by)
                INSERT INTO correction_evidence(workspace_id,proposal_id,recorded_by,recovery_png,sha256)
                SELECT workspace_id,id,proposed_by,$4,encode(sha256(decode($4,'base64')),'hex') FROM proposals`, ws, proposal, n, encoded)
				if err != nil {
					t.Fatal(err)
				}
			}
			add(42)
			large := archive(ws, "all.data", "export", owner, "", nil, 200)
			if len(large) <= 8<<20 {
				t.Fatalf("fixture too small: %d", len(large))
			}
			if _, err := env.boot.Exec("DELETE FROM correction_evidence WHERE workspace_id=$1 AND proposal_id<>$2", ws, proposal); err != nil {
				t.Fatal(err)
			}
			var result archiveReport
			if err := json.Unmarshal(archive(ws, "all.data", "preview", owner, "", large, 200), &result); err != nil || result.Missing != 42 || !result.CanRestore {
				t.Fatal(err, result.Missing, result.Conflicts)
			}
			archive(ws, "all.data", "restore", owner, result.Plan, large, 200)
			var count int
			if err := env.boot.QueryRow("SELECT count(*) FROM correction_evidence WHERE workspace_id=$1 AND recovery_png=$2", ws, encoded).Scan(&count); err != nil || count != 42 {
				t.Fatal(err, count)
			}
			add(42)
			archive(ws, "finance.basic", "export", owner, "", nil, 413)
			archive(ws, "rental.basic", "export", owner, "", nil, 200)
		})
	}
	call(owner, nil, 200, "missing")
	publish := map[string]bool{"publish": true}
	call(env.cashToken, publish, 403, "")
	if call(owner, publish, 200, "verified")["sha256"] != first["sha256"] {
		t.Fatal("restore changed digest")
	}
	if code, _, err := st.request(ctx, "PUT", ws, id, []byte("different")); err != nil || code != 412 {
		t.Fatal("conditional write", code, err)
	}
	if code, _, err := st.request(ctx, "DELETE", ws, id, nil); err != nil || code != 204 {
		t.Fatal(code, err)
	}
	if code, _, err := st.request(ctx, "PUT", ws, id, []byte("different")); err != nil || code != 200 {
		t.Fatal(code, err)
	}
	call(owner, nil, 200, "mismatch")
	call(owner, publish, 200, "mismatch")
	if code, v := deactivateModule(t, env.srv, ws, "finance.basic", owner); code != 200 {
		t.Fatal(code, v)
	}
	call(owner, nil, 403, "")
	call(mgr, publish, 403, "")
}
