package recoveryhost

import (
	"golang.org/x/sys/unix"
	"os"
)

func openTransitionFile(path string, shared bool) (*os.File, error) {
	access, mode := unix.O_RDWR, unix.LOCK_EX
	if shared {
		access, mode = unix.O_RDONLY, unix.LOCK_SH
	}
	fd, err := unix.Open(path, access|unix.O_CLOEXEC|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	f := os.NewFile(uintptr(fd), path)
	if err := unix.Flock(fd, mode|unix.LOCK_NB); err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

func renameMarker(from, to string) error {
	return unix.Renameat2(unix.AT_FDCWD, from, unix.AT_FDCWD, to, unix.RENAME_NOREPLACE)
}
func syncMarkerDirectory(dir string) error {
	f, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer f.Close()
	return f.Sync()
}
