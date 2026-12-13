package main

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestOwnerSimulationSnapshot(t *testing.T) {
	env := setupPayments(t)
	seedPaymentChainOn(t, env, env.wsA, env.ownerToken, "SIM", "snap", "12000", 24)
	path := "/workspaces/" + env.wsA + "/simulation-snapshot/"
	for _, token := range []string{env.mgrToken, env.otherToken} {
		if code, out := doJSON(t, env.srv, "GET", path+"rental.basic", token, nil); code != 403 {
			t.Fatal(code, out)
		}
	}
	code, out := doJSON(t, env.srv, "GET", path+"rental.basic", env.ownerToken, nil)
	if code != 200 {
		t.Fatal(code, out)
	}
	rows := out["items"].([]any)
	if len(rows) != 1 {
		t.Fatal(rows)
	}
	row := rows[0].(map[string]any)
	if len(row) != 3 || row["label"] != "Sewa 1" || row["quantity"] != float64(1) || row["unitPrice"] != float64(12000) {
		t.Fatal(row)
	}
	if code, out = doJSON(t, env.srv, "GET", path+"finance.basic", env.ownerToken, nil); code != 200 {
		t.Fatal(code, out)
	}
	if code, out = doJSON(t, env.srv, "GET", path+"inventory.basic", env.ownerToken, nil); code != 403 {
		t.Fatal(code, out)
	}
}

func TestSimulationExampleWorkspaceContext(t *testing.T) {
	env := setupPayments(t)
	seedPaymentChainOn(t, env, env.wsA, env.ownerToken, "PRIVATE-SKU", "ctx-a", "12783", 24)
	activateRentalOn(t, env, env.wsB, env.otherToken)
	t.Setenv("UMNIA_AI_ROUTER_KEY", "test")
	previous := sandboxHTTP
	t.Cleanup(func() { sandboxHTTP = previous })
	var prompt string
	sandboxHTTP = &http.Client{Transport: sandboxTestTransport(func(r *http.Request) (*http.Response, error) {
		body, _ := io.ReadAll(r.Body)
		var input struct{ Messages []struct{ Content string } }
		if err := json.Unmarshal(body, &input); err != nil || len(input.Messages) != 1 {
			t.Fatal("invalid router request")
		}
		prompt = input.Messages[0].Content
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"{\"items\":[{\"label\":\"Kamera\",\"quantity\":1,\"unitPrice\":15000}]}"}}]}`))}, nil
	})}
	for _, tt := range []struct {
		ws, token, band string
		contextual      bool
	}{
		{env.wsA, env.ownerToken, "Rata-rata nominal Rp10.000 hingga di bawah Rp100.000.", true},
		{env.wsB, env.otherToken, "Belum ada catatan rupiah.", true},
		{env.wsA, env.ownerToken, "", false},
	} {
		t.Setenv("UMNIA_AI_PILOT_WORKSPACE", tt.ws)
		code, out := doJSON(t, env.srv, "POST", "/workspaces/"+tt.ws+"/simulation-examples", tt.token, map[string]any{"module": "rental.basic", "workspace_context": tt.contextual})
		if code != 200 || out["workspace_id"] != tt.ws || out["module"] != "rental.basic" || out["baseline"] != tt.band {
			t.Fatal(code, out)
		}
		if strings.Contains(prompt, "kisaran acuan modul usaha") != tt.contextual || !strings.Contains(prompt, tt.band) {
			t.Fatal("incorrect context selection")
		}
		for _, private := range []string{env.wsA, env.wsB, env.ownerID, env.otherID, "12783", "PRIVATE-SKU", "Pelanggan Bayar", "Barang Bayar"} {
			if strings.Contains(prompt, private) {
				t.Fatal("router received individual record or identifier")
			}
		}
	}
	if _, err := env.boot.Exec(`DELETE FROM module_entitlements WHERE workspace_id=$1 AND module_id='rental.basic'`, env.wsA); err != nil {
		t.Fatal(err)
	}
	code, info := doJSON(t, env.srv, "GET", "/workspaces/"+env.wsA+"/ai-sandbox", env.ownerToken, nil)
	if code != 200 || info["workspace_id"] != env.wsA || info["workspace_name"] == "" {
		t.Fatal(code, info)
	}
	for _, m := range info["simulation_modules"].([]any) {
		if m == "rental.basic" {
			t.Fatal("revoked module listed", info)
		}
	}
	prompt = ""
	path := "/workspaces/" + env.wsA
	code, _ = doJSON(t, env.srv, "POST", path+"/simulation-examples", env.ownerToken, map[string]any{"module": "rental.basic", "workspace_context": true})
	if code != 403 || prompt != "" {
		t.Fatal("revoked entitlement reached router", code)
	}
	code, _ = doJSON(t, env.srv, "GET", path+"/simulation-snapshot/rental.basic", env.ownerToken, nil)
	if code != 403 {
		t.Fatal("revoked entitlement allowed workspace data", code)
	}
}

func TestSimulationAvailabilityAfterOwnerDeactivation(t *testing.T) {
	env := setupActivation(t, nil)
	path := "/workspaces/" + env.wsA
	activateRentalOn(t, env, env.wsA, env.ownerToken)
	check := func(token string, wantActive, owner, invite bool) {
		t.Helper()
		code, info := doJSON(t, env.srv, "GET", path+"/ai-sandbox", token, nil)
		if code != 200 || info["owner"] != owner || info["can_invite_members"] != invite {
			t.Fatalf("unexpected training access: %d %v", code, info)
		}
		active := false
		for _, module := range info["simulation_modules"].([]any) {
			if module == "rental.basic" {
				active = true
			}
		}
		if active != wantActive {
			t.Fatalf("rental availability = %t, want %t", active, wantActive)
		}
	}
	check(env.ownerToken, true, true, true)
	if code, out := deactivateModule(t, env.srv, env.wsA, "rental.basic", env.ownerToken); code != 200 {
		t.Fatal(code, out)
	}
	check(env.ownerToken, false, true, true)
	check(env.mgrToken, false, false, true)
	check(env.cashToken, false, false, false)
	if code, out := doJSON(t, env.srv, "GET", path+"/simulation-snapshot/rental.basic", env.ownerToken, nil); code != 403 {
		t.Fatal(code, out)
	}
	if code, out := doJSON(t, env.srv, "POST", path+"/simulation-examples", env.ownerToken, map[string]any{"module": "rental.basic"}); code != 403 {
		t.Fatal(code, out)
	}
	if code, out := activateModule(t, env.srv, env.wsA, "rental.basic", env.ownerToken, "0.1.0"); code != 200 {
		t.Fatal(code, out)
	}
	check(env.ownerToken, true, true, true)
	if code, out := doJSON(t, env.srv, "GET", path+"/simulation-snapshot/rental.basic", env.ownerToken, nil); code != 200 {
		t.Fatal(code, out)
	}
}
