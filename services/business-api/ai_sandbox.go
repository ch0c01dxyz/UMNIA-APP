package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"
)

type sandboxCase struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Description string `json:"description"`
}

var sandboxCases = []sandboxCase{
	{"camera", "Kamera akan diserahkan", "Dalam contoh ini, kamera sudah menyala. Pelanggan akan membawanya bersama baterai cadangan dan tas."},
	{"tent", "Tenda baru dikembalikan", "Dalam contoh ini, tenda kembali dalam keadaan basah. Satu kantong berisi tiang dan pasak belum diperiksa."},
}

var sandboxChecks = map[string]string{
	"accessories":  "Cocokkan kelengkapan dengan daftar barang.",
	"condition":    "Periksa kondisi barang bersama pelanggan.",
	"packing":      "Periksa cara penyimpanan dan pengemasan barang.",
	"instructions": "Tunjukkan cara memakai dan merawat barang kepada pelanggan.",
}

const defaultSandboxModel = "bansosmontera/glm-5.3-flash"

type managedSandbox struct {
	endpoint, key, model string
	meter                func(int64, int64)
}

var policyModel = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9._/-]{0,159}|[A-Za-z0-9._/-]{0,154}:free)$`)

// An optional host-installed export keeps the business service out of the Admin DB.
func applyRouterPolicy(path string, cfg *managedSandbox, port *string) bool {
	file, err := os.Open(path)
	if err != nil {
		return false
	}
	defer file.Close()
	var policy struct {
		Enabled bool   `json:"enabled"`
		BaseURL string `json:"base_url"`
		Model   string `json:"model"`
	}
	raw, err := io.ReadAll(io.LimitReader(file, 1025))
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err != nil || len(raw) > 1024 || decoder.Decode(&policy) != nil || decoder.Decode(new(any)) != io.EOF ||
		!policy.Enabled || !policyModel.MatchString(policy.Model) {
		return false
	}
	switch policy.BaseURL {
	case "http://localhost:20127/v1":
		*port = "20127"
	case "http://localhost:20128/v1":
		*port = "20128"
	default:
		return false
	}
	cfg.model = policy.Model
	return true
}

func sandboxConfig(workspace string) (managedSandbox, bool) {
	config := managedSandbox{key: os.Getenv("UMNIA_AI_ROUTER_KEY"), model: os.Getenv("UMNIA_AI_MODEL")}
	if config.model == "" {
		config.model = defaultSandboxModel
	}
	// These are the two documented local akanesia-router listeners. The browser
	// cannot set a destination, model or credential.
	host, port := os.Getenv("UMNIA_AI_ROUTER_HOST"), os.Getenv("UMNIA_AI_ROUTER_PORT")
	if path := os.Getenv("UMNIA_AI_POLICY_FILE"); path != "" && !applyRouterPolicy(path, &config, &port) {
		return managedSandbox{}, false
	}
	if host == "" {
		host = "127.0.0.1"
	}
	if port == "" {
		port = "20127"
	}
	if (host != "127.0.0.1" && host != "host.docker.internal") || (port != "20127" && port != "20128") ||
		config.key == "" || !isValidUUID(workspace) {
		return managedSandbox{}, false
	}
	config.endpoint = "http://" + host + ":" + port + "/v1/chat/completions"
	return config, true
}

// No system proxy or redirect can receive the router credential.
var sandboxHTTP = &http.Client{Transport: &http.Transport{}, Timeout: 55 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

func (cfg managedSandbox) suggest(ctx context.Context, scenario sandboxCase) ([]string, error) {
	prompt := "Prioritaskan dua pemeriksaan paling relevan untuk contoh persewaan ini. " +
		"Pilih dari accessories (kelengkapan), condition (kondisi), packing (penyimpanan), instructions (petunjuk penggunaan). " +
		"Jawab hanya dengan array JSON berisi dua kode yang berbeda. Contoh kasus: " + scenario.Description
	raw, err := cfg.complete(ctx, prompt, 256)
	if err != nil {
		return nil, err
	}
	var codes []string
	if json.Unmarshal(raw, &codes) != nil || len(codes) != 2 || codes[0] == codes[1] || sandboxChecks[codes[0]] == "" || sandboxChecks[codes[1]] == "" {
		return nil, errModelFormat
	}
	return []string{sandboxChecks[codes[0]], sandboxChecks[codes[1]]}, nil
}

var errModelFormat = errors.New("unsupported model response")

type gatewayStatus int

func (e gatewayStatus) Error() string { return "gateway rejected request" }

func (cfg managedSandbox) complete(ctx context.Context, prompt string, budget int) ([]byte, error) {
	return cfg.completeMessages(ctx, []map[string]string{{"role": "user", "content": prompt}}, budget)
}

func (cfg managedSandbox) completeMessages(ctx context.Context, messages []map[string]string, budget int) ([]byte, error) {
	payload := map[string]any{"model": cfg.model, "stream": false, "max_tokens": budget, "messages": messages}
	if cfg.endpoint == openAIEndpoint {
		delete(payload, "max_tokens")
		payload["max_completion_tokens"] = budget
	}
	if cfg.model == defaultSandboxModel {
		payload["thinking"] = map[string]string{"type": "disabled"}
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, cfg.endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+cfg.key)
	req.Header.Set("Content-Type", "application/json")
	res, err := sandboxHTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, gatewayStatus(res.StatusCode)
	}
	const limit = 16 * 1024
	raw, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	var result struct {
		Usage   json.RawMessage `json:"usage"`
		Choices []struct {
			FinishReason string `json:"finish_reason"`
			Message      struct {
				Role         string            `json:"role"`
				Content      string            `json:"content"`
				ToolCalls    []json.RawMessage `json:"tool_calls"`
				FunctionCall *json.RawMessage  `json:"function_call"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err != nil || len(raw) > limit || json.Unmarshal(raw, &result) != nil {
		return nil, errModelFormat
	}
	// Usage can be reported even if the answer fails the output checks.
	if cfg.meter != nil {
		var usage struct {
			Input  *int32 `json:"prompt_tokens"`
			Output *int32 `json:"completion_tokens"`
		}
		if json.Unmarshal(result.Usage, &usage) == nil && usage.Input != nil && usage.Output != nil && *usage.Input >= 0 && *usage.Output >= 0 {
			cfg.meter(int64(*usage.Input), int64(*usage.Output))
		}
	}
	if len(result.Choices) != 1 {
		return nil, errModelFormat
	}
	choice := result.Choices[0]
	if choice.FinishReason != "stop" || choice.Message.Role != "assistant" || len(choice.Message.ToolCalls) > 0 || choice.Message.FunctionCall != nil {
		return nil, errModelFormat
	}
	content := strings.TrimSpace(choice.Message.Content)
	for _, fence := range []string{"```json\n", "```\n"} {
		if strings.HasPrefix(content, fence) && strings.HasSuffix(content, "```") {
			content = strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(content, fence), "```"))
			break
		}
	}
	return []byte(content), nil
}

