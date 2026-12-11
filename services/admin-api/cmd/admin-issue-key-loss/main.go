package main

import (
	"fmt"
	"os"

	"github.com/ch0c01dxyz/umnia/services/admin-api/internal/recoveryhost"
)

func run() error {
	req, console, err := recoveryhost.OpenIssuerConsole("admin-issue-key-loss", os.Args[1:])
	if err != nil {
		return err
	}
	defer console.Close()
	return recoveryhost.IssueNormalGrant(req, console)
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
