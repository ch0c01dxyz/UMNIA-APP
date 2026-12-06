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
	access := configAccess{reader: reader, mask: readExecuteAccess, inheritable: true}
	if !access.permits(reader, windows.FILE_GENERIC_READ|windows.FILE_GENERIC_EXECUTE, 0) {
		t.Fatal("denied reader")
	}
	for _, bit := range []uint32{windows.DELETE, windows.GENERIC_WRITE, windows.FILE_WRITE_DATA, windows.WRITE_DAC, windows.WRITE_OWNER, windows.FILE_WRITE_ATTRIBUTES} {
		if access.permits(reader, bit, 0) {
			t.Fatal("reader has write rights")
		}
	}
	if access.permits(other, windows.FILE_GENERIC_READ, 0) || (configAccess{}).permits(reader, windows.FILE_GENERIC_READ, 0) {
		t.Fatal("unexpected config trustee")
	}
}

func TestIssuerDirectoryExposesOnlyStatePointer(t *testing.T) {
	sid, err := windows.StringToSid("S-1-5-21-111-222-333-1001")
	if err != nil {
		t.Fatal(err)
	}
	traverse := configAccess{reader: sid, mask: traverseAccess}
	if !traverse.permits(sid, traverseAccess, 0) || traverse.permits(sid, windows.FILE_LIST_DIRECTORY, 0) || traverse.permits(sid, traverseAccess, windows.OBJECT_INHERIT_ACE) {
		t.Fatal("issuer directory granted more than non-inherited traversal")
	}
	pointer := configAccess{reader: sid, mask: readAccess}
	if !pointer.permits(sid, windows.FILE_GENERIC_READ, 0) || pointer.permits(sid, windows.FILE_GENERIC_EXECUTE, 0) || (configAccess{}).permits(sid, windows.FILE_GENERIC_READ, 0) {
		t.Fatal("unexpected issuer file access")
	}
}
