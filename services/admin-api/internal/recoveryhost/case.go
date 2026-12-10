package recoveryhost

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var UUID = regexp.MustCompile("^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$")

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

func CurrentCase(dir string) (string, error) {
	closed := errors.New("verify the protected host lock and current restore case")
	st, err := os.Lstat(dir)
	if err != nil || !st.IsDir() {
		return "", closed
	}
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 1 || files[0].Name() != "restore.lock" {
		return "", closed
	}
	st, err = os.Lstat(filepath.Join(dir, "restore.lock"))
	if err != nil || !st.Mode().IsRegular() || st.Size() != 0 {
		return "", closed
	}
	current, err := readLine(dir+".case", 36)
	if err != nil || !UUID.MatchString(current) {
		return "", closed
	}
	return current, nil
}

// VerifiedCase validates each object before using the locked host case.
func VerifiedCase(dir string) (string, error) {
	for _, name := range []string{dir, dir + ".case", filepath.Join(dir, "restore.lock")} {
		if err := stateObject(name, name == dir, false); err != nil {
			return "", err
		}
	}
	for parent := filepath.Dir(dir); ; parent = filepath.Dir(parent) {
		if err := stateObject(parent, true, true); err != nil {
			return "", err
		}
		if filepath.Dir(parent) == parent {
			break
		}
	}
	return CurrentCase(dir)
}