var sandboxSlots = make(chan struct{}, 4)

func writeGatewayError(w http.ResponseWriter, err error) {
	var code gatewayStatus
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		writeError(w, 504, "Model belum selesai menjawab. Coba kembali.")
	case errors.Is(err, errModelFormat):
		writeError(w, 502, "Jawaban model belum dapat ditampilkan. Coba kembali.")
	case errors.As(err, &code) && (code == 401 || code == 403):
		writeError(w, 503, "Penyedia AI menolak kredensial layanan AI. Hubungi pengelola.")
	case errors.As(err, &code) && code == 404:
		writeError(w, 502, "Model atau alamat layanan AI tidak ditemukan. Minta pengelola memeriksa pilihan model dan alamat layanan.")
	case errors.As(err, &code) && code == 429:
		writeError(w, 429, "Penyedia AI sedang membatasi permintaan. Coba lagi sebentar.")
	default:
		writeError(w, 502, "Penyedia AI belum dapat menyelesaikan permintaan. Coba kembali.")
	}
}

type simulationExample struct {
	Label     string `json:"label"`
	Quantity  int    `json:"quantity"`
	UnitPrice int64  `json:"unitPrice"`
}

var exampleLabel = regexp.MustCompile(`^[\p{L}\p{N}][\p{L}\p{N} ()/-]{0,59}$`)
var exampleModules = map[string]string{"rental.basic": "penyewaan barang dan tarif per satuan tagih", "inventory.basic": "stok barang dan harga satuan", "finance.basic": "penerimaan pembayaran contoh"}

func (cfg managedSandbox) examples(ctx context.Context, module, baseline string) ([]simulationExample, error) {
	contextHint := ""
	if baseline != "" {
		contextHint = " Gunakan kisaran acuan modul usaha untuk membuat contoh fiktif: " + baseline
	}
	raw, err := cfg.complete(ctx, "Buat 3 baris data fiktif Indonesia untuk latihan "+exampleModules[module]+". Hindari nama orang atau kontak. Jawab hanya JSON berbentuk {\"items\":[{\"label\":\"Contoh barang\",\"quantity\":2,\"unitPrice\":25000}]}. Quantity 1–100, unitPrice rupiah bulat 1–100000000."+contextHint, 512)
	if err != nil {
		return nil, err
	}
	var data struct {
		Items []simulationExample `json:"items"`
	}
	if json.Unmarshal(raw, &data) != nil || len(data.Items) < 1 || len(data.Items) > 8 {
		return nil, errModelFormat
	}
	for _, item := range data.Items {
		if !exampleLabel.MatchString(item.Label) || item.Quantity < 1 || item.Quantity > 100 || item.UnitPrice < 1 || item.UnitPrice > 100000000 {
			return nil, errModelFormat
		}
	}
	return data.Items, nil
}

