package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestAISettings(t *testing.T) {
	env := setupActivation(t, nil)
	var exposed bool
	if err := env.boot.QueryRow("SELECT has_table_privilege('umnia_workspace_archive','workspace_ai_settings','SELECT,INSERT,UPDATE,DELETE')").Scan(&exposed); err != nil || exposed || !archiveProtected["workspace_ai_settings"] {
		t.Fatal("provider credentials must stay out of module backups", err)
	}
	base := "/workspaces/" + env.wsA
	path := base + "/ai-settings"
	const key = "sk-test-key-123456789"
	input := map[string]string{"mode": "byok", "provider": "deepseek", "api_key": key, "model": "deepseek-chat"}
	call := func(method, path, token string, body any, want int) map[string]any {
		t.Helper()
		status, data := doJSON(t, env.srv, method, path, token, body)
		raw, _ := json.Marshal(data)
		if status != want || bytes.Contains(raw, []byte(key)) {
			t.Fatalf("%s %s status %d want %d or leaked key", method, path, status, want)
		}
		return data
	}
	t.Setenv("UMNIA_AI_ROUTER_KEY", "managed-fixture")
	t.Setenv("UMNIA_BYOK_MASTER_KEY", "")
	call("PUT", path, env.ownerToken, input, 503)
	t.Setenv("UMNIA_BYOK_MASTER_KEY", base64.StdEncoding.EncodeToString(make([]byte, 32)))
	for _, token := range []string{env.cashToken, env.otherToken} {
		call("GET", path, token, nil, 403)
		call("PUT", path, token, input, 403)
	}
	call("GET", path, "", nil, 401)
	if call("GET", base+"/ai-sandbox", env.cashToken, nil, 200)["can_manage_ai"] != false {
		t.Fatal("cashier settings")
	}
	if call("GET", base+"/ai-sandbox", env.mgrToken, nil, 200)["can_manage_ai"] != true {
		t.Fatal("manager settings")
	}
	input["provider"] = "http://localhost:20127"
	call("PUT", path, env.mgrToken, input, 400)
	input["provider"] = "deepseek"
	call("PUT", path, env.mgrToken, input, 200)
	if call("GET", path, env.ownerToken, nil, 200)["mode"] != "byok" || call("GET", "/workspaces/"+env.wsB+"/ai-settings", env.otherToken, nil, 200)["mode"] != "managed" {
		t.Fatal("preference isolation")
	}
	var sealed []byte
	var leak bool
	if err := env.boot.QueryRow("SELECT sealed_key, EXISTS(SELECT 1 FROM audit_events WHERE details::text LIKE $2) FROM workspace_ai_settings WHERE workspace_id=$1", env.wsA, "%"+key+"%").Scan(&sealed, &leak); err != nil || bytes.Contains(sealed, []byte(key)) || leak {
		t.Fatal("storage", err)
	}
	if _, err := byokCipher().Open(nil, nil, sealed, binding(env.wsB, input["provider"], input["model"])); err == nil {
		t.Fatal("key not tenant bound")
	}
	previous := sandboxHTTP
	defer func() { sandboxHTTP = previous }()
	sandboxHTTP = &http.Client{Transport: sandboxTestTransport(func(r *http.Request) (*http.Response, error) {
		raw, _ := io.ReadAll(r.Body)
		if r.URL.String() != providerEndpoints[input["provider"]] || r.Header.Get("Authorization") != "Bearer "+key || bytes.Contains(raw, []byte(key)) {
			t.Error("wrong direct route")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"usage":{"prompt_tokens":1250,"completion_tokens":300},"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"[\"condition\",\"packing\"]"}}]}`))}, nil
	})}
	sample := map[string]string{"case": "camera"}
	call("POST", base+"/ai-sandbox", env.ownerToken, sample, 200)
	chat := base + "/ai-chat"
	old := call("GET", chat, env.mgrToken, nil, 200)["route"]
	question := map[string]any{"message": "Halo", "history": []string{"Pertanyaan lama"}}
	call("POST", chat, env.mgrToken, question, 409)
	question["route"] = old
	input["provider"] = "openai"
	input["model"] = "deepseek-chat" // Identical names at different providers must remain separate.
	call("PUT", path, env.ownerToken, input, 200)
	call("POST", base+"/ai-sandbox", env.ownerToken, sample, 200)
	call("POST", chat, env.mgrToken, question, 409)
	t.Setenv("UMNIA_BYOK_MASTER_KEY", "invalid")
	call("POST", base+"/ai-sandbox", env.ownerToken, sample, 503)
	call("POST", base+"/ai-chat", env.ownerToken, map[string]string{"message": "Halo"}, 503)
	usage := call("GET", path, env.mgrToken, nil, 200)["usage"].(map[string]any)["models"].([]any)
	if len(usage) != 2 {
		t.Fatal(usage)
	}
	for i, entry := range usage {
		m := entry.(map[string]any)
		if m["service"] != []string{"deepseek", "openai"}[i] || m["requests"] != float64(1) || m["reported"] != float64(1) || m["input_tokens"] != float64(1250) || m["output_tokens"] != float64(300) {
			t.Fatal(m)
		}
	}
	other := call("GET", "/workspaces/"+env.wsB+"/ai-settings", env.otherToken, nil, 200)["usage"].(map[string]any)["models"].([]any)
	if len(other) != 0 {
		t.Fatal("cross-business usage")
	}
	if call("PUT", path, env.ownerToken, map[string]string{"mode": "managed"}, 200)["mode"] != "managed" {
		t.Fatal("reset")
	}
}
