package main

import (
	"errors"
	"io"
	"os"
	"regexp"
	"strings"
	"syscall"
	"unsafe"
)

func activeVT(f *os.File) bool {
	b, err := os.ReadFile("/sys/class/tty/tty0/active")
	name := strings.TrimSpace(string(b))
	if err != nil || !regexp.MustCompile("^tty[1-9][0-9]*$").MatchString(name) {
		return false
	}
	vt, err := os.Stat("/dev/" + name)
	if err != nil {
		return false
	}
	for _, s := range []*os.File{os.Stdin, os.Stdout, os.Stderr, f} {
		info, err := s.Stat()
		if err != nil || !os.SameFile(vt, info) {
			return false
		}
	}
	var fg int32
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), syscall.TIOCGPGRP, uintptr(unsafe.Pointer(&fg)))
	return errno == 0 && int(fg) == syscall.Getpgrp()
}

type physicalConsole struct{ *os.File }

func (c physicalConsole) Write(p []byte) (int, error) {
	if !activeVT(c.File) {
		return 0, errors.New("inactive console")
	}
	return c.File.Write(p)
}
func openLocalConsole() (io.WriteCloser, error) {
	if !activeVT(os.Stdout) {
		return nil, errors.New("physical console required")
	}
	f, err := os.OpenFile("/proc/self/fd/1", os.O_WRONLY, 0)
	if err != nil || !activeVT(f) {
		if f != nil {
			f.Close()
		}
		return nil, errors.New("could not open active console")
	}
	return physicalConsole{f}, nil
}
