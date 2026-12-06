package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/ch0c01dxyz/umnia/services/admin-api/internal/physicalconsole"
	"github.com/jackc/pgx/v5"
)

var uuidText = regexp.MustCompile("^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$")
var issuerName = regexp.MustCompile("^umnia_issue_[a-z0-9_]{1,50}$")

func readLine(path string, max int64) (string, error) {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return "", errors.New("expected a regular local file")
	}
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !os.SameFile(info, opened) {
		return "", errors.New("file changed during inspection")
	}
	data, err := io.ReadAll(io.LimitReader(f, max+3))
	if err != nil {
		return "", err
	}
	s := strings.TrimSuffix(strings.TrimSuffix(string(data), "\n"), "\r")
	if s == "" || int64(len(s)) > max || strings.ContainsAny(s, "\x00\r\n") {
		return "", errors.New("expected one bounded line")
	}
	return s, nil
}

func checkCase(dir, caseID string) error {
	closed := errors.New("verify the protected host lock and current restore case")
	st, err := os.Lstat(dir)
	if err != nil || !st.IsDir() {
		return closed
	}
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 1 || files[0].Name() != "restore.lock" {
		return closed
	}
	st, err = os.Lstat(filepath.Join(dir, "restore.lock"))
	if err != nil || !st.Mode().IsRegular() || st.Size() != 0 {
		return closed
	}
	current, err := readLine(dir+".case", 36)
	if err != nil || current != caseID {
		return closed
	}
	return nil
}

func run() error {
	var operator, caseID, principal string
	flags := flag.NewFlagSet("admin-issue-recovery", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.StringVar(&operator, "operator", "", "dedicated issuer login")
	flags.StringVar(&caseID, "case", "", "current restore case")
	flags.StringVar(&principal, "principal", "", "approved principal")
	if flags.Parse(os.Args[1:]) != nil || flags.NArg() != 0 || !issuerName.MatchString(operator) ||
		!uuidText.MatchString(caseID) || !uuidText.MatchString(principal) {
		return errors.New("supply --operator umnia_issue_NAME --case UUID --principal UUID (lowercase UUIDs)")
	}
	if !elevated() {
		return errors.New("an OS administrator at the physical console is required")
	}
	console, err := physicalconsole.Open()
	if err != nil {
		return errors.New("physical console unavailable")
	}
	defer console.Close()
	for _, entry := range os.Environ() {
		name, _, _ := strings.Cut(entry, "=")
		if strings.HasPrefix(strings.ToUpper(name), "PG") {
			return errors.New("clear PostgreSQL environment overrides")
		}
	}
	dir, err := stateDirectory()
	if err != nil {
		return errors.New("cannot verify the deployed host state directory")
	}
	if err := checkCase(dir, caseID); err != nil {
		return err
	}
	cfg, err := issuerConfig(operator)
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
