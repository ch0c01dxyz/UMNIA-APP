package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type policyFixture struct {
	*consoleFixture
	stored string
}

func (f *policyFixture) consoleRead(_ context.Context, session [32]byte, _ bool) (json.RawMessage, error) {
	if f.session != session {
		return nil, nil
	}
	return json.RawMessage(`{"ai_router":` + f.stored + `,"operators":[{"label":"private"}]}`), nil
}

func TestManagedPolicyPublication(t *testing.T) {
	const enabled = `{"base_url":"http://localhost:20128/v1","enabled":true,"model":"bansosmontera/deepseek-v4.1-flash:free"}`
	token := randomToken()
	proof := csrfToken(token)
	store := &policyFixture{consoleFixture: &consoleFixture{signinFixture: &signinFixture{session: sha256.Sum256([]byte(token)), csrf: sha256.Sum256([]byte(proof))}}, stored: enabled}
	svc := &signinService{db: store}
	h := &handler{current: func() (string, error) { return "", nil }, signin: svc}
	check := func(method, csrf string, code int, sync string) {
		t.Helper()
		var body []byte
		if method == "POST" {
			body = []byte(`{"key":"ai_router","value":` + enabled + `}`)
		}
		r := signinRequest(method, "/auth/console/settings", body, &http.Cookie{Name: sessionCookie, Value: token})
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set(csrfHeader, csrf)
		w := call(h, r)
		if w.Code != code || sync != "" && !strings.Contains(w.Body.String(), `"ai_sync":"`+sync+`"`) {
			t.Fatalf("expected %d %s, got %d %s", code, sync, w.Code, w.Body.String())
		}
	}
	check("POST", proof, 200, "manual")
	dir := t.TempDir()
	svc.policyDir = dir
	path := filepath.Join(dir, policyFile)
	if svc.policyStatus(nil) != "unset" {
		t.Fatal("expected unconfigured state")
	}
	check("GET", "", 200, "pending")
	check("POST", randomToken(), 403, "")
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("unauthorized publication")
	}
	check("POST", proof, 200, "synced")
	check("GET", "", 200, "synced")
	read := func() string {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	if svc.policyStatus(nil) != "pending" {
		t.Fatal("restore left a stale file unreported")
	}
	if read() != enabled {
		t.Fatal("unexpected policy content")
	}
	for _, invalid := range []string{strings.Replace(enabled, ":free", ":invalid", 1), strings.Replace(enabled, "localhost", "example.invalid", 1), enabled[:len(enabled)-1] + `,"key":"unexpected"}`, `{}`, strings.Replace(enabled, "20128", "20129", 1)} {
		store.stored = invalid
		check("POST", proof, 200, "pending")
		if read() != enabled {
			t.Fatal("invalid policy overwrote working file")
		}
	}
	store.stored = strings.Replace(enabled, "true", "false", 1)
	check("GET", "", 200, "pending")
	check("POST", proof, 200, "synced")
	if read() != store.stored {
		t.Fatal("saved disable was not published")
	}
	svc.policyDir = filepath.Join(dir, "missing")
	check("POST", proof, 200, "pending")
	svc.policyDir = "relative"
	check("POST", proof, 200, "pending")
}
