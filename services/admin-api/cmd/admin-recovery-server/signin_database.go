package main

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"time"
)

type signinChallenge struct{ challenge, browser [32]byte }
type signinCredential struct {
	key     []byte
	version int64
}
type signinIdentity struct {
	PasswordKey bool      `json:"password_key,omitempty"`
	PrincipalID string    `json:"principal_id"`
	Label       string    `json:"display_label"`
	Role        string    `json:"platform_role"`
	Expires     time.Time `json:"expires_at"`
}
type passwordKeyStore interface {
	passwordOptions(context.Context, signinChallenge, string) (string, []byte, error)
	passwordKey(context.Context, signinChallenge, []byte) (signinCredential, []byte, error)
	finishPassword(context.Context, signinChallenge, []byte, []byte, signinCredential, uint32, [32]byte, [32]byte, []byte) (bool, error)
}
type signinStore interface {
	backupRetention(context.Context, [32]byte, []byte, int32) (*int32, error)
	passwordKeyStore
	keyLossStore
	replacementStore
	begin(context.Context, signinChallenge) (bool, error)
	key(context.Context, signinChallenge, []byte, []byte) (signinCredential, error)
	finish(context.Context, signinChallenge, []byte, []byte, signinCredential, uint32, [32]byte, [32]byte, []byte) (bool, error)
	fail(context.Context, signinChallenge) error
	whoami(context.Context, [32]byte) (*signinIdentity, error)
	logout(context.Context, [32]byte, []byte) (bool, error)
}
type signinDatabase struct{ pool *pgxpool.Pool }

func (db signinDatabase) otherSessions(ctx context.Context, session [32]byte, proof []byte) (*int, error) {
	var count *int
	err := db.pool.QueryRow(ctx, "SELECT admin_signin.other_sessions($1,$2)", session[:], proof).Scan(&count)
	return count, err
}

func (db signinDatabase) consoleRead(ctx context.Context, session [32]byte, audit bool) (json.RawMessage, error) {
	query := "SELECT admin_signin.console_settings($1) || jsonb_build_object('requests',admin_signin.enrollment_requests($1))"
	if audit {
		query = "SELECT admin_signin.console_audit($1)"
	}
	var raw []byte
	err := db.pool.QueryRow(ctx, query, session[:]).Scan(&raw)
	return raw, err
}
func (db signinDatabase) setConsoleSetting(ctx context.Context, session [32]byte, csrf []byte, key string, value json.RawMessage) (bool, error) {
	var ok bool
	var row pgx.Row
	if key == "loss_permission" {
		row = db.pool.QueryRow(ctx, "SELECT admin_signin.set_loss_permission($1,$2,$3::jsonb)", session[:], csrf, []byte(value))
	} else if key == "admin_account" {
		row = db.pool.QueryRow(ctx, "SELECT admin_signin.change_account($1,$2,$3::jsonb)", session[:], csrf, []byte(value))
	} else if key == "enrollment_request" {
		row = db.pool.QueryRow(ctx, "SELECT CASE WHEN to_regclass('admin_signin.billing_staff') IS NOT NULL THEN admin_signin.change_enrollment_request($1,$2,$3::jsonb) ELSE false END", session[:], csrf, []byte(value))
	} else {
		row = db.pool.QueryRow(ctx, "SELECT admin_signin.set_console_setting($1,$2,$3,$4::jsonb)", session[:], csrf, key, []byte(value))
	}
	err := row.Scan(&ok)
	return ok, err
}

