package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"unsafe"

	"github.com/jackc/pgx/v5"
	"golang.org/x/sys/windows"
)

func elevated() bool {
	token := windows.GetCurrentProcessToken()
	admin, err := windows.CreateWellKnownSid(windows.WinBuiltinAdministratorsSid)
	if err != nil || !token.IsElevated() {
		return false
	}
	member, err := windows.Token(0).IsMember(admin)
	return err == nil && member
}

func trustedSID(sid *windows.SID) bool {
	return sid != nil && (sid.IsWellKnown(windows.WinLocalSystemSid) || sid.IsWellKnown(windows.WinBuiltinAdministratorsSid))
}

// Provision the directory and both files with only SYSTEM and Administrators as trustees.
func privateObject(path string, directory bool) error {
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
		if ace.Header.AceType != windows.ACCESS_ALLOWED_ACE_TYPE || !trustedSID((*windows.SID)(unsafe.Pointer(&ace.SidStart))) {
			return errors.New("unexpected issuer ACL trustee")
		}
	}
	return nil
}

func issuerSetting(name string, limit int64) (string, error) {
	programFiles, err := windows.KnownFolderPath(windows.FOLDERID_ProgramFiles, 0)
	if err != nil {
		return "", err
	}
	dir := filepath.Join(programFiles, "UMNIA-Admin-Issuer")
	if err := privateObject(dir, true); err != nil {
		return "", err
	}
	path := filepath.Join(dir, name)
	if err := privateObject(path, false); err != nil {
		return "", err
	}
	return readLine(path, limit)
}

func stateDirectory() (string, error) {
	dir, err := issuerSetting("state-dir.txt", 32767)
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

func issuerConfig(operator string) (*pgx.ConnConfig, error) {
	password, err := issuerSetting(operator+".secret", 1024)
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
