package main

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/ch0c01dxyz/umnia/services/admin-api/internal/recoveryhost"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type database struct {
	pool    *pgxpool.Pool
	initial bool
	account bool
}

func (db database) query(ctx context.Context, statement string, args ...any) bool {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var principal *string
	return db.pool.QueryRow(ctx, statement, args...).Scan(&principal) == nil && principal != nil
}

func (db database) redeem(ctx context.Context, c string, grant, session [32]byte) bool {
	if db.account {
		return db.query(ctx, "SELECT admin_account_recovery.redeem($1,$2)::text", grant[:], session[:])
	}
	if db.initial {
		return db.query(ctx, "SELECT admin_initial.redeem_initial_grant($1,$2)::text", grant[:], session[:])
	}
	return db.query(ctx, "SELECT admin_redemption.redeem_restore_grant($1::text::uuid,$2,$3)::text", c, grant[:], session[:])
}

func (db database) activateEnrollment(ctx context.Context, session [32]byte) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var active bool
	err := db.pool.QueryRow(ctx, "SELECT admin_initial.activate_enrollment($1)", session[:]).Scan(&active)
	return active, err
}

func (db database) valid(ctx context.Context, c string, session [32]byte) bool {
	if db.account {
		return db.query(ctx, "SELECT admin_account_recovery.principal($1)::text", session[:])
	}
	if db.initial {
		return db.query(ctx, "SELECT admin_initial.enrollment_principal($1)::text", session[:])
	}
	return db.query(ctx, "SELECT admin_redemption.recovery_principal($1::text::uuid,$2)::text", c, session[:])
}

func (db database) keyQuery(ctx context.Context, c, restoreSQL, enrollmentSQL, accountSQL string, args ...any) pgx.Row {
	if db.account {
		return db.pool.QueryRow(ctx, accountSQL, args...)
	}
	if db.initial {
		return db.pool.QueryRow(ctx, enrollmentSQL, args...)
	}
	return db.pool.QueryRow(ctx, restoreSQL, append([]any{c}, args...)...)
}

func (db database) beginRegistration(ctx context.Context, c string, session, challenge [32]byte) ([]byte, []byte) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var userHandle, excludeID []byte
	row := db.keyQuery(ctx, c,
		"SELECT admin_redemption.begin_registration($1::text::uuid,$2,$3), NULL::bytea",
		"SELECT user_handle,exclude_id FROM admin_initial.begin_registration($1,$2)", "SELECT admin_account_recovery.begin_registration($1,$2),NULL::bytea", session[:], challenge[:])
	if err := row.Scan(&userHandle, &excludeID); err != nil {
		return nil, nil
	}
	return userHandle, excludeID
}
func (db database) finishRegistration(ctx context.Context, c string, session [32]byte, reg *registration) bool {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var accepted bool
	err := db.keyQuery(ctx, c, "SELECT admin_redemption.finish_registration($1::text::uuid,$2,$3,$4,$5,$6)", "SELECT admin_initial.finish_registration($1,$2,$3,$4,$5)", "SELECT admin_account_recovery.finish_registration($1,$2,$3,$4,$5)", session[:], reg.challenge[:], reg.id, reg.publicKey, int64(reg.counter)).Scan(&accepted)
	return err == nil && accepted
}

func openDatabase(directory, role string) (*pgxpool.Pool, error) {
	cfg, err := recoveryhost.DBConfig(directory, role)
	if err != nil {
		return nil, errors.New("verify the dedicated local database configuration")
	}
	poolConfig, err := pgxpool.ParseConfig(cfg.ConnString())
	if err != nil {
		return nil, errors.New("cannot initialize local database connection pool")
	}
	poolConfig.ConnConfig = cfg
	poolConfig.MaxConns = 4
	pool, err := pgxpool.NewWithConfig(context.Background(), poolConfig)
	if err != nil {
		return nil, errors.New("cannot initialize local database connection pool")
	}
	return pool, nil
}

