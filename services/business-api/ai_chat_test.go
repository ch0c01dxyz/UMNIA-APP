package main

import (
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
)

func TestWorkspaceChatScope(t *testing.T) {
	env := setupRental(t)
	t.Setenv("UMNIA_AI_ROUTER_KEY", "fixture")
	t.Setenv("UMNIA_AI_PILOT_WORKSPACE", env.wsB)
	route := "/workspaces/" + env.wsA + "/ai-chat"
	body := map[string]any{"message": "Berapa kontrak saya? uji@contoh.id", "history": []string{"Tolong lihat pengaturan."}}
	check := func(method, path, token string, input any, want int) map[string]any {
		t.Helper()
		status, b := doJSON(t, env.srv, method, path, token, input)
		if status != want {
			t.Fatalf("%s got %d want %d: %v", method, status, want, b)
		}
		return b
	}
	check("POST", route, "", body, 401)
	check("POST", route, env.otherToken, body, 403)
	check("POST", route, env.ownerToken, map[string]string{"message": "x", "workspace_id": env.wsB}, 400)
	check("POST", route, env.ownerToken, map[string]any{"message": "x", "history": []string{"a", "b", "c", "d", "e"}}, 400)
	noModules := check("GET", route, env.ownerToken, nil, 200)
	if len(noModules["sources"].([]any)) != 0 || noModules["configured"] != true {
		t.Fatal(noModules)
	}
	activateRentalOn(t, env, env.wsA, env.ownerToken)
	activateFinance(t, env, env.wsA, env.ownerToken)
	available := check("GET", route, env.ownerToken, nil, 200)["sources"].([]any)
	if !slices.Contains(available, any(chatFees)) || !slices.Contains(available, any(chatFinance)) || slices.Contains(available, any(chatStock)) {
		t.Fatal(available)
	}
	cust, item := seedDraftRefs(t, env, "chat-scope")
	start, end := liveWindow()
	seedDraftForHold(t, env, cust, item, start, end)
	previous := sandboxHTTP
	defer func() { sandboxHTTP = previous }()
	var prompts []string
	var during func()
	sandboxHTTP = &http.Client{Transport: sandboxTestTransport(func(r *http.Request) (*http.Response, error) {
		raw, _ := io.ReadAll(r.Body)
		prompts = append(prompts, string(raw))
		if during != nil {
			during()
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"usage":{"prompt_tokens":25,"completion_tokens":3},"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"Belum ada kontrak."}}]}`))}, nil
	})}
	res := check("POST", route, env.mgrToken, body, 200)
	if res["answer"] != "Belum ada kontrak." || len(prompts) != 1 {
		t.Fatal(res)
	}
	models := check("GET", "/workspaces/"+env.wsA+"/ai-settings", env.ownerToken, nil, 200)["usage"].(map[string]any)["models"].([]any)
	if len(models) != 1 || models[0].(map[string]any)["input_tokens"] != float64(25) {
		t.Fatal(models)
	}
	rows := res["rentals"].([]any)
	if len(rows) != 1 {
		t.Fatal("missing contract details")
	}
	row := rows[0].(map[string]any)
	if row["customer"] != "Pelanggan Rental" || row["item"] != "Barang Rental" || row["amount"] != nil || row["status"] != "Draf" {
		t.Fatal("incorrect contract detail")
	}
	var payload struct {
		Messages []struct{ Role, Content string }
	}
	if json.Unmarshal([]byte(prompts[0]), &payload) != nil || len(payload.Messages) != 3 || payload.Messages[0].Role != "system" || payload.Messages[1].Content != "Tolong lihat pengaturan." {
		t.Fatal("incorrect chat context")
	}
	for _, value := range []string{env.wsA, env.wsB, env.mgrID, "Pelanggan Rental", "Barang Rental", "uji@contoh.id", chatFees, chatStock} {
		if strings.Contains(prompts[0], value) {
			t.Fatal("prompt exceeded manager scope")
		}
	}
	if !strings.Contains(prompts[0], "jumlah_kontrak") || !strings.Contains(prompts[0], chatFinance) {
		t.Fatal("missing live facts")
	}
	check("POST", route, env.cashToken, body, 200)
	during = func() { revokeEntitlement(t, env.boot, env.wsA, "rental.basic") }
	check("POST", route, env.ownerToken, body, 403)
	during = nil
	check("POST", route, env.ownerToken, body, 200)
	if strings.Contains(prompts[len(prompts)-1], "jumlah_kontrak") || strings.Contains(prompts[len(prompts)-1], chatFees) {
		t.Fatal("revoked data sent to gateway")
	}
	check("POST", "/workspaces/"+env.wsB+"/ai-chat", env.otherToken, body, 200)
	if strings.Contains(prompts[len(prompts)-1], chatFinance) {
		t.Fatal("workspace switch kept finance data")
	}
}

func TestChatTextBoundsAndRedaction(t *testing.T) {
	for _, bad := range []string{" ", "a\x00b", strings.Repeat("é", 1601)} {
		if _, ok := chatText(bad, 1600); ok {
			t.Fatal("malformed message accepted")
		}
	}
	if value, ok := chatText("Rp 62500000000", 1600); !ok || value != "Rp 62500000000" {
		t.Fatal("currency mistaken for telephone number")
	}
	masked, ok := chatText("email a@example.com, token=abcdef, sk-1234567890, PIN saya 654321, kata sandi saya adalah ujirahasia", 1600)
	if !ok || strings.Contains(masked, "example") || strings.Contains(masked, "abcdef") || strings.Contains(masked, "1234567890") || strings.Contains(masked, "654321") || strings.Contains(masked, "ujirahasia") {
		t.Fatal("sensitive text survived")
	}
}

func TestChatProposalAccess(t *testing.T) {
	for message, want := range map[string]string{"Tambahkan barang bernama Tripod dengan SKU TRI": "item", "Catat pembayaran sewa": "payment", "Bagaimana cara menambah tarif?": "", "Terima pengembalian unit": "return", "Tampilkan rincian sewa dan ekspor Excel": ""} {
		if got := explicitChatAction(message); got != want {
			t.Fatalf("explicitChatAction(%q)=%q, want %q", message, got, want)
		}
	}

	text, p, ok := parseChatReply([]byte(`{"answer":"Periksa formulir.","proposal":{"kind":"price","fields":{"amount":"10000","period":"day"}}}`))
	if !ok || text == "" || p == nil || p.Fields["amount"] != "10000" {
		t.Fatal("valid rate proposal was lost")
	}
	sources := []string{chatRental, chatFinance}
	if !proposalAllowed("payment", sources, true, false) || proposalAllowed("approve_payment", sources, true, false) || proposalAllowed("payment", []string{chatRental}, true, true) || proposalAllowed("customer", sources, false, true) || proposalAllowed("arbitrary_api", sources, true, true) {
		t.Fatal("invalid action scope")
	}
}