func (s *server) handleAISandbox(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	subject, ok := s.authedSubject(w, r)
	if !ok || !s.requireDB(w) {
		return
	}
	id := r.PathValue("id")
	if !isValidUUID(id) || r.URL.RawQuery != "" || r.URL.ForceQuery || (r.Method == http.MethodGet && r.ContentLength != 0) {
		writeError(w, 400, "Tautan usaha tidak valid.")
		return
	}
	tx, err := beginTenantSnapshot(r.Context(), s.db, subject, id)
	if err != nil {
		writeError(w, 500, "Akses usaha belum dapat diperiksa.")
		return
	}
	defer tx.Rollback()
	var owner, workspaceName string
	err = tx.QueryRowContext(r.Context(), `SELECT owner_subject_id,name FROM workspaces WHERE id=$1`, id).Scan(&owner, &workspaceName)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, 403, "Anda tidak memiliki akses ke usaha ini.")
		return
	}
	if err != nil {
		writeError(w, 500, "Akses usaha belum dapat diperiksa.")
		return
	}
	cfg, configured, route := workspaceAI(r.Context(), tx, id)
	if r.Method == http.MethodGet {
		modules, err := availableSimulationModules(r.Context(), tx, id, subject)
		if err != nil {
			writeError(w, 500, "Modul simulasi belum dapat dibaca.")
			return
		}
		var manageData, inviteMembers, manageAI bool
		err = tx.QueryRowContext(r.Context(), "SELECT app.has_permission($1,$2,'manage_business_data'), app.has_permission($1,$2,'invite_members'), app.can_manage_ai($1)", id, subject).Scan(&manageData, &inviteMembers, &manageAI)
		if err != nil {
			writeError(w, 500, "Akses pelatihan belum dapat diperiksa.")
			return
		}
		writeJSON(w, 200, map[string]any{"can_manage_ai": manageAI, "can_manage_data": manageData, "can_invite_members": inviteMembers, "workspace_id": id, "workspace_name": workspaceName, "simulation_modules": modules, "configured": configured, "owner": owner == subject, "cases": sandboxCases})
		return
	}
	if owner != subject {
		writeError(w, 403, "Hanya pemilik usaha yang dapat menjalankan contoh AI.")
		return
	}
	var scenario sandboxCase
	var module, baseline string
	if r.Pattern == "POST /workspaces/{id}/simulation-examples" {
		var input struct {
			Module           string `json:"module"`
			WorkspaceContext bool   `json:"workspace_context"`
		}
		if decodeStrictJSON(w, r, &input) != nil || exampleModules[input.Module] == "" {
			writeError(w, 400, "Pilih modul simulasi yang tersedia.")
			return
		}
		active, err := canReadSimulation(r.Context(), tx, id, subject, input.Module)
		if err != nil {
			writeError(w, 500, "Status modul belum dapat diperiksa.")
			return
		}
		if !active {
			writeError(w, 403, "Aktifkan modul sebelum membuat contoh.")
			return
		}
		module = input.Module
		if input.WorkspaceContext {
			baseline, err = simulationBaseline(r.Context(), tx, id, module)
			if err != nil {
				writeError(w, 500, "Acuan data usaha belum dapat dibaca.")
				return
			}
		}
	} else {
		var input struct {
			Case string `json:"case"`
		}
		if decodeStrictJSON(w, r, &input) != nil {
			writeError(w, 400, "Pilih salah satu contoh yang tersedia.")
			return
		}

		for _, c := range sandboxCases {
			if c.ID == input.Case {
				scenario = c
				break
			}
		}
		if scenario.ID == "" {
			writeError(w, 400, "Contoh tidak dikenal.")
			return
		}
	}
	if !configured {
		writeError(w, 503, "AI belum tersedia. Minta Pemilik atau Pengelola memeriksa Pengaturan AI.")
		return
	}
	select {
	case sandboxSlots <- struct{}{}:
		defer func() { <-sandboxSlots }()
	default:
		writeError(w, 503, "Layanan AI sedang melayani permintaan lain. Coba lagi sebentar.")
		return
	}
	var requestID string
	err = tx.QueryRowContext(r.Context(), `INSERT INTO audit_events(workspace_id,actor_subject_id,action,entity_type,details)
      VALUES ($1,$2,'ai_sandbox_requested','synthetic_case',jsonb_build_object('case',$3::text,'model',$4::text,'module',$5::text,'service',$6::text)) RETURNING id`, id, subject, scenario.ID, cfg.model, module, aiService(route)).Scan(&requestID)
	if err != nil || tx.Commit() != nil {
		writeError(w, 500, "Percobaan belum dapat dicatat.")
		return
	}
	cfg.meter = s.tokenMeter(subject, id, requestID)
	if module != "" {
		items, err := cfg.examples(r.Context(), module, baseline)
		if err != nil {
			writeGatewayError(w, err)
			return
		}
		writeJSON(w, 200, map[string]any{"workspace_id": id, "module": module, "baseline": baseline, "items": items})
		return
	}
	suggestions, err := cfg.suggest(r.Context(), scenario)
	if err != nil {
		writeGatewayError(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"case": scenario.ID, "suggestions": suggestions})
}
