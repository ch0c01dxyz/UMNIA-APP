package main

import (
	"strings"
	"testing"
)

func TestModuleKeyAccess(t *testing.T) {
	e := setupActivation(t, nil)
	path := "/workspaces/" + e.wsA + "/module-key"
	read := "/external/v1/workspaces/" + e.wsA + "/modules"
	call := func(method, url, token string, body any, want int) map[string]any {
		t.Helper()
		code, result := doJSON(t, e.srv, method, url, token, body)
		if code != want {
			t.Fatalf("%s %s got %d want %d", method, url, code, want)
		}
		return result
	}
	issue := map[string]any{"action": "issue", "days": 7}
	for _, token := range []string{e.mgrToken, e.cashToken, e.otherToken} {
		call("GET", path, token, nil, 403)
		call("PUT", path, token, issue, 403)
	}
	call("GET", read, e.ownerToken, nil, 401)
	call("GET", read+"?token=test", "", nil, 400)
	call("PUT", path, e.ownerToken, map[string]any{"action": "issue", "days": 365}, 400)
	call("PUT", path, e.ownerToken, map[string]any{"action": "issue", "days": 7, "scope": "all"}, 400)
	var installed bool
	if err := e.boot.QueryRow("SELECT to_regprocedure('app.external_modules(uuid,text)') IS NOT NULL").Scan(&installed); err != nil {
		t.Fatal(err)
	}
	if !installed {
		call("PUT", path, e.ownerToken, issue, 503)
		call("GET", read, "um_mod_"+strings.Repeat("a", 64), nil, 503)
		return
	}
	first := call("PUT", path, e.ownerToken, issue, 200)
	key := first["token"].(string)
	if !moduleBearer.MatchString("Bearer " + key) {
		t.Fatal("missing key")
	}
	call("PUT", path, e.ownerToken, issue, 409)
	call("GET", path, key, nil, 401)
	call("GET", strings.Replace(read, e.wsA, e.wsB, 1), key, nil, 401)
	if len(call("GET", read, key, nil, 200)["modules"].([]any)) != 0 {
		t.Fatal("unexpected module")
	}
	if status := call("GET", path, e.ownerToken, nil, 200); status["token"] != nil || status["revision"] != first["revision"] {
		t.Fatal("unexpected metadata")
	}
	rotate := map[string]any{"action": "rotate", "revision": first["revision"], "days": 30}
	second := call("PUT", path, e.ownerToken, rotate, 200)
	call("PUT", path, e.ownerToken, rotate, 409)
	call("GET", read, key, nil, 401)
	key = second["token"].(string)
	call("GET", read, key, nil, 200)
	exec := func(query string) {
		t.Helper()
		if _, err := e.boot.Exec(query, e.wsA); err != nil {
			t.Fatal(err)
		}
	}

	exec("UPDATE umnia_management.module_keys SET expires_at=now()-interval '1 minute' WHERE workspace=$1")
	call("GET", read, key, nil, 401)
	call("PUT", path, e.ownerToken, map[string]any{"action": "revoke", "revision": second["revision"]}, 200)
	call("GET", read, key, nil, 401)
	var count int
	if err := e.boot.QueryRow("SELECT count(*) FROM audit_events WHERE workspace_id=$1 AND entity_type='module_key' AND details='{}'::jsonb", e.wsA).Scan(&count); err != nil || count != 3 {
		t.Fatal("expected three key events without secrets")
	}
}
