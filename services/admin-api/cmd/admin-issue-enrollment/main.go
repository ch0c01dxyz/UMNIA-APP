package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/ch0c01dxyz/umnia/services/admin-api/internal/recoveryhost"
)

func run() error {
	req, console, err := recoveryhost.OpenEnrollmentIssuerConsole(os.Args[1:])
	if err != nil {
		return err
	}
	defer console.Close()
	dir, err := recoveryhost.StateDirectory()
	if err != nil {
		return errors.New("cannot verify the deployed host state directory")
	}
	return recoveryhost.IssueInitialCode(dir, console, func(digest []byte) error {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		conn, err := recoveryhost.ConnectIssuer(ctx, req.Operator)
		if err != nil {
			return err
		}
		defer conn.Close(ctx)

		_, err = conn.Exec(ctx, "SELECT admin_recovery.issue_initial_grant($1::text::uuid,$2::bytea)", req.Principal, digest)
		return err
	})
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