func (db signinDatabase) begin(ctx context.Context, c signinChallenge) (bool, error) {
	var ok bool
	err := db.pool.QueryRow(ctx, "SELECT admin_signin.begin_login($1,$2,$3)", c.challenge[:], c.browser[:], origin).Scan(&ok)
	return ok, err
}
func (db signinDatabase) key(ctx context.Context, c signinChallenge, id, handle []byte) (signinCredential, error) {
	var k signinCredential
	err := db.pool.QueryRow(ctx, "SELECT public_key_cose,authorization_version FROM admin_signin.login_key($1,$2,$3,$4,$5)", c.challenge[:], c.browser[:], origin, id, handle).Scan(&k.key, &k.version)
	if errors.Is(err, pgx.ErrNoRows) {
		return signinCredential{}, nil
	}
	return k, err
}
func (db signinDatabase) finish(ctx context.Context, c signinChallenge, id, handle []byte, k signinCredential, count uint32, session, csrf [32]byte, previous []byte) (bool, error) {
	var ok bool
	err := db.pool.QueryRow(ctx, "SELECT admin_signin.finish_login($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)", c.challenge[:], c.browser[:], origin, id, handle, k.key, k.version, int64(count), session[:], csrf[:], previous).Scan(&ok)
	return ok, err
}
func (db signinDatabase) fail(ctx context.Context, c signinChallenge) error {
	_, err := db.pool.Exec(ctx, "SELECT admin_signin.fail_login($1,$2,$3)", c.challenge[:], c.browser[:], origin)
	return err
}
func (db signinDatabase) whoami(ctx context.Context, digest [32]byte) (*signinIdentity, error) {
	var i signinIdentity
	err := db.pool.QueryRow(ctx, "SELECT principal_id::text,display_label,platform_role,expires_at, admin_signin.is_password_key_session($1) FROM admin_signin.whoami($1)", digest[:]).Scan(&i.PrincipalID, &i.Label, &i.Role, &i.Expires, &i.PasswordKey)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return &i, err
}
func (db signinDatabase) logout(ctx context.Context, digest [32]byte, csrf []byte) (bool, error) {
	var ok bool
	err := db.pool.QueryRow(ctx, "SELECT admin_signin.logout($1,$2)", digest[:], csrf).Scan(&ok)
	return ok, err
}

func (db signinDatabase) passwordOptions(ctx context.Context, c signinChallenge, name string) (string, []byte, error) {
	var hash string
	var id []byte
	err := db.pool.QueryRow(ctx, "SELECT password_hash,credential_id FROM admin_signin.password_key_options($1,$2,$3,$4)", name, c.challenge[:], c.browser[:], origin).Scan(&hash, &id)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil, nil
	}
	return hash, id, err
}
func (db signinDatabase) passwordKey(ctx context.Context, c signinChallenge, id []byte) (signinCredential, []byte, error) {
	var k signinCredential
	var handle []byte
	err := db.pool.QueryRow(ctx, "SELECT public_key_cose,user_handle,authorization_version FROM admin_signin.password_key_lookup($1,$2,$3,$4)", c.challenge[:], c.browser[:], origin, id).Scan(&k.key, &handle, &k.version)
	if errors.Is(err, pgx.ErrNoRows) {
		return signinCredential{}, nil, nil
	}
	return k, handle, err
}
func (db signinDatabase) finishPassword(ctx context.Context, c signinChallenge, id, handle []byte, k signinCredential, count uint32, session, csrf [32]byte, previous []byte) (bool, error) {
	var ok bool
	err := db.pool.QueryRow(ctx, "SELECT admin_signin.finish_password_key($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)", c.challenge[:], c.browser[:], origin, id, handle, k.key, k.version, int64(count), session[:], csrf[:], previous).Scan(&ok)
	return ok, err
}

func (db signinDatabase) backupRetention(ctx context.Context, session [32]byte, csrf []byte, days int32) (*int32, error) {
	var saved *int32
	var row pgx.Row
	if csrf == nil {
		row = db.pool.QueryRow(ctx, "SELECT admin_signin.backup_retention_days($1)", session[:])
	} else {
		row = db.pool.QueryRow(ctx, "SELECT admin_signin.set_backup_retention_days($1,$2,$3)", session[:], csrf, days)
	}
	err := row.Scan(&saved)
	return saved, err
}
