//go:build !linux || !umnia_vm_pin

package main

import (
	"context"
	"io"

	"github.com/ch0c01dxyz/umnia/services/admin-api/internal/recoveryhost"
	"github.com/jackc/pgx/v5"
)

func issueGrant(ctx context.Context, conn *pgx.Conn, console io.Writer, dir, caseID, principal string) error {
	return recoveryhost.IssueCode(console, func() error { return checkCase(dir, caseID) }, func(digest []byte) error {
		_, err := conn.Exec(ctx, "SELECT admin_recovery.issue_restore_grant($1::text::uuid,$2::text::uuid,$3)", caseID, principal, digest)
		return err
	})
}
