package recoveryhost

import (
	"context"
	"errors"
	"net"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"syscall"

	"github.com/jackc/pgx/v5"
	"golang.org/x/sys/unix"
)

func StateDirectory() (string, error) { return "/etc/umnia/admin-state", nil }

func NormalStateDirectory(directory string) (string, error) {
	if directory == "UMNIA-Admin-Signin" {
		u, err := user.LookupId(strconv.Itoa(os.Geteuid()))
		if err != nil || os.Geteuid() == 0 || u.Username != "umnia_admin_signin" {
			return "", errors.New("dedicated ordinary local sign-in account required")
		}
	}
	return StateDirectory()
}

func DBConfig(directory, operator string) (*pgx.ConnConfig, error) {
	const socketDir = "/var/run/postgresql"
	pgUser, err := user.Lookup("postgres")
	if err != nil {
		return nil, err
	}
	pgUID, err := strconv.ParseUint(pgUser.Uid, 10, 32)
	if err != nil {
		return nil, err
	}
	st, err := os.Lstat(socketDir)
	if err != nil || !st.IsDir() || st.Mode().Perm()&0002 != 0 {
		return nil, errors.New("untrusted PostgreSQL socket directory")
	}
	owner := st.Sys().(*syscall.Stat_t).Uid
	if owner != uint32(pgUID) && owner != 0 {
		return nil, errors.New("unexpected PostgreSQL socket directory owner")
	}
	// Explicit credentials suppress implicit passfile lookup. Linux uses OS peer auth.
	cfg, err := pgx.ParseConfig("host=" + socketDir + " port=5432 sslmode=disable dbname=umnia_admin require_auth=none password=unused user=" + operator)
	if err != nil {
		return nil, err
	}
	cfg.Password = ""
	cfg.DialFunc = func(ctx context.Context, network, addr string) (net.Conn, error) {
		if network != "unix" || addr != socketDir+"/.s.PGSQL.5432" {
			return nil, errors.New("unexpected PostgreSQL endpoint")
		}
		conn, err := (&net.Dialer{}).DialContext(ctx, network, addr)
		if err != nil {
			return nil, err
		}
		sock, err := conn.(*net.UnixConn).SyscallConn()
		if err == nil {
			var peer *unix.Ucred
			var peerErr error
			err = sock.Control(func(fd uintptr) {
				peer, peerErr = unix.GetsockoptUcred(int(fd), unix.SOL_SOCKET, unix.SO_PEERCRED)
			})
			if err == nil && peerErr == nil && peer.Uid == uint32(pgUID) {
				return conn, nil
			}
		}
		conn.Close()
		return nil, errors.New("unverified PostgreSQL peer")
	}
	return cfg, nil
}

func TLSFiles(directory string) (cert, key string, err error) {
	return tlsFilesUnder("/etc/umnia", directory)
}

func tlsFilesUnder(base, directory string) (cert, key string, err error) {
	dir := filepath.Join(base, "admin-recovery")
	if directory == "UMNIA-Admin-Signin" {
		dir = filepath.Join(base, "admin-signin")
	} else if directory == "UMNIA-Admin-Enrollment" {
		dir = filepath.Join(base, "admin-enrollment")
	}
	cert, key = dir+"/tls.crt", dir+"/tls.key"
	for _, path := range []string{base, dir, cert, key} {
		info, err := os.Lstat(path)
		if err != nil {
			return "", "", err
		}
		mode := info.Mode()
		if info.Sys().(*syscall.Stat_t).Uid != 0 || mode.Perm()&0022 != 0 ||
			((path == cert || path == key) && !mode.IsRegular()) ||
			((path == dir || path == base) && !mode.IsDir()) ||
			(path == key && (mode.Perm()&0007 != 0 || (mode.Perm()&0040 != 0 && info.Sys().(*syscall.Stat_t).Gid != uint32(os.Getegid())))) {
			return "", "", errors.New("untrusted recovery TLS configuration")
		}
	}
	return cert, key, nil
}

func stateObject(path string, directory, ancestor bool) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if info.Sys().(*syscall.Stat_t).Uid != 0 || info.Mode().Perm()&0022 != 0 || info.IsDir() != directory || (!directory && !info.Mode().IsRegular()) {
		return errors.New("untrusted restore state object")
	}
	return nil
}
