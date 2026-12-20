package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSandboxProviderContract(t *testing.T) {
	for _, tc := range []struct {
		name, content string
		valid         bool
	}{
		{"allowed", `["packing","condition"]`, true},
		{"duplicate", `["condition","condition"]`, false},
		{"unknown", `["packing","custom"]`, false},
		{"free text", "just text", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			router := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "POST" || r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer fixture" {
					t.Error("unexpected model request")
				}
				raw, err := io.ReadAll(r.Body)
				if err != nil || !strings.Contains(string(raw), sandboxCases[0].Description) || !strings.Contains(string(raw), `"thinking":{"type":"disabled"}`) || !strings.Contains(string(raw), `"model":"bansosmontera/glm-5.3-flash"`) {
					t.Error("unexpected prompt")
				}
				json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"finish_reason": "stop", "message": map[string]string{"role": "assistant", "content": tc.content}}}})
			}))
			defer router.Close()
			cfg := managedSandbox{endpoint: router.URL + "/v1/chat/completions", key: "fixture", model: "bansosmontera/glm-5.3-flash"}
			steps, err := cfg.suggest(context.Background(), sandboxCases[0])
			if tc.valid {
				if err != nil || len(steps) != 2 || steps[0] != sandboxChecks["packing"] {
					t.Fatal("missing validated suggestions", err)
				}
			} else if err == nil {
				t.Fatal("invalid output accepted")
			}
		})
	}
}

func TestSandboxWorkspaceAccess(t *testing.T) {
	env := setupActivation(t, nil)
	path := "/workspaces/" + env.wsA + "/ai-sandbox"
	t.Setenv("UMNIA_AI_ROUTER_KEY", "")
	body := map[string]string{"case": "camera"}
	for _, tc := range []struct {
		method, token string
		body          any
		status        int
	}{
		{"GET", "", nil, 401}, {"GET", env.otherToken, nil, 403}, {"GET", env.ownerToken, nil, 200},
		{"POST", env.mgrToken, body, 403}, {"POST", env.ownerToken, map[string]string{"case": "other"}, 400},
		{"POST", env.ownerToken, body, 503},
	} {
		if status, _ := doJSON(t, env.srv, tc.method, path, tc.token, tc.body); status != tc.status {
			t.Fatalf("%s got %d want %d", tc.method, status, tc.status)
		}
	}
	t.Setenv("UMNIA_AI_PILOT_WORKSPACE", env.wsA)
	t.Setenv("UMNIA_AI_ROUTER_KEY", "fixture")
	t.Setenv("UMNIA_AI_MODEL", "fixture")
	t.Setenv("UMNIA_AI_ROUTER_HOST", "127.0.0.1")
	t.Setenv("UMNIA_AI_ROUTER_PORT", "20127")
	// Stand in for the managed router; credentials never leave this process.
	previous := sandboxHTTP
	sandboxHTTP = &http.Client{Transport: sandboxTestTransport(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"[\"condition\",\"packing\"]"}}]}`))}, nil
	})}
	t.Cleanup(func() { sandboxHTTP = previous })
	for i := 0; i < 6; i++ {
		const want = 200

		if status, res := doJSON(t, env.srv, "POST", path, env.ownerToken, body); status != want {
			t.Fatalf("attempt %d got %d want %d %v", i+1, status, want, res)
		}
	}
	if _, err := env.boot.Exec(`INSERT INTO audit_events(workspace_id,actor_subject_id,action,created_at)
 VALUES($1,$2,'ai_chat_requested',(date_trunc('month',now() AT TIME ZONE 'Asia/Jakarta') AT TIME ZONE 'Asia/Jakarta') - interval '1 second')`, env.wsA, env.ownerID); err != nil {
		t.Fatal(err)
	}
	status, res := doJSON(t, env.srv, "GET", "/workspaces/"+env.wsA+"/ai-settings", env.ownerToken, nil)
	if status != 200 {
		t.Fatal(status)
	}
	models := res["usage"].(map[string]any)["models"].([]any)
	if len(models) != 1 {
		t.Fatal(models)
	}
	m := models[0].(map[string]any)
	if m["service"] != "managed" || m["requests"] != float64(6) || m["reported"] != float64(0) || m["input_tokens"] != nil || m["output_tokens"] != nil {
		t.Fatal(m)
	}
}

func TestInvalidUsageDoesNotRejectAnswer(t *testing.T) {
	previous := sandboxHTTP
	defer func() { sandboxHTTP = previous }()
	for _, usage := range []string{`{"prompt_tokens":1}`, `{"prompt_tokens":-1,"completion_tokens":2}`, `{"prompt_tokens":3,"completion_tokens":"2"}`} {
		sandboxHTTP = &http.Client{Transport: sandboxTestTransport(func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"usage":` + usage + `,"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"ok"}}]}`))}, nil
		})}
		cfg := managedSandbox{endpoint: "http://localhost", meter: func(int64, int64) { t.Error("invalid report counted") }}
		if text, err := cfg.complete(context.Background(), "test", 32); err != nil || string(text) != "ok" {
			t.Fatal(err)
		}
	}
}

