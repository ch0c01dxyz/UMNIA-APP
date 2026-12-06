package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/ch0c01dxyz/umnia/services/admin-api/internal/recoveryhost"
)

func checkCase(dir, caseID string) error {
	current, err := recoveryhost.CurrentCase(dir)
	if err != nil || current != caseID {
		return errors.New("verify the protected host lock and current restore case")
	}
	return nil
}

func run() error {
	req, console, err := recoveryhost.OpenIssuerConsole("admin-issue-recovery", os.Args[1:])
	if err != nil {
		return err
	}
	defer console.Close()
	operator, caseID, principal := req.Operator, req.CaseID, req.Principal
	dir, err := recoveryhost.StateDirectory()
	if err != nil {
		return errors.New("cannot verify the deployed host state directory")
	}
	if err := checkCase(dir, caseID); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	conn, err := recoveryhost.ConnectIssuer(ctx, operator)
	if err != nil {
		return err
	}
	defer conn.Close(ctx)
	return recoveryhost.IssueCode(console, func() error { return checkCase(dir, caseID) }, func(digest []byte) error {
		_, err := conn.Exec(ctx, "SELECT admin_recovery.issue_restore_grant($1::text::uuid,$2::text::uuid,$3)", caseID, principal, digest)
		return err
	})
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
