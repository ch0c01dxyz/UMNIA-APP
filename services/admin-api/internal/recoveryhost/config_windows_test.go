package recoveryhost

import (
	"golang.org/x/sys/windows"
	"path/filepath"
	"testing"
)

func TestProgramFilesAncestors(t *testing.T) {
	path, err := windows.KnownFolderPath(windows.FOLDERID_ProgramFiles, 0)
	if err != nil {
		t.Fatal(err)
	}
	for {
		if err := stateObject(path, true, true); err != nil {
			t.Fatalf("protected ancestor %s: %v", path, err)
		}
		parent := filepath.Dir(path)
		if parent == path {
			break
		}
		path = parent
	}
}

func TestEnrollmentConfigTrustees(t *testing.T) {
	reader, err := windows.StringToSid("S-1-5-21-111-222-333-1001")
	if err != nil {
		t.Fatal(err)
	}
	other, err := windows.StringToSid("S-1-5-21-111-222-333-1002")
	if err != nil {
		t.Fatal(err)
	}
	if !configGrantAllowed(reader, windows.FILE_GENERIC_READ|windows.FILE_GENERIC_EXECUTE, reader) {
		t.Fatal("denied reader")
	}
	for _, access := range []uint32{windows.DELETE, windows.GENERIC_WRITE, windows.FILE_WRITE_DATA, windows.WRITE_DAC, windows.WRITE_OWNER, windows.FILE_WRITE_ATTRIBUTES} {
		if configGrantAllowed(reader, access, reader) {
			t.Fatal("reader has write rights")
		}
	}
	if configGrantAllowed(other, windows.FILE_GENERIC_READ, reader) || configGrantAllowed(reader, windows.FILE_GENERIC_READ, nil) {
		t.Fatal("unexpected config trustee")
	}
}
