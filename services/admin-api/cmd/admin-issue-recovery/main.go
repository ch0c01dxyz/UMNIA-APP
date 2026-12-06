package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/ch0c01dxyz/umnia/services/admin-api/internal/recoveryhost"
	"github.com/jackc/pgx/v5"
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
	cfg, err := recoveryhost.DBConfig("UMNIA-Admin-Issuer", operator)
	if err != nil {
		return errors.New("cannot verify protected local issuer configuration")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	conn, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		return errors.New("could not authenticate the local issuer")
	}
	defer conn.Close(ctx)
	return issueCode(dir, caseID, console, func(digest []byte) error {
		_, err := conn.Exec(ctx, "SELECT admin_recovery.issue_restore_grant($1::text::uuid,$2::text::uuid,$3)", caseID, principal, digest)
		return err
	})
}

func issueCode(dir, caseID string, console io.Writer, commit func(digest []byte) error) error {
	if err := checkCase(dir, caseID); err != nil {
		return err
	}
	var raw [32]byte
	rand.Read(raw[:])
	code := base64.RawURLEncoding.EncodeToString(raw[:])
	digest := sha256.Sum256([]byte(code))
	if err := commit(digest[:]); err != nil {
		return errors.New("issuance was not confirmed; verify the current case and obtain fresh approval before retrying")
	}
	if err := checkCase(dir, caseID); err != nil {
		return errors.New("issuance committed but host state changed; withhold use and obtain fresh approval")
	}
	line := []byte(code + "\n")
	if n, err := console.Write(line); err != nil || n != len(line) {
		return errors.New("issuance committed but local display failed; obtain fresh approval")
	}
	return nil
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
