package recoveryhost

import (
	"errors"
	"flag"
	"github.com/ch0c01dxyz/umnia/services/admin-api/internal/physicalconsole"
	"io"
	"os"
	"regexp"
	"strings"
)

type IssuerRequest struct{ Operator, CaseID, Principal string }

var issuerName = regexp.MustCompile("^umnia_issue_[a-z0-9_]{1,50}$")

func OpenIssuerConsole(command string, args []string) (IssuerRequest, io.WriteCloser, error) {
	var operator, caseID, principal string
	flags := flag.NewFlagSet(command, flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.StringVar(&operator, "operator", "", "dedicated issuer login")
	flags.StringVar(&caseID, "case", "", "current restore case")
	flags.StringVar(&principal, "principal", "", "approved principal")
	if flags.Parse(args) != nil || flags.NArg() != 0 || !issuerName.MatchString(operator) ||
		!UUID.MatchString(caseID) || !UUID.MatchString(principal) {
		return IssuerRequest{}, nil, errors.New("supply --operator umnia_issue_NAME --case UUID --principal UUID (lowercase UUIDs)")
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
