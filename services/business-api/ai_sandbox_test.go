package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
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
			cfg := managedSandbox{router.URL + "/v1/chat/completions", "fixture", "bansosmontera/glm-5.3-flash"}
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
		want := 200
		if i == 5 {
			want = 429
		}
		if status, res := doJSON(t, env.srv, "POST", path, env.ownerToken, body); status != want {
			t.Fatalf("attempt %d got %d want %d %v", i+1, status, want, res)
		}
	}
}

type sandboxTestTransport func(*http.Request) (*http.Response, error)

func (f sandboxTestTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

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
