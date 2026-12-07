package recoveryhost

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"unsafe"

	"github.com/jackc/pgx/v5"
	"golang.org/x/sys/windows"
)

func trustedSID(sid *windows.SID) bool {
	return sid != nil && (sid.IsWellKnown(windows.WinLocalSystemSid) || sid.IsWellKnown(windows.WinBuiltinAdministratorsSid))
}

const (
	enrollmentAccount = "UmniaInitialRedeemer"
	signinAccount     = "UmniaAdminSignin"
	readAccess        = windows.FILE_GENERIC_READ | windows.GENERIC_READ
	readExecuteAccess = readAccess | windows.FILE_GENERIC_EXECUTE | windows.GENERIC_EXECUTE
	traverseAccess    = windows.FILE_TRAVERSE | windows.FILE_READ_ATTRIBUTES | windows.READ_CONTROL | windows.SYNCHRONIZE
)

type configAccess struct {
	readers     []*windows.SID
	mask        uint32
	inheritable bool
}

func privateObject(path string, directory bool, access configAccess) error {
	st, err := os.Lstat(path)
	if err != nil || st.IsDir() != directory || (!directory && !st.Mode().IsRegular()) {
		return errors.New("invalid issuer object")
	}
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	attrs, err := windows.GetFileAttributes(name)
	if err != nil || attrs&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		return errors.New("unexpected issuer reparse point")
	}
	sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return err
	}
	owner, _, err := sd.Owner()
	if err != nil || !trustedSID(owner) {
		return errors.New("untrusted issuer object owner")
	}
	acl, _, err := sd.DACL()
	if err != nil || acl == nil || acl.AceCount == 0 {
		return errors.New("invalid issuer ACL")
	}
	for i := uint16(0); i < acl.AceCount; i++ {
		var ace *windows.ACCESS_ALLOWED_ACE
		if err := windows.GetAce(acl, uint32(i), &ace); err != nil {
			return err
		}
		if ace.Header.AceType != windows.ACCESS_ALLOWED_ACE_TYPE || !access.permits((*windows.SID)(unsafe.Pointer(&ace.SidStart)), uint32(ace.Mask), ace.Header.AceFlags) {
			return errors.New("unexpected issuer ACL trustee")
		}
	}
	return nil
}

func (access configAccess) permits(sid *windows.SID, mask uint32, flags byte) bool {
	if trustedSID(sid) {
		return true
	}
	const inheritance = windows.OBJECT_INHERIT_ACE | windows.CONTAINER_INHERIT_ACE | windows.INHERIT_ONLY_ACE
	if mask&^access.mask != 0 || (!access.inheritable && flags&inheritance != 0) {
		return false
	}
	for _, reader := range access.readers {
		if reader != nil && sid.Equals(reader) {
			return true
		}
	}
	return false
}

func localReaderSID(account string) (*windows.SID, error) {
	machine, err := windows.ComputerName()
	if err != nil {
		return nil, err
	}
	sid, domain, kind, err := windows.LookupSID("", machine+"\\"+account)
	if errors.Is(err, windows.ERROR_NONE_MAPPED) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if kind != windows.SidTypeUser || !strings.EqualFold(machine, domain) {
		return nil, errors.New("unexpected enrollment account")
	}
	return sid, nil
}
func configReader(directory string) (*windows.SID, error) {
	expectedAccount := enrollmentAccount
	if directory == "UMNIA-Admin-Signin" {
		expectedAccount = signinAccount
	} else if directory != "UMNIA-Admin-Enrollment" {
		return nil, nil
	}
	token := windows.GetCurrentProcessToken()
	user, err := token.GetTokenUser()
	if err != nil {
		return nil, err
	}
	expectedDomain, err := windows.ComputerName()
	if err != nil {
		return nil, err
	}
	account, domain, kind, err := user.User.Sid.LookupAccount("")
	if err != nil || kind != windows.SidTypeUser || !strings.EqualFold(domain, expectedDomain) || !strings.EqualFold(account, expectedAccount) || token.IsElevated() {
		return nil, errors.New("run as the dedicated ordinary local enrollment account")
	}
	groups, err := token.GetTokenGroups()
	if err != nil {
		return nil, err
	}
	for _, group := range groups.AllGroups() {
		if group.Sid.IsWellKnown(windows.WinBuiltinAdministratorsSid) {
			return nil, errors.New("enrollment account must not be an administrator")
		}
	}
	return user.User.Sid, nil
}

func privateSetting(directory, name string, limit int64) (string, error) {
	reader, err := configReader(directory)
	if err != nil {
		return "", err
	}
	programFiles, err := windows.KnownFolderPath(windows.FOLDERID_ProgramFiles, 0)
	if err != nil {
		return "", err
	}
	dir := filepath.Join(programFiles, directory)
	dirAccess := configAccess{readers: []*windows.SID{reader}, mask: readExecuteAccess, inheritable: true}
	fileAccess := dirAccess
	if directory == "UMNIA-Admin-Issuer" {
		var readers []*windows.SID
		for _, account := range []string{enrollmentAccount, signinAccount} {
			sid, err := localReaderSID(account)
			if err != nil {
				return "", err
			}
			if sid != nil {
				readers = append(readers, sid)
			}
		}
		dirAccess = configAccess{readers: readers, mask: traverseAccess}
		if name == "state-dir.txt" {
			fileAccess = configAccess{readers: readers, mask: readAccess}
		}
	}
	if directory == "UMNIA-Admin-Issuer" || reader != nil {
		if err := verifyParents(dir); err != nil {
			return "", err
		}
	}
	if err := privateObject(dir, true, dirAccess); err != nil {
		return "", err
	}
	path := filepath.Join(dir, name)
	if err := privateObject(path, false, fileAccess); err != nil {
		return "", err
	}
	return readLine(path, limit)
}

