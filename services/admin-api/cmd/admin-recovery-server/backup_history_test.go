package main

import (
	"crypto/sha256"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLocalBackupHistory(t *testing.T) {
	token := randomToken()
	db := &signinFixture{session: sha256.Sum256([]byte(token))}
	svc := &signinService{db: db}
	h := &handler{current: func() (string, error) { return "", nil }, signin: svc}
	check := func(cookie string, code int, contains string) {
		t.Helper()
		w := call(h, signinRequest("GET", "/auth/console/backups", nil, &http.Cookie{Name: sessionCookie, Value: cookie}))
		if w.Code != code || !strings.Contains(w.Body.String(), contains) || strings.Contains(w.Body.String(), "private") {
			t.Fatalf("unexpected report: %d %s", w.Code, w.Body.String())
		}
	}
	check(token, 200, "configured")
	svc.backupDir = t.TempDir()
	check(token, 200, `"events":[]`)
	path := filepath.Join(svc.backupDir, "history.json")
	write := func(text string) {
		if err := os.WriteFile(path, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	report := `{"private":"private","next":"2026-12-17T02:00:00+07:00","events":[{"at":"2026-12-16T02:00:00+07:00","action":"backup","result":"verified","tag":"business-20261215T190005Z-0123456789ab"}]}`
	write(report)
	check("", 401, "")
	check(randomToken(), 401, "")
	check(token, 200, "verified")
	for _, bad := range []string{strings.Repeat("x", 16385), "{}", strings.Replace(report, "verified", "private", 1), strings.Replace(report, "business-", "private", 1)} {
		write(bad)
		check(token, 503, "")
	}
}
