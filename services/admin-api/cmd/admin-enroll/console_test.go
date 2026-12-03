//go:build linux || windows

package main

import (
	"os"
	"testing"
)

// Automated test runners must never forward a local credential ceremony.
func TestRedirectedConsoleDenied(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()
	old := os.Stdout
	os.Stdout = w
	defer func() { os.Stdout = old }()
	if c, err := openLocalConsole(); err == nil {
		c.Close()
		t.Fatal("redirected console accepted")
	}
}
