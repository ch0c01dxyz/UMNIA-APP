package recoveryhost

import (
	"bytes"
	"errors"
	"testing"
)

func TestIssuerCommandsRejectWrongScope(t *testing.T) {
	const uuid = "17816c8e-1581-4d37-907b-9211841ad1d0"
	args := []string{"--operator", "umnia_issue_test", "--principal", uuid}
	_, _, err := OpenEnrollmentIssuerConsole(append(args, "--case", uuid))
	if err == nil || err.Error() != "supply --operator umnia_issue_NAME --principal UUID (lowercase UUID)" {
		t.Fatal("initial enrollment accepted restore case or reached host authentication")
	}
	for _, command := range []string{"admin-issue-recovery", "admin-issue-key-loss"} {
		_, _, err = OpenIssuerConsole(command, args)
		if err == nil || err.Error() != "supply --operator umnia_issue_NAME --case UUID --principal UUID (lowercase UUIDs)" {
			t.Fatalf("%s accepted missing case or reached host authentication", command)
		}
	}
}

func TestIssueCodeSuppressesDisplayAfterGateFailure(t *testing.T) {
	var console bytes.Buffer
	committed := false
	checkGate := func() error {
		if committed {
			return errors.New("gate closed")
		}
		return nil
	}
	err := IssueCode(&console, checkGate, func([]byte) error { committed = true; return nil })
	if err == nil || !committed || console.Len() != 0 {
		t.Fatal("displayed grant after host gate changed")
	}
}
