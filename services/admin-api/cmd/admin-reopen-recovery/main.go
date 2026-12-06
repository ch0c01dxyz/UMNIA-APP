package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/ch0c01dxyz/umnia/services/admin-api/internal/recoveryhost"
	"github.com/jackc/pgx/v5"
)

func run() error {
	req, console, err := recoveryhost.OpenIssuerConsole("admin-reopen-recovery", os.Args[1:])
	if err != nil {
		return err
	}
	defer console.Close()
	dir, err := recoveryhost.StateDirectory()
	if err != nil {
		return errors.New("cannot verify deployed host state directory")
	}
	lock, err := recoveryhost.LockTransition(dir)
	if err != nil {
		return errors.New("cannot acquire protected host transition lock")
	}
	defer lock.Close()
	cfg, err := recoveryhost.DBConfig("UMNIA-Admin-Issuer", req.Operator)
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
	tx, err := conn.Begin(ctx)
	if err != nil {
		return errors.New("could not begin readiness check")
	}
	defer tx.Rollback(ctx)
	var ready bool
	err = tx.QueryRow(ctx, "SELECT admin_recovery.ready_to_reopen($1::text::uuid,$2::text::uuid)", req.CaseID, req.Principal).Scan(&ready)
	if err != nil || !ready {
		return errors.New("database has not confirmed readiness for this case and principal")
	}
	if err := recoveryhost.ReopenVerifiedCase(dir, req.CaseID); err != nil {
		return errors.New("could not confirm host marker transition; inspect the host markers and retry this case")
	}
	if err := tx.Commit(ctx); err != nil {
		return errors.New("confirmation interrupted; retry this case before starting Admin")
	}
	_, err = fmt.Fprintln(console, "The local Admin host gate is open for the verified restore case.")
	return err
}
func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
