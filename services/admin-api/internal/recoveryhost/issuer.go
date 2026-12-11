package recoveryhost

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"flag"
	"io"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/ch0c01dxyz/umnia/services/admin-api/internal/physicalconsole"
	"github.com/jackc/pgx/v5"
)

type IssuerRequest struct{ Operator, CaseID, Principal string }

var issuerName = regexp.MustCompile("^umnia_issue_[a-z0-9_]{1,50}$")

func OpenIssuerConsole(command string, args []string) (IssuerRequest, io.WriteCloser, error) {
	return openIssuerConsole(command, args, true)
}

func OpenEnrollmentIssuerConsole(args []string) (IssuerRequest, io.WriteCloser, error) {
	return openIssuerConsole("admin-issue-enrollment", args, false)
}

func openIssuerConsole(command string, args []string, needsCase bool) (IssuerRequest, io.WriteCloser, error) {
	var operator, caseID, principal string
	flags := flag.NewFlagSet(command, flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.StringVar(&operator, "operator", "", "dedicated issuer login")
	usage := "supply --operator umnia_issue_NAME --principal UUID (lowercase UUID)"
	if needsCase {
		flags.StringVar(&caseID, "case", "", "approved case UUID")
		usage = "supply --operator umnia_issue_NAME --case UUID --principal UUID (lowercase UUIDs)"
	}
	flags.StringVar(&principal, "principal", "", "approved principal")
	if flags.Parse(args) != nil || flags.NArg() != 0 || !issuerName.MatchString(operator) ||
		(needsCase && !UUID.MatchString(caseID)) || !UUID.MatchString(principal) {
		return IssuerRequest{}, nil, errors.New(usage)
	}
	if !elevated() {
		return IssuerRequest{}, nil, errors.New("an OS administrator at the physical console is required")
	}
	console, err := physicalconsole.Open()
	if err != nil {
		return IssuerRequest{}, nil, errors.New("physical console unavailable")
	}
	for _, entry := range os.Environ() {
		name, _, _ := strings.Cut(entry, "=")
		if strings.HasPrefix(strings.ToUpper(name), "PG") {
			console.Close()
			return IssuerRequest{}, nil, errors.New("clear PostgreSQL environment overrides")
		}
	}
	return IssuerRequest{operator, caseID, principal}, console, nil
}

func IssueCode(console io.Writer, checkGate func() error, commit func(digest []byte) error) error {
	if err := checkGate(); err != nil {
		return err
	}
	var raw [32]byte
	rand.Read(raw[:])
	code := base64.RawURLEncoding.EncodeToString(raw[:])
	digest := sha256.Sum256([]byte(code))
	if err := commit(digest[:]); err != nil {
		return errors.New("issuance was not confirmed; verify host state and obtain fresh approval before retrying")
	}
	if err := checkGate(); err != nil {
		return errors.New("issuance committed but host state changed; withhold use and obtain fresh approval")
	}
	line := []byte(code + "\n")
	if n, err := console.Write(line); err != nil || n != len(line) {
		return errors.New("issuance committed but local display failed; obtain fresh approval")
	}
	return nil
}

func ConnectIssuer(ctx context.Context, operator string) (*pgx.Conn, error) {
	cfg, err := DBConfig("UMNIA-Admin-Issuer", operator)
	if err != nil {
		return nil, errors.New("cannot verify protected local issuer configuration")
	}
	conn, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		return nil, errors.New("could not authenticate the local issuer")
	}
	return conn, nil
}

func IssueInitialCode(dir string, console io.Writer, commit func([]byte) error) error {
	lock, err := LockTransition(dir)
	if err != nil {
		return errors.New("cannot acquire protected host transition lock")
	}
	defer lock.Close()
	return IssueCode(console, func() error { return VerifiedNormal(dir) }, commit)
}

// IssueNormalGrant requires the normal gate for initial enrollment and targeted key loss.
func IssueNormalGrant(req IssuerRequest, console io.Writer) error {
	dir, err := StateDirectory()
	if err != nil {
		return errors.New("cannot verify the deployed host state directory")
	}
	return IssueInitialCode(dir, console, func(digest []byte) error {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		conn, err := ConnectIssuer(ctx, req.Operator)
		if err != nil {
			return err
		}
		defer conn.Close(ctx)

		if req.CaseID != "" {
			_, err = conn.Exec(ctx, "SELECT admin_recovery.issue_password_key_loss($1::text::uuid,$2::text::uuid,$3::bytea)", req.CaseID, req.Principal, digest)
		} else {
			_, err = conn.Exec(ctx, "SELECT admin_recovery.issue_initial_grant($1::text::uuid,$2::bytea)", req.Principal, digest)
		}
		return err
	})
}
