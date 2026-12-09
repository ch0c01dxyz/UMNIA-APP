package main

import (
	"context"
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
	PrincipalID string    `json:"principal_id"`
	Label       string    `json:"display_label"`
	Role        string    `json:"platform_role"`
	Expires     time.Time `json:"expires_at"`
}
type signinStore interface {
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
	err := db.pool.QueryRow(ctx, "SELECT principal_id::text,display_label,platform_role,expires_at FROM admin_signin.whoami($1)", digest[:]).Scan(&i.PrincipalID, &i.Label, &i.Role, &i.Expires)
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
