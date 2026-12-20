package main

import (
	"encoding/base64"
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
	var endpoint string
	sandboxHTTP = &http.Client{Transport: sandboxTestTransport(func(r *http.Request) (*http.Response, error) {
		raw, _ := io.ReadAll(r.Body)
		endpoint = r.URL.String()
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

	if _, err := env.boot.Exec(`INSERT INTO finance_expenses(workspace_id,recorded_by,request_key,amount_minor,reason,category)
		VALUES ($1,$2,gen_random_uuid(),7000,'Private expense memo','transport')`, env.wsA, env.ownerID); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := env.boot.Exec("DELETE FROM finance_expenses WHERE workspace_id=$1", env.wsA); err != nil {
			t.Error(err)
		}
	})
	scenario := map[string]any{"through": "2024-02", "income_minor": "100000", "expense_minor": "70000", "income_change": 10, "expense_change": -10}
	req := map[string]any{"message": "simulation", "scenario": scenario, "history": []string{"Private prior question"}}
	check("POST", route, env.mgrToken, req, 403)
	scenario["income_change"] = 101
	check("POST", route, env.ownerToken, req, 400)
	scenario["income_change"] = 10
	scenario["through"] = "9999-12"
	check("POST", route, env.ownerToken, req, 400)
	scenario["through"] = "2024-02"
	check("POST", route, env.ownerToken, req, 200)
	if json.Unmarshal([]byte(prompts[len(prompts)-1]), &payload) != nil {
		t.Fatal("invalid scenario")
	}
	prompt := payload.Messages[0].Content
	if len(payload.Messages) != 2 || !strings.Contains(prompt, `"proyeksi_hasil_IDR":"23500"`) || strings.Contains(prompt, "rincian_20_kontrak") || strings.Contains(prompt, "Private") || strings.Contains(prompt, "hasil_bersih_IDR") {
		t.Fatal("incorrect projection or unrelated context")
	}
	health := map[string]string{"message": "Tinjau kesehatan keuangan bulan ini. Jelaskan laba atau rugi, kas, utang, piutang, kategori pengeluaran dan sisa anggaran. Apa yang perlu saya periksa?"}
	check("POST", route, env.mgrToken, health, 200)
	if strings.Contains(prompts[len(prompts)-1], "biaya_per_kategori_IDR") {
		t.Fatal("manager health leak")
	}
	if check("POST", route, env.ownerToken, health, 200)["receivables"] != false {
		t.Fatal("financial health replaced with rental report")
	}
	if json.Unmarshal([]byte(prompts[len(prompts)-1]), &payload) != nil {
		t.Fatal("invalid health prompt")
	}
	summary := payload.Messages[0].Content
	if !strings.Contains(summary, `"transport":"7000"`) || !strings.Contains(summary, "Belum ditetapkan") || strings.Contains(summary, "Private expense memo") || strings.Contains(summary, "rincian_20_kontrak_terbaru") {
		t.Fatal("unexpected health data")
	}
	loss := map[string]string{"message": "Mengapa saya rugi bulan ini?"}
	check("POST", route, env.mgrToken, loss, 200)
	if strings.Contains(prompts[len(prompts)-1], chatProfit) || strings.Contains(prompts[len(prompts)-1], "hasil_bersih_IDR") {
		t.Fatal("manager received owner financial data")
	}
	check("POST", route, env.ownerToken, loss, 200)
	if json.Unmarshal([]byte(prompts[len(prompts)-1]), &payload) != nil {
		t.Fatal("invalid prompt")
	}
	system := payload.Messages[0].Content
	if !strings.Contains(system, `"hasil_bersih_IDR":"-7000"`) || !strings.Contains(system, `"status":"Rugi"`) || strings.Contains(system, "Private expense memo") {
		t.Fatal("incorrect monthly loss or leaked expense memo")
	}
	check("POST", route, env.ownerToken, body, 200)
	if strings.Contains(prompts[len(prompts)-1], "hasil_bersih_IDR") {
		t.Fatal("unrelated question sent monthly figures")
	}
	due := map[string]string{"message": "Berapa tunggakan sewa yang jatuh tempo?"}
	for _, tc := range []struct {
		token   string
		allowed bool
	}{{env.ownerToken, true}, {env.mgrToken, false}, {env.cashToken, false}} {
		before := len(prompts)
		reply := check("POST", route, tc.token, due, 200)
		if !tc.allowed {
			if len(prompts) != before || !strings.Contains(reply["answer"].(string), "Pemilik") || reply["proposal"] != nil {
				t.Fatal("restricted report question reached the model or produced an action")
			}
		} else if len(prompts) != before+1 || strings.Contains(prompts[before], chatFinance) || !strings.Contains(prompts[before], "jatuh_tempo_IDR") {
			t.Fatal("report must use the receivables totals only")
		}
		if reply["receivables"] != tc.allowed || reply["rentals"] != nil {
			t.Fatal("unexpected report access or rental details")
		}
	}
	previousQuestions := []string{due["message"]}
	for _, question := range []string{"Buat laporan sisa pembayaran", "Berapa totalnya?"} {
		count := len(prompts)
		response := check("POST", route, env.mgrToken, map[string]any{"message": question, "history": previousQuestions}, 200)
		if len(prompts) != count || response["proposal"] != nil || response["receivables"] != false {
			t.Fatal("collection question triggered a model call or proposal")
		}
	}
	check("POST", route, env.mgrToken, map[string]any{"message": "Lihat kontrak sewa", "history": previousQuestions}, 200)
	if strings.Contains(prompts[len(prompts)-1], due["message"]) || !strings.Contains(prompts[len(prompts)-1], "Lihat kontrak sewa") {
		t.Fatal("restricted history reused")
	}
	t.Setenv("UMNIA_BYOK_MASTER_KEY", base64.StdEncoding.EncodeToString(make([]byte, 32)))
	settings := "/workspaces/" + env.wsA + "/ai-settings"
	check("PUT", settings, env.ownerToken, map[string]string{"mode": "byok", "provider": "deepseek", "api_key": "sk-test-key-123456789", "model": "deepseek-chat"}, 200)
	direct := check("GET", route, env.ownerToken, nil, 200)["route"]
	before := len(prompts)
	check("POST", route, env.mgrToken, map[string]any{"message": "Berapa sisa pembayaran?", "route": direct}, 200)
	if len(prompts) != before {
		t.Fatal("restricted question reached BYOK")
	}
	answer := check("POST", route, env.ownerToken, map[string]any{"message": due["message"], "route": direct}, 200)
	last := prompts[len(prompts)-1]
	if endpoint != providerEndpoints["deepseek"] || answer["receivables"] != true || !strings.Contains(last, "jatuh_tempo_IDR") || strings.Contains(last, "Pelanggan Rental") || strings.Contains(last, "Private expense memo") {
		t.Fatal("direct provider must only see the authorized summary")
	}
	check("PUT", settings, env.ownerToken, map[string]string{"mode": "managed"}, 200)
	during = func() { revokeEntitlement(t, env.boot, env.wsA, "finance.basic") }
	check("POST", route, env.ownerToken, loss, 403)
	during = nil
	check("POST", route, env.ownerToken, loss, 200)
	if strings.Contains(prompts[len(prompts)-1], chatProfit) {
		t.Fatal("revoked finance data sent to gateway")
	}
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
	for message, want := range map[string]string{"Tambahkan barang bernama Tripod dengan SKU TRI": "item", "Catat pembayaran sewa": "payment", "Catat pembayaran sisa tagihan": "payment", "Buat laporan sisa pembayaran": "", "Bagaimana cara menambah tarif?": "", "Terima pengembalian unit": "return", "Tampilkan rincian sewa dan ekspor Excel": ""} {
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
