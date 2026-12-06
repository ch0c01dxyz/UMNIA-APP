package main

import (
	"context"
	"crypto/rand"
	"errors"
	"flag"
	"fmt"
	"os"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

func run() error {
	checkConsole := flag.Bool("check-console", false, "check the physical console without connecting to PostgreSQL")
	operator := flag.String("operator", "", "dedicated local PostgreSQL enrollment login")
	principal := flag.String("principal", "", "stable UUID assigned to this staff enrollment")
	label := flag.String("label", "", "staff display label")
	reason := flag.String("reason", "", "case reference (no secrets)")
	flag.Parse()
	if *checkConsole {
		if flag.NArg() != 0 || flag.NFlag() != 1 {
			return errors.New("use --check-console by itself")
		}
		console, err := openLocalConsole()
		if err != nil {
			return errors.New("an active physical console with direct input and output is required")
		}
		defer console.Close()
		_, err = console.Write([]byte("Physical console check passed.\n"))
		return err
	}
	if flag.NArg() != 0 || !regexp.MustCompile("^umnia_enroll_[a-z0-9_]{1,50}$").MatchString(*operator) || *principal == "" || *label == "" || *reason == "" {
		return errors.New("supply --operator umnia_enroll_NAME, --principal UUID, --label and --reason")
	}
	// Only a passfile may influence connection setup. The endpoint stays local.
	for _, entry := range os.Environ() {
		name, _, _ := strings.Cut(entry, "=")
		if strings.HasPrefix(strings.ToUpper(name), "PG") && !strings.EqualFold(name, "PGPASSFILE") {
			return errors.New("clear PG environment overrides except PGPASSFILE")
		}
	}
	console, err := openLocalConsole()
	if err != nil {
		return errors.New("an active physical console with direct input and output is required")
	}
	defer console.Close()
	endpoint := "host=/var/run/postgresql port=5432"
	if runtime.GOOS == "windows" {
		endpoint = "host=127.0.0.1 port=5433"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	conn, err := pgx.Connect(ctx, endpoint+" dbname=umnia_admin sslmode=disable user="+*operator)
	if err != nil {
		return errors.New("could not connect using the named local enrollment login")
	}
	defer conn.Close(context.Background())
	var handle [32]byte
	rand.Read(handle[:])
	_, err = conn.Exec(ctx, "SELECT admin_provision.register_pending($1::text::uuid,$2,$3,$4)", *principal, *label, handle[:], *reason)
	if err != nil {
		return errors.New("registration was not confirmed; verify the operator and pending principal before retrying")
	}
	if _, err = console.Write([]byte("Pending registration confirmed. No grant issued.\n")); err != nil {
		return errors.New("registration committed but display failed; retry using the same principal UUID")
	}
	return nil
}
func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