func TestSimulationExamples(t *testing.T) {
	env := setupActivation(t, nil)
	path := "/workspaces/" + env.wsA + "/simulation-examples"
	body := map[string]string{"module": "rental.basic"}
	status := func(token string, want int) {
		t.Helper()
		code, res := doJSON(t, env.srv, "POST", path, token, body)
		if code != want {
			t.Fatal(code, res)
		}
	}
	status(env.otherToken, 403)
	status(env.mgrToken, 403)
	status(env.ownerToken, 403)
	activateRentalOn(t, env, env.wsA, env.ownerToken)
	t.Setenv("UMNIA_AI_PILOT_WORKSPACE", env.wsA)
	t.Setenv("UMNIA_AI_ROUTER_KEY", "fixture")
	previous := sandboxHTTP
	defer func() { sandboxHTTP = previous }()
	setup := func(code int, content string) {
		sandboxHTTP = &http.Client{Transport: sandboxTestTransport(func(r *http.Request) (*http.Response, error) {
			prompt, _ := io.ReadAll(r.Body)
			if strings.Contains(string(prompt), env.wsA) {
				t.Fatal("workspace id sent to model")
			}
			result, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"finish_reason": "stop", "message": map[string]any{"role": "assistant", "content": content}}}})
			return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(string(result)))}, nil
		})}
	}
	setup(429, "")
	status(env.ownerToken, 429)
	setup(200, `{"items":[{"label":"Kamera","quantity":0,"unitPrice":10000}]}`)
	status(env.ownerToken, 502)
	setup(200, `{"items":[{"label":"Kamera","quantity":1,"unitPrice":10000}]}`)
	status(env.ownerToken, 200)
}

type sandboxTestTransport func(*http.Request) (*http.Response, error)

func (f sandboxTestTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestUnavailableModelMessage(t *testing.T) {
	w := httptest.NewRecorder()
	writeGatewayError(w, gatewayStatus(404))
	if w.Code != 502 || !strings.Contains(w.Body.String(), "Model atau alamat layanan AI tidak ditemukan") {
		t.Fatal("missing model guidance")
	}
}

func TestDefaultSandboxRouter(t *testing.T) {
	const workspace = "00000000-0000-4000-8000-000000000001"
	t.Setenv("UMNIA_AI_PILOT_WORKSPACE", workspace)
	t.Setenv("UMNIA_AI_ROUTER_KEY", "test")
	t.Setenv("UMNIA_AI_MODEL", "")
	t.Setenv("UMNIA_AI_ROUTER_HOST", "")
	t.Setenv("UMNIA_AI_ROUTER_PORT", "")
	cfg, ok := sandboxConfig(workspace)
	if !ok || cfg.endpoint != "http://127.0.0.1:20127/v1/chat/completions" || cfg.model != "bansosmontera/glm-5.3-flash" {
		t.Fatal("unexpected managed router defaults")
	}
}

func TestLocalRouterPolicy(t *testing.T) {
	path := filepath.Join(t.TempDir(), "router.json")
	t.Setenv("UMNIA_AI_POLICY_FILE", path)
	t.Setenv("UMNIA_AI_ROUTER_HOST", "host.docker.internal")
	t.Setenv("UMNIA_AI_ROUTER_KEY", "fixture")
	const workspace = "00000000-0000-4000-8000-000000000001"
	const valid = `{"enabled":true,"model":"bansosmontera/deepseek-v4.1-flash:free","base_url":"http://localhost:20128/v1"}`
	if _, ok := sandboxConfig(workspace); ok {
		t.Fatal("missing policy accepted")
	}
	for _, data := range []string{valid, strings.Replace(valid, ":free", ":invalid", 1), strings.Replace(valid, "true", "false", 1), strings.Replace(valid, "localhost", "example.invalid", 1), valid + "{}", valid[:len(valid)-1] + `,"key":"invalid"}`} {
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		cfg, ok := sandboxConfig(workspace)
		if ok != (data == valid) || ok && (cfg.model != "bansosmontera/deepseek-v4.1-flash:free" || cfg.endpoint != "http://host.docker.internal:20128/v1/chat/completions" || cfg.key != "fixture") {
			t.Fatal("unexpected policy decision")
		}
	}
}
