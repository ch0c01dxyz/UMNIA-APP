package recoveryhost

import (
	"os"
	"path/filepath"
	"testing"
)

func TestWritableMarkerRejected(t *testing.T) {
	p := filepath.Join(t.TempDir(), "restore.lock")
	if err := os.WriteFile(p, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(p, 0666); err != nil {
		t.Fatal(err)
	}
	if err := stateObject(p, false, false); err == nil {
		t.Fatal("accepted writable restore lock")
	}
}

func TestWritableAncestorRejected(t *testing.T) {
	if err := stateObject("/tmp", true, true); err == nil {
		t.Fatal("accepted shared writable ancestor")
	}
}
