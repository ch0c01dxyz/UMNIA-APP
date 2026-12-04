//go:build linux || windows

package main

import (
	"flag"
	"os"
	"strings"
	"testing"
)

func TestConsoleCheckCommand(t *testing.T) {
	originalArgs, originalFlags := os.Args, flag.CommandLine
	defer func() { os.Args, flag.CommandLine = originalArgs, originalFlags }()
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"--check-console", "--reason", "unused"}, "use --check-console by itself"},
		{[]string{"--check-console"}, "an active physical console"},
	} {
		os.Args = append([]string{"admin-enroll"}, tc.args...)
		flag.CommandLine = flag.NewFlagSet("admin-enroll", flag.ContinueOnError)
		// A test pipe cannot be the physical console, including on an operator's host.
		r, w, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		old := os.Stdout
		os.Stdout = w
		err = run()
		os.Stdout = old
		r.Close()
		w.Close()
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("args %v: got %v, want %s", tc.args, err, tc.want)
		}
	}
}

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
