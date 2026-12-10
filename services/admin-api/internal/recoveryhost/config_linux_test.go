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

func TestInitialTLSDirectoryAndKeyProtection(t *testing.T) {
	base := t.TempDir()
	dir := filepath.Join(base, "admin-enrollment")
	if err := os.Mkdir(dir, 0750); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"tls.crt", "tls.key"} {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	cert, key, err := tlsFilesUnder(base, "UMNIA-Admin-Enrollment")
	if os.Geteuid() != 0 {
		if err == nil {
			t.Fatal("accepted non-root TLS owner")
		}
		return
	}
	if err != nil || cert != filepath.Join(dir, "tls.crt") || key != filepath.Join(dir, "tls.key") {
		t.Fatal("initial TLS directory rejected")
	}
	if _, _, err := tlsFilesUnder(base, "UMNIA-Admin-Signin"); err == nil {
		t.Fatal("sign-in read enrollment TLS config")
	}
	if _, _, err := tlsFilesUnder(base, "UMNIA-Admin-Recovery"); err == nil {
		t.Fatal("recovery read initial enrollment config")
	}
	if err := os.Chmod(key, 0644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := tlsFilesUnder(base, "UMNIA-Admin-Enrollment"); err == nil {
		t.Fatal("accepted publicly readable private key")
	}
}
