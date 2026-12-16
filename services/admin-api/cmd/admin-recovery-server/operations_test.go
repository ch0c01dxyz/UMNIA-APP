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
	"time"
)

type operationsFixture struct {
	*consoleFixture
	role string
}

const testActor = "12345678-aaaa-bbbb-cccc-123456789012"

func (f *operationsFixture) whoami(ctx context.Context, d [32]byte) (*signinIdentity, error) {
	i, err := f.signinFixture.whoami(ctx, d)
	if i != nil {
		i.PrincipalID = testActor
		i.Role = f.role
	}
	return i, err
}

func TestManagement(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"in", "out"} {
		if err := os.Mkdir(filepath.Join(dir, name), 0700); err != nil {
			t.Fatal(err)
		}
	}
	token := randomToken()
	db := &operationsFixture{&consoleFixture{signinFixture: &signinFixture{session: sha256.Sum256([]byte(token))}}, "PLATFORM_OWNER"}
	h := &handler{current: func() (string, error) { return "", nil }, signin: &signinService{db: db, managementDir: dir, backupDir: dir}}
	post := func(cookie, csrf, body string, status int) string {
		t.Helper()
		r := signinRequest("POST", "/auth/console/manage", []byte(body), &http.Cookie{Name: sessionCookie, Value: cookie})
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set(csrfHeader, csrf)
		w := call(h, r)
		if w.Code != status {
			t.Fatalf("status %d expected %d", w.Code, status)
		}
		return w.Body.String()
	}
	const list = `{"action":"list_users","page":1}`
	proof := csrfToken(token)
	post("", proof, list, 401)
	expired := randomToken()
	post(expired, csrfToken(expired), list, 401)
	post(token, randomToken(), list, 403)
	db.role = "STAFF"
	post(token, proof, list, 403)
	db.role = "BILLING_STAFF"
	post(token, proof, `{"action":"review_order","target":"12345678-aaaa-bbbb-cccc-123456789012","reason":"checked","payload":{"id":"12345678-aaaa-bbbb-cccc-123456789012","revision":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","decision":"approve","amount":"1"}}`, 400)
	post(token, proof, `{"action":"analytics","days":30}`, 403)
	post(token, proof, `{"action":"analytics","days":1}`, 403)
	post(token, proof, `{"action":"store","payload":{"kind":"income","page":"1","days":"30","as_of":"2026-12-16T00:00:00Z"}}`, 403)
	post(token, proof, `{"action":"store","payload":{"kind":"subscriptions","page":"1","days":"30","as_of":"2026-12-16T00:00:00Z"}}`, 403)
	post(token, proof, `{"action":"analytics","days":365}`, 400)
	post(token, proof, `{"action":"list_apps","page":1}`, 403)
	post(token, proof, `{"action":"create_offer","reason":"staff","payload":{"kind":"level"}}`, 403)
	post(token, proof, `{"action":"store","payload":{"api_key":"forbidden"}}`, 400)
	db.role = "PLATFORM_OWNER"
	for _, body := range []string{list + list, `{"action":"list_apps","page":0}`, `{"action":"list_users","page":1,"actor":"spoof"}`, `{"action":"suspend_user"}`} {
		post(token, proof, body, 400)
	}
	if files, err := os.ReadDir(filepath.Join(dir, "in")); err != nil || len(files) != 0 {
		t.Fatal("unexpected dispatch")
	}
	done := make(chan bool, 1)
	go func() {
		for i := 0; i < 100; i++ {
			files, _ := filepath.Glob(filepath.Join(dir, "in", "*.json"))
			if len(files) == 1 {
				var cmd managementCommand
				data, err := os.ReadFile(files[0])
				ok := err == nil && json.Unmarshal(data, &cmd) == nil && cmd.Actor == testActor && cmd.Action == "list_users" && cmd.Page == 1 && managementID.MatchString(cmd.ID) && filepath.Base(files[0]) == cmd.ID+".json"
				done <- ok && os.WriteFile(filepath.Join(dir, "out", cmd.ID+".json"), []byte(`{"items":[],"more":false,"private":"secret"}`), 0600) == nil
				return
			}
			time.Sleep(time.Millisecond * 10)
		}
		done <- false
	}()
	if body := post(token, proof, list, 200); !<-done || strings.Contains(body, "secret") {
		t.Fatal("broker contract")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Millisecond*20)
	defer cancel()
	if _, err := dispatchManagement(ctx, dir, managementCommand{ID: testActor}); err != context.DeadlineExceeded {
		t.Fatal(err)
	}
	get := func(cookie string) int {
		return call(h, signinRequest("GET", "/auth/console/health", nil, &http.Cookie{Name: sessionCookie, Value: cookie})).Code
	}
	if get(expired) != 401 || get(token) != 503 {
		t.Fatal("health gating")
	}
	if err := os.WriteFile(filepath.Join(dir, "health.json"), []byte(`{"at":"2026-01-01T00:00:00Z","api":true,"web":true,"business_db":true,"admin_db":true,"router":false,"model_available":false,"ai_enabled":false,"disk_free":0,"disk_total":100}`), 0600); err != nil || get(token) != 200 {
		t.Fatal("health report")
	}
}

func TestModelUsageReport(t *testing.T) {
	n := int64(1)
	report := managementReply{AsOf: time.Now().UTC().Format(time.RFC3339), Businesses: &n, Usage: []usageRow{},
		Daily:  []dailyUsage{{Day: "2026-12-16", Events: 2, Businesses: 1, AIRequests: 2, Income: "0"}},
		Models: []modelUsage{{Model: "model:free", Service: "managed", Requests: 2, Businesses: 1, Reported: 1, Tokens: "100"}}}
	if !report.valid("analytics") {
		t.Fatal("valid report refused")
	}
	report.Models[0].Reported = 3
	if report.valid("analytics") {
		t.Fatal("invalid coverage")
	}
	report.Models[0].Reported = 1
	report.Models[0].Model = "sk-private"
	if report.valid("analytics") {
		t.Fatal("unsafe model")
	}
}

func TestSubscriptionReport(t *testing.T) {
	var reply managementReply
	err := json.Unmarshal([]byte(`{"subscriptions":{"active":1,"expiring":1,"sales":[{"module":"rental.basic","purchases":2,"income":"18000"}]},"records":[{"customer":"qa@example.test","label":"QA","module":"rental.basic","valid_until":"2026-12-20T00:00:00+07:00"}]}`), &reply)
	if err != nil || !reply.valid("store") || reply.valid("quote") {
		t.Fatal("subscription report", err)
	}
	reply.Records[0]["key_ref"] = "invalid"
	if reply.valid("store") {
		t.Fatal("extra subscription field")
	}
}
