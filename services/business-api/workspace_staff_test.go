package main

import (
	"net/http"
	"testing"
)

func TestWorkspaceStaffLifecycle(t *testing.T) {
	env := setupActivation(t, nil)
	var legacyExecute bool
	if err := env.boot.QueryRow("SELECT has_function_privilege('umnia_business','app.accept_invite(uuid,uuid,text)','EXECUTE')").Scan(&legacyExecute); err != nil || legacyExecute {
		t.Fatalf("retired invitation function executable: %v (error %v)", legacyExecute, err)
	}
	base := "/workspaces/" + env.wsA
	data := map[string]any{"display_name": "Rani", "role": "operations", "status": "active", "revision": 0}
	update := func(token, target string, want int) {
		t.Helper()
		code, body := doJSON(t, env.srv, "POST", base+"/members/"+target+"/update", token, data)
		if code != want {
			t.Fatalf("update: got %d %v, want %d", code, body, want)
		}
	}
	update(env.ownerToken, env.ownerID, 403)
	update(env.mgrToken, env.cashID, 403)
	update(env.otherToken, env.cashID, 403)
	update(env.ownerToken, env.otherID, 404)
	data["role"] = "owner"
	update(env.ownerToken, env.cashID, 400)
	data["role"] = "operations"
	update(env.ownerToken, env.cashID, 200)
	update(env.ownerToken, env.cashID, 409)
	var name, role string
	if err := env.boot.QueryRow("SELECT display_name, role FROM workspace_memberships JOIN membership_roles USING (workspace_id,subject_id) WHERE workspace_id=$1 AND subject_id=$2", env.wsA, env.cashID).Scan(&name, &role); err != nil || name != "Rani" || role != "operations" {
		t.Fatalf("staff profile: %q %q %v", name, role, err)
	}
	checkPerm := func(perm string, want bool) {
		t.Helper()
		var ok bool
		if err := env.boot.QueryRow("SELECT app.has_permission($1,$2,$3)", env.wsA, env.cashID, perm).Scan(&ok); err != nil || ok != want {
			t.Fatalf("permission %s = %v, want %v (%v)", perm, ok, want, err)
		}
	}
	checkPerm("manage_business_data", true)
	checkPerm("invite_members", false)
	data["revision"] = 1
	data["status"] = "suspended"
	update(env.ownerToken, env.cashID, 200)
	if code, _ := doJSON(t, env.srv, "GET", base, env.cashToken, nil); code != http.StatusForbidden {
		t.Fatalf("suspended workspace: %d", code)
	}
	var email string
	if err := env.boot.QueryRow("SELECT email FROM identity_subjects WHERE id=$1", env.cashID).Scan(&email); err != nil {
		t.Fatal(err)
	}
	code, body := doJSON(t, env.srv, "POST", base+"/invites", env.ownerToken, map[string]string{"email": email, "role": "owner"})
	if code != 400 {
		t.Fatalf("owner invitation: %d", code)
	}
	code, body = doJSON(t, env.srv, "POST", base+"/invites", env.ownerToken, map[string]string{"email": email, "role": "manager"})
	if code != 201 {
		t.Fatalf("new invite: %d", code)
	}
	if code, _ = doJSON(t, env.srv, "POST", "/invites/accept", env.cashToken, map[string]any{"workspace_id": env.wsA, "token": body["token"]}); code != 409 {
		t.Fatalf("existing staff invite: %d", code)
	}
	checkPerm("manage_business_data", false)
	data["revision"] = 2
	data["status"] = "active"
	data["role"] = "auditor"
	update(env.ownerToken, env.cashID, 200)
	checkPerm("view_members", true)
	checkPerm("manage_business_data", false)
	var count int
	if err := env.boot.QueryRow("SELECT count(*) FROM audit_events WHERE workspace_id=$1 AND actor_subject_id=$2 AND entity_id=$3 AND action='staff_updated'", env.wsA, env.ownerID, env.cashID).Scan(&count); err != nil || count != 3 {
		t.Fatalf("audited changes = %d (%v)", count, err)
	}
}

func TestWorkspaceStaffOwnerPolicies(t *testing.T) {
	env := setupActivation(t, nil)
	for _, c := range []struct{ actor, target, query string }{
		{env.mgrID, env.cashID, "UPDATE workspace_memberships SET status='suspended' WHERE workspace_id=$1 AND subject_id=$2"},
		{env.ownerID, env.ownerID, "UPDATE workspace_memberships SET status='suspended' WHERE workspace_id=$1 AND subject_id=$2"},
		{env.mgrID, env.cashID, "DELETE FROM membership_roles WHERE workspace_id=$1 AND subject_id=$2"},
		{env.ownerID, env.ownerID, "DELETE FROM membership_roles WHERE workspace_id=$1 AND subject_id=$2"},
	} {
		tx, err := beginTenant(env.db, c.actor, env.wsA)
		if err != nil {
			t.Fatal(err)
		}
		result, err := tx.Exec(c.query, env.wsA, c.target)
		tx.Rollback()
		if err != nil {
			t.Fatal(err)
		}
		if n, err := result.RowsAffected(); err != nil || n != 0 {
			t.Fatalf("protected row changed: %d %v", n, err)
		}
	}
}
