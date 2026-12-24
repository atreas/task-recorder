//go:build windows

package winapi

import (
	"os"
	"syscall"
	"unsafe"
)

// Startup is an entry in the list of programs that start when this person
// signs in.
type Startup struct {
	Name string
	Args string
}

const (
	currentUser = 0x80000001
	runKey      = `Software\Microsoft\Windows\CurrentVersion\Run`
)

func (s Startup) location() (key, name uintptr) {
	return uintptr(unsafe.Pointer(UTF16(runKey))), uintptr(unsafe.Pointer(UTF16(s.Name)))
}

// On says whether the entry exists.
func (s Startup) On() bool {
	const onlyStrings = 2
	key, name := s.location()
	r, _, _ := Advapi32.NewProc("RegGetValueW").Call(currentUser, key, name, onlyStrings, 0, 0, 0)
	return r == 0
}

// Set adds an entry for this program, or removes it.
func (s Startup) Set(on bool) error {
	key, name := s.location()
	if !on {
		r, _, _ := Advapi32.NewProc("RegDeleteKeyValueW").Call(currentUser, key, name)
		if e := syscall.Errno(r); r != 0 && e != syscall.ERROR_FILE_NOT_FOUND {
			return e
		}
		return nil
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	command, err := syscall.UTF16FromString(`"` + exe + `" ` + s.Args)
	if err != nil {
		return err
	}
	const stringType = 1
	r, _, _ := Advapi32.NewProc("RegSetKeyValueW").Call(currentUser, key, name, stringType, uintptr(unsafe.Pointer(&command[0])), uintptr(2*len(command)))
	if r != 0 {
		return syscall.Errno(r)
	}
	return nil
}
