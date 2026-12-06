package recoveryhost

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

type consoleCheck func([]byte) (int, error)

func (f consoleCheck) Write(p []byte) (int, error) { return f(p) }

func TestInitialCodeProtectedGate(t *testing.T) {
	// A root-owned private temporary directory is available in the disposable
	// Compose test runner. An unprivileged runner cannot create this fixture.
	if os.Geteuid() != 0 {
		t.Skip("requires root for trusted host-state fixture")
	}
	root, err := os.MkdirTemp("/root", "umnia-issuer-test-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(root)
	dir := filepath.Join(root, "state")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	write := func(path, content string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	lock := dir + ".transition"
	write(lock, "")
	marker := filepath.Join(dir, "normal")
	write(marker, "")
	checkLock := func() {
		t.Helper()
		if f, err := openTransitionFile(lock, false); err == nil {
			f.Close()
			t.Fatal("restore was not excluded")
		}
	}
	committed := false
	console := consoleCheck(func(p []byte) (int, error) {
		checkLock()
		if !committed || len(p) != 44 {
			t.Fatal("unexpected display")
		}
		return len(p), nil
	})
	if err := IssueInitialCode(dir, console, func(digest []byte) error {
		checkLock()
		if len(digest) != 32 {
			t.Fatal("invalid digest")
		}
		committed = true
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	if err := IssueInitialCode(dir, &output, func([]byte) error { return errors.New("denied") }); err == nil || output.Len() != 0 {
		t.Fatal("displayed uncommitted code")
	}
	other, err := openTransitionFile(lock, false)
	if err != nil {
		t.Fatal(err)
	}
	reject := func([]byte) error { t.Fatal("grant reached database"); return nil }
	if err := IssueInitialCode(dir, &output, reject); err == nil {
		t.Fatal("ignored active restore")
	}
	other.Close()
	write(marker, "unexpected")
	if err := IssueInitialCode(dir, &output, reject); err == nil {
		t.Fatal("accepted nonempty normal marker")
	}
	write(marker, "")
	write(filepath.Join(dir, "restore.lock"), "")
	if err := IssueInitialCode(dir, &output, reject); err == nil {
		t.Fatal("accepted ambiguous marker")
	}
	if err := os.Remove(marker); err != nil {
		t.Fatal(err)
	}
	if err := IssueInitialCode(dir, &output, reject); err == nil || output.Len() != 0 {
		t.Fatal("issued during recovery")
	}
}
