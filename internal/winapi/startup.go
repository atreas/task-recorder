//go:build windows

package winapi

import (
	"os"
	"strings"
	"syscall"
	"unsafe"
)

// Startup is an entry in the list of programs that start when this person
// signs in.
type Startup struct {
	Name string
	Args string
}

const currentUser = 0x80000001

var startupKey = `Software\Microsoft\Windows\CurrentVersion\Run` // tests use another

func (s Startup) command() (string, error) {
	exe, err := os.Executable()
	return `"` + exe + `" ` + s.Args, err
}

// On says whether the entry exists and starts this program, rather than a copy
// of it in another folder.
func (s Startup) On() bool {
	const onlyStrings = 2
	stored := make([]uint16, 2*syscall.MAX_PATH)
	size := uint32(2 * len(stored))
	r, _, _ := Advapi32.NewProc("RegGetValueW").Call(currentUser, uintptr(unsafe.Pointer(UTF16(startupKey))), uintptr(unsafe.Pointer(UTF16(s.Name))),
		onlyStrings, 0, uintptr(unsafe.Pointer(&stored[0])), uintptr(unsafe.Pointer(&size)))
	command, err := s.command()
	return r == 0 && err == nil && strings.EqualFold(syscall.UTF16ToString(stored), command)
}

// Set adds an entry for this program, or removes it.
func (s Startup) Set(on bool) error {
	if !on {
		r, _, _ := Advapi32.NewProc("RegDeleteKeyValueW").Call(currentUser, uintptr(unsafe.Pointer(UTF16(startupKey))), uintptr(unsafe.Pointer(UTF16(s.Name))))
		if e := syscall.Errno(r); r != 0 && e != syscall.ERROR_FILE_NOT_FOUND {
			return e
		}
		return nil
	}
	command, err := s.command()
	if err != nil {
		return err
	}
	value, err := syscall.UTF16FromString(command)
	if err != nil {
		return err
	}
	const stringType = 1
	r, _, _ := Advapi32.NewProc("RegSetKeyValueW").Call(currentUser, uintptr(unsafe.Pointer(UTF16(startupKey))), uintptr(unsafe.Pointer(UTF16(s.Name))),
		stringType, uintptr(unsafe.Pointer(&value[0])), uintptr(2*len(value)))
	if r != 0 {
		return syscall.Errno(r)
	}
	return nil
}
