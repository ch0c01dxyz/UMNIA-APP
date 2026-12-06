package recoveryhost

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestPermanentTransitionLock(t *testing.T) {
	path := filepath.Join(t.TempDir(), "host.transition")
	if _, err := lockExisting(path); err == nil {
		t.Fatal("missing lock file accepted")
	}
	if err := os.WriteFile(path, nil, 0600); err != nil {
		t.Fatal(err)
	}
	first, err := lockExisting(path)
	if err != nil {
		t.Fatal(err)
	}
	if second, err := lockExisting(path); err == nil {
		second.Close()
		t.Fatal("two writers acquired transition lock")
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	retry, err := lockExisting(path)
	if err != nil {
		t.Fatal(err)
	}
	retry.Close()
}
func TestRenameCannotReplaceNormal(t *testing.T) {
	dir := t.TempDir()
	from, to := filepath.Join(dir, "restore.lock"), filepath.Join(dir, "normal")
	for _, p := range []string{from, to} {
		if err := os.WriteFile(p, nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := renameMarker(from, to); err == nil {
		t.Fatal("replaced existing marker")
	}
	if _, err := os.Stat(from); err != nil {
		t.Fatal("lost restore lock")
	}
}

func TestVerifiedTransitionRetryAndRotation(t *testing.T) {
	const old = "17816c8e-1581-4d37-907b-9211841ad1d0"
	const current = "183722b8-2e5a-4e11-840c-b80a76ce04b5"
	dir := filepath.Join(t.TempDir(), "gate")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	write := func(path, data string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	lock := filepath.Join(dir, "restore.lock")
	normal := filepath.Join(dir, "normal")
	write(lock, "")
	write(dir+".case", current+"\n")
	verify := func(string, bool, bool) error { return nil }
	if err := reopenCase(dir, old, verify); err == nil {
		t.Fatal("stale case opened gate")
	}
	for _, object := range []string{dir, dir + ".case", lock} {
		err := reopenCase(dir, current, func(p string, d, a bool) error {
			if p == object {
				return errors.New("untrusted object")
			}
			return nil
		})
		if err == nil {
			t.Fatalf("accepted unverified %s", object)
		}
	}
	write(normal, "")
	if err := reopenCase(dir, current, verify); err == nil {
		t.Fatal("accepted conflicting markers")
	}
	if err := os.Remove(normal); err != nil {
		t.Fatal(err)
	}
	if err := reopenCase(dir, current, verify); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(lock); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("restore lock survived")
	}
	if _, err := os.Stat(normal); err != nil {
		t.Fatal(err)
	}
	// A crash after publication leaves normal. Retrying must recheck the case.
	if err := reopenCase(dir, current, verify); err != nil {
		t.Fatal(err)
	}
	write(dir+".case", old)
	if err := reopenCase(dir, current, verify); err == nil {
		t.Fatal("confirmed a different case on retry")
	}
}
