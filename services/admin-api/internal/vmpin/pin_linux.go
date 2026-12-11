//go:build linux && umnia_vm_pin

package vmpin

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"os/user"
	"strconv"
	"strings"
	"syscall"
)

// Set by the QA build to the SHA-256 of the target guest's /etc/machine-id file.
var machineIDHash string

func LoadKey() ([]byte, error) {
	fail := errors.New("protected recovery PIN configuration for umnia-acc is unavailable")
	machine, err := os.ReadFile("/etc/machine-id")
	host, hostErr := os.Hostname()
	vendor, vendorErr := os.ReadFile("/sys/class/dmi/id/sys_vendor")
	product, productErr := os.ReadFile("/sys/class/dmi/id/product_name")
	digest := sha256.Sum256(machine)
	if err != nil || hostErr != nil || host != "umnia-acc" || vendorErr != nil || productErr != nil || strings.TrimSpace(string(vendor)) != "Microsoft Corporation" || strings.TrimSpace(string(product)) != "Virtual Machine" || hex.EncodeToString(digest[:]) != machineIDHash {
		return nil, fail
	}
	const dir = "/etc/umnia"
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Sys().(*syscall.Stat_t).Uid != 0 || info.Mode().Perm()&0022 != 0 {
		return nil, fail
	}
	group, err := user.LookupGroup("umnia_admin_redeemer")
	if err != nil {
		return nil, fail
	}
	fd, err := syscall.Open(dir+"/vm-recovery-pin.key", syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, fail
	}
	file := os.NewFile(uintptr(fd), "vm-recovery-pin.key")
	defer file.Close()
	info, err = file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0440 || info.Size() != 32 {
		return nil, fail
	}
	stat := info.Sys().(*syscall.Stat_t)
	if stat.Uid != 0 || strconv.FormatUint(uint64(stat.Gid), 10) != group.Gid {
		return nil, fail
	}
	key := make([]byte, 32)
	if _, err = io.ReadFull(file, key); err != nil {
		return nil, fail
	}
	return key, nil
}

func Normalize(s string) (string, bool) {
	if len(s) == 9 && s[4] == ' ' {
		s = s[:4] + s[5:]
	}
	if len(s) != 8 {
		return "", false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return "", false
		}
	}
	return s, true
}

func Digest(key []byte, caseID string, binding []byte, pin string) [32]byte {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte("umnia-vm-recovery-pin-v1\x00"))
	mac.Write([]byte(caseID))
	mac.Write(binding)
	mac.Write([]byte(pin))
	return [32]byte(mac.Sum(nil))
}
