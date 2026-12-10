package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ch0c01dxyz/umnia/services/admin-api/internal/recoveryhost"
)

func TestIssueOnlyToLockedApprovedConsole(t *testing.T) {
	const current = "17816c8e-1581-4d37-907b-9211841ad1d0"
	const other = "183722b8-2e5a-4e11-840c-b80a76ce04b5"
	for _, tc := range []struct {
		name, hostCase, marker string
		reject, rotate         bool
	}{
		{name: "confirmed", hostCase: current, marker: "restore.lock"},
		{name: "wrong host case", hostCase: other, marker: "restore.lock"},
		{name: "open host", hostCase: current, marker: "normal"},
		{name: "approval denied", hostCase: current, marker: "restore.lock", reject: true},
		{name: "case changed during commit", hostCase: current, marker: "restore.lock", rotate: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "state")
			if err := os.Mkdir(dir, 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, tc.marker), nil, 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(dir+".case", []byte(tc.hostCase+"\r\n"), 0600); err != nil {
				t.Fatal(err)
			}
			var console bytes.Buffer
			var got []byte
			err := recoveryhost.IssueCode(&console, func() error { return checkCase(dir, current) }, func(digest []byte) error {
				got = bytes.Clone(digest)
				if console.Len() != 0 {
					t.Fatal("output preceded confirmed commit")
				}
				if tc.reject {
					return errors.New("internal test database message")
				}
				if tc.rotate {
					return os.WriteFile(dir+".case", []byte(other), 0600)
				}
				return nil
			})
			if (got != nil) != (tc.hostCase == current && tc.marker == "restore.lock") {
				t.Fatal("unexpected issuance attempt")
			}
			if tc.name != "confirmed" {
				if err == nil || console.Len() != 0 || strings.Contains(err.Error(), "internal test database message") {
					t.Fatal("failure must suppress code and internal database details")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			code := strings.TrimSuffix(console.String(), "\n")
			raw, err := base64.RawURLEncoding.DecodeString(code)
			digest := sha256.Sum256([]byte(code))
			if err != nil || len(raw) != 32 || !bytes.Equal(got, digest[:]) {
				t.Fatal("expected 32 random bytes and SHA256 of the displayed text")
			}
		})
	}
}
