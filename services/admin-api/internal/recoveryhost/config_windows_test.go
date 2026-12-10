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
	access := configAccess{readers: []*windows.SID{reader}, mask: readExecuteAccess, inheritable: true}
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
	traverse := configAccess{readers: []*windows.SID{sid}, mask: traverseAccess}
	if !traverse.permits(sid, traverseAccess, 0) || traverse.permits(sid, windows.FILE_LIST_DIRECTORY, 0) || traverse.permits(sid, traverseAccess, windows.OBJECT_INHERIT_ACE) {
		t.Fatal("issuer directory granted more than non-inherited traversal")
	}
	pointer := configAccess{readers: []*windows.SID{sid}, mask: readAccess}
	if !pointer.permits(sid, windows.FILE_GENERIC_READ, 0) || pointer.permits(sid, windows.FILE_GENERIC_EXECUTE, 0) || (configAccess{}).permits(sid, windows.FILE_GENERIC_READ, 0) {
		t.Fatal("unexpected issuer file access")
	}
}

func TestSharedStateHasTwoReadersAndSecretsStaySeparate(t *testing.T) {
	a, err := windows.StringToSid("S-1-5-21-111-222-333-1001")
	if err != nil {
		t.Fatal(err)
	}
	b, err := windows.StringToSid("S-1-5-21-111-222-333-1002")
	if err != nil {
		t.Fatal(err)
	}
	common := configAccess{readers: []*windows.SID{a, b}, mask: readAccess}
	signin := configAccess{readers: []*windows.SID{b}, mask: readAccess}
	if !common.permits(a, windows.FILE_GENERIC_READ, 0) || !common.permits(b, windows.FILE_GENERIC_READ, 0) || signin.permits(a, windows.FILE_GENERIC_READ, 0) || common.permits(b, windows.WRITE_OWNER, 0) {
		t.Fatal("invalid sign-in reader scope")
	}
}
