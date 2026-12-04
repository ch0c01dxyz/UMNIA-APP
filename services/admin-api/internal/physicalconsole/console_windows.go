package physicalconsole

import (
	"errors"
	"io"
	"os"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var kernel = windows.NewLazySystemDLL("kernel32.dll")
var user32 = windows.NewLazySystemDLL("user32.dll")

func activeConsole() bool {
	active, _, _ := kernel.NewProc("WTSGetActiveConsoleSessionId").Call()
	var session uint32
	ok, _, _ := kernel.NewProc("ProcessIdToSessionId").Call(uintptr(os.Getpid()), uintptr(unsafe.Pointer(&session)))
	if ok == 0 || uint32(active) == 0xffffffff || uint32(active) != session {
		return false
	}
	window, _, _ := kernel.NewProc("GetConsoleWindow").Call()
	visible, _, _ := user32.NewProc("IsWindowVisible").Call(window)
	foreground, _, _ := user32.NewProc("GetForegroundWindow").Call()
	if window == 0 || visible == 0 || foreground != window {
		return false
	}
	for _, f := range []*os.File{os.Stdin, os.Stdout, os.Stderr} {
		var mode uint32
		if syscall.GetConsoleMode(syscall.Handle(f.Fd()), &mode) != nil {
			return false
		}
	}
	return true
}

type physicalConsole struct{ *os.File }

func (c physicalConsole) Write(p []byte) (int, error) {
	if !activeConsole() {
		return 0, errors.New("inactive console")
	}
	return c.File.Write(p)
}
func Open() (io.WriteCloser, error) {
	if !activeConsole() {
		return nil, errors.New("physical console required")
	}
	f, err := os.OpenFile("CONOUT$", os.O_WRONLY, 0)
	if err != nil {
		return nil, err
	}
	return physicalConsole{f}, nil
}