func run() error {
	initial := len(os.Args) == 2 && os.Args[1] == "--initial-enrollment"
	accountRecovery := len(os.Args) == 3 && os.Args[1] == "--sign-in" && os.Args[2] == "--account-recovery"
	signin := accountRecovery || len(os.Args) == 2 && os.Args[1] == "--sign-in"
	if len(os.Args) != 1 && !initial && !signin {
		return errors.New("run admin-recovery-server without arguments, with --initial-enrollment, or with --sign-in [--account-recovery]")
	}
	for _, entry := range os.Environ() {
		name, _, _ := strings.Cut(entry, "=")
		if strings.HasPrefix(strings.ToUpper(name), "PG") {
			return errors.New("clear PostgreSQL environment overrides")
		}
	}
	stateDir := recoveryhost.StateDirectory
	directory, role := "UMNIA-Admin-Recovery", "umnia_admin_redeemer"
	if initial || signin {
		directory, role = "UMNIA-Admin-Enrollment", "umnia_admin_initial_redeemer"
		if signin {
			directory, role = "UMNIA-Admin-Signin", "umnia_admin_signin"
		}
		stateDir = func() (string, error) { return recoveryhost.NormalStateDirectory(directory) }
	}
	dir, err := stateDir()
	if err != nil {
		return errors.New("verify the protected host state directory")
	}
	h := &handler{current: func() (string, error) { return recoveryhost.VerifiedCase(dir) }}
	if initial || signin {
		h.current = func() (string, error) {
			active, err := stateDir()
			if err != nil || active != dir {
				return "", errors.New("enrollment host state directory changed")
			}
			return "", recoveryhost.VerifiedNormal(dir)
		}
		h.readNormal = func() (io.Closer, error) { return recoveryhost.ReadTransition(dir) }
		guard, err := h.readNormal()
		if err != nil {
			return errors.New("verify the protected host transition lock")
		}
		err = recoveryhost.VerifiedNormal(dir)
		guard.Close()
		if err != nil {
			return errors.New("verify the protected normal host marker")
		}
	} else if _, err := h.current(); err != nil {
		return errors.New("verify the protected host lock and current restore case")
	}
	pool, err := openDatabase(directory, role)
	if err != nil {
		return err
	}
	defer pool.Close()
	if signin {
		h.signin = &signinService{db: signinDatabase{pool}, policyDir: os.Getenv("UMNIA_AI_POLICY_DIR"), backupDir: os.Getenv("UMNIA_BACKUP_STATUS_DIR"),
			managementDir: os.Getenv("UMNIA_MANAGEMENT_DIR")}
		if accountRecovery {
			accountPool, err := openDatabase(directory, "umnia_admin_account_redeemer")
			if err != nil {
				return err
			}
			defer accountPool.Close()
			scoped := &handler{current: h.current, store: database{pool: accountPool, account: true}, accountMode: true}
			h.accountRoutes = http.StripPrefix("/recover-account", scoped)
		}
	} else {
		db := database{pool: pool, initial: initial}
		h.store = db
		if !initial {
			h.vm, err = configureVMRecovery(db)
			if err != nil {
				return err
			}
		}
	}
	cert, key, err := recoveryhost.TLSFiles(directory)
	if err != nil {
		return errors.New("verify the protected TLS files")
	}
	pair, err := tls.LoadX509KeyPair(cert, key)
	if err != nil || pair.Leaf == nil || pair.Leaf.VerifyHostname(rpID) != nil || time.Now().Before(pair.Leaf.NotBefore) || !time.Now().Before(pair.Leaf.NotAfter) {
		return errors.New("verify the rootumnia.localhost certificate and private key")
	}
	server := &http.Server{
		Handler:           h,
		TLSConfig:         &tls.Config{MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{pair}},
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       15 * time.Second,
		MaxHeaderBytes:    8192,
		ErrorLog:          log.New(io.Discard, "", 0),
	}
	v4, err := net.Listen("tcp4", "127.0.0.1:8443")
	if err != nil {
		return errors.New("cannot bind IPv4 recovery listener")
	}
	defer v4.Close()
	v6, err := net.Listen("tcp6", "[::1]:8443")
	if err != nil {
		return errors.New("cannot bind IPv6 recovery listener")
	}
	defer v6.Close()
	results := make(chan error, 2)
	for _, listener := range []net.Listener{v4, v6} {
		go func() { results <- server.ServeTLS(listener, "", "") }()
	}
	<-results
	server.Close()
	return errors.New("recovery listener stopped")
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