func StateDirectory() (string, error) {
	dir, err := privateSetting("UMNIA-Admin-Issuer", "state-dir.txt", 32767)
	if err != nil || !filepath.IsAbs(dir) || filepath.Clean(dir) != dir || len(filepath.VolumeName(dir)) != 2 ||
		strings.Contains(dir[2:], ":") || len(dir) <= 3 {
		return "", errors.New("expected the deployed absolute local state directory")
	}
	root, err := windows.UTF16PtrFromString(filepath.VolumeName(dir) + "\\")
	if err != nil || windows.GetDriveType(root) != windows.DRIVE_FIXED {
		return "", errors.New("expected a fixed local drive")
	}
	return dir, nil
}

func NormalStateDirectory(directory string) (string, error) {
	if _, err := configReader(directory); err != nil {
		return "", err
	}
	return StateDirectory()
}

func DBConfig(directory, operator string) (*pgx.ConnConfig, error) {
	password, err := privateSetting(directory, operator+".secret", 1024)
	if err != nil {
		return nil, err
	}
	// Suppress home/passfile lookup and require a server that proves the SCRAM secret.
	cfg, err := pgx.ParseConfig("host=127.0.0.1 port=5433 dbname=umnia_admin sslmode=disable require_auth=scram-sha-256 password=unused user=" + operator)
	if err == nil {
		cfg.Password = password
	}
	return cfg, err
}

func TLSFiles(directory string) (cert, key string, err error) {
	base, err := windows.KnownFolderPath(windows.FOLDERID_ProgramFiles, 0)
	if err != nil {
		return "", "", err
	}

	dir := filepath.Join(base, directory)
	reader, err := configReader(directory)
	if err != nil {
		return "", "", err
	}
	if reader != nil {
		if err := verifyParents(dir); err != nil {
			return "", "", err
		}
	}
	access := configAccess{readers: []*windows.SID{reader}, mask: readExecuteAccess, inheritable: true}
	cert, key = filepath.Join(dir, "tls.crt"), filepath.Join(dir, "tls.key")
	if err := privateObject(dir, true, access); err != nil {
		return "", "", err
	}
	if err := privateObject(cert, false, access); err != nil {
		return "", "", err
	}
	if err := privateObject(key, false, access); err != nil {
		return "", "", err
	}
	return cert, key, nil
}

// The drive root can allow creation of unrelated siblings. A user must never be
// able to remove an existing child, rewrite a marker, or take over its ancestry.
func stateObject(path string, directory, ancestor bool) error {
	st, err := os.Lstat(path)
	if err != nil || st.IsDir() != directory || (!directory && !st.Mode().IsRegular()) {
		return errors.New("invalid restore state object")
	}
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	attrs, err := windows.GetFileAttributes(name)
	if err != nil || attrs&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		return errors.New("untrusted restore state path")
	}
	sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return err
	}
	// Windows system directories can be owned and serviced by TrustedInstaller.
	trusted := func(sid *windows.SID) bool {
		return trustedSID(sid) || sid != nil && sid.String() == "S-1-5-80-956008885-3418522649-1831038044-1853292631-2271478464"
	}
	owner, _, err := sd.Owner()
	if err != nil || !trusted(owner) {
		return errors.New("untrusted restore state owner")
	}
	acl, _, err := sd.DACL()
	if err != nil || acl == nil {
		return errors.New("untrusted restore state ACL")
	}
	const fileDeleteChild = 0x0040 // FILE_DELETE_CHILD on directory objects.
	unsafeMask := uint32(windows.GENERIC_ALL | windows.GENERIC_WRITE | windows.DELETE | windows.WRITE_DAC | windows.WRITE_OWNER | fileDeleteChild | windows.FILE_WRITE_ATTRIBUTES | windows.FILE_WRITE_EA)
	if !ancestor {
		unsafeMask |= windows.FILE_WRITE_DATA | windows.FILE_APPEND_DATA
	}
	for i := uint16(0); i < acl.AceCount; i++ {
		var ace *windows.ACCESS_ALLOWED_ACE
		if err := windows.GetAce(acl, uint32(i), &ace); err != nil {
			return err
		}
		if ace.Header.AceFlags&windows.INHERIT_ONLY_ACE != 0 || ace.Header.AceType == windows.ACCESS_DENIED_ACE_TYPE {
			continue
		}
		if ace.Header.AceType != windows.ACCESS_ALLOWED_ACE_TYPE || uint32(ace.Mask)&unsafeMask != 0 && !trusted((*windows.SID)(unsafe.Pointer(&ace.SidStart))) {
			return errors.New("untrusted restore state ACL trustee")
		}
	}
	return nil
}
