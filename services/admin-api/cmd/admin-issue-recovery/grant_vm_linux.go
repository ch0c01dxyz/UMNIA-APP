//go:build linux && umnia_vm_pin

package main

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"math/big"

	"github.com/ch0c01dxyz/umnia/services/admin-api/internal/vmpin"
	"github.com/jackc/pgx/v5"
)

func issueGrant(ctx context.Context, conn *pgx.Conn, console io.Writer, dir, caseID, principal string) error {
	key, err := vmpin.LoadKey()
	if err != nil {
		return err
	}
	defer clear(key)
	var binding []byte
	err = conn.QueryRow(ctx, "SELECT admin_recovery.vm_pin_binding($1::text::uuid,$2::text::uuid)", caseID, principal).Scan(&binding)
	if err != nil || len(binding) != 32 {
		return errors.New("verify the recovery approval and open the recovery page in the intended browser before issuing a code")
	}
	value, err := rand.Int(rand.Reader, big.NewInt(100000000))
	if err != nil {
		return errors.New("cannot generate a recovery PIN")
	}
	pin := fmt.Sprintf("%08d", value.Int64())
	digest := vmpin.Digest(key, caseID, binding, pin)
	if err = checkCase(dir, caseID); err != nil {
		return err
	}
	_, err = conn.Exec(ctx, "SELECT admin_recovery.vm_pin_issue($1::text::uuid,$2::text::uuid,$3,$4)", caseID, principal, binding, digest[:])
	if err != nil {
		return errors.New("issuance was not confirmed; verify the case, browser and approval before retrying")
	}
	if err = checkCase(dir, caseID); err != nil {
		return errors.New("host case changed after issuance; request fresh approval")
	}
	line := pin[:4] + " " + pin[4:] + "\n"
	if n, err := io.WriteString(console, line); err != nil || n != len(line) {
		return errors.New("local display failed after issuance; request fresh approval")
	}
	return nil
}
