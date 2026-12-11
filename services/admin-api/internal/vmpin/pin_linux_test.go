//go:build linux && umnia_vm_pin

package vmpin

import "testing"

func TestManualEntry(t *testing.T) {
	for _, s := range []string{"01234567", "0123 4567"} {
		if got, ok := Normalize(s); !ok || got != "01234567" {
			t.Fatalf("invalid normalization of %q", s)
		}
	}
	for _, s := range []string{"1234567", "123456789", " 01234567", "012 34567", "0123-4567", "0123  4567", "0123\t4567", "٠١٢٣٤٥٦٧"} {
		if _, ok := Normalize(s); ok {
			t.Fatalf("accepted %q", s)
		}
	}
}

func TestVerifierBoundToRequest(t *testing.T) {
	key := make([]byte, 32)
	browser := make([]byte, 32)
	const c = "a6c15234-eab4-49bc-9791-56f0bfb30ebc"
	d := Digest(key, c, browser, "01234567")
	if d == Digest(key, c, browser, "01234568") || d == Digest(key, "other", browser, "01234567") {
		t.Fatal("case or digits ignored")
	}
	browser[0] = 1
	if d == Digest(key, c, browser, "01234567") {
		t.Fatal("browser ignored")
	}
	browser[0] = 0
	key[0] = 1
	if d == Digest(key, c, browser, "01234567") {
		t.Fatal("VM key ignored")
	}
}
