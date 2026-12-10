package recoveryhost

import (
	"errors"
	"os"
	"path/filepath"
)

// LockTransition serializes cooperating host case writers, database restores and
// reopening. The protected sibling lock file is provisioned once and never replaced.
func LockTransition(dir string) (*os.File, error) {
	return lockTransition(dir, false)
}

func ReadTransition(dir string) (*os.File, error) {
	return lockTransition(dir, true)
}

func lockTransition(dir string, shared bool) (*os.File, error) {
	if err := verifyParents(dir); err != nil {
		return nil, err
	}
	path := dir + ".transition"
	if err := stateObject(path, false, false); err != nil {
		return nil, err
	}
	f, err := openTransitionFile(path, shared)
	if err != nil {
		return nil, err
	}
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() || st.Size() != 0 {
		f.Close()
		return nil, errors.New("invalid host transition lock")
	}
	return f, nil
}

// ReopenVerifiedCase requires the transition lock and the database readiness
// transaction to remain held by the caller. The normal marker supports retry
// after process or power failure at the publication boundary.
func ReopenVerifiedCase(dir, caseID string) error {
	return reopenCase(dir, caseID, stateObject)
}

func reopenCase(dir, caseID string, verify func(string, bool, bool) error) error {
	if err := verify(dir+".case", false, false); err != nil {
		return err
	}
	marker, err := verifiedMarker(dir, verify)
	if err != nil {
		return err
	}
	current, err := readLine(dir+".case", 36)
	if err != nil || !UUID.MatchString(caseID) || current != caseID {
		return errors.New("current host restore case differs")
	}
	if marker == "restore.lock" {
		if err := renameMarker(filepath.Join(dir, marker), filepath.Join(dir, "normal")); err != nil {
			return err
		}
	}
	return syncMarkerDirectory(dir)
}

func VerifiedNormal(dir string) error {
	marker, err := verifiedMarker(dir, stateObject)
	if err != nil {
		return err
	}
	if marker != "normal" {
		return errors.New("normal host gate required")
	}
	return nil
}

func verifiedMarker(dir string, verify func(string, bool, bool) error) (string, error) {
	if err := verify(dir, true, false); err != nil {
		return "", err
	}
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 1 {
		return "", errors.New("expected exactly one host marker")
	}
	marker := files[0].Name()
	if marker != "restore.lock" && marker != "normal" {
		return "", errors.New("unexpected host marker")
	}
	path := filepath.Join(dir, marker)
	if err := verify(path, false, false); err != nil {
		return "", err
	}
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() != 0 {
		return "", errors.New("invalid host marker")
	}
	return marker, nil
}

func verifyParents(dir string) error {
	for parent := filepath.Dir(dir); ; parent = filepath.Dir(parent) {
		if err := stateObject(parent, true, true); err != nil {
			return err
		}
		if filepath.Dir(parent) == parent {
			break
		}
	}
	return nil
}
