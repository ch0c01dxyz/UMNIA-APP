package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestHostState(t *testing.T) {
	dir := t.TempDir()
	marker := filepath.Join(dir, "normal")
	gate := requireNormalState(dir, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	check := func(want int) {
		t.Helper()
		w := httptest.NewRecorder()
		gate.ServeHTTP(w, httptest.NewRequest("GET", "/future-admin-route", nil))
		if w.Code != want {
			t.Fatalf("got %d, want %d", w.Code, want)
		}
	}
	check(503)
	if err := os.WriteFile(marker, nil, 0600); err != nil {
		t.Fatal(err)
	}
	check(204)
	if err := os.Rename(marker, filepath.Join(dir, "restore.lock")); err != nil {
		t.Fatal(err)
	}
	check(503)
	if err := os.WriteFile(marker, nil, 0600); err != nil {
		t.Fatal(err)
	}
	check(503)
	if err := os.Remove(filepath.Join(dir, "restore.lock")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(marker, []byte("unexpected"), 0600); err != nil {
		t.Fatal(err)
	}
	check(503)
	if err := os.Remove(marker); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(dir, "missing"), marker); err != nil {
		if runtime.GOOS == "windows" {
			t.Skip("creating test symlinks requires Windows symlink privileges")
		}
		t.Fatal(err)
	}
	check(503)
}
