//go:build windows

package winapi

import (
	"os"
	"strings"
	"syscall"
	"unsafe"
)

// Startup is an entry in the list of programs that start when this person
// signs in. The setup program makes the same one, see setup/TaskRecorder.iss.
type Startup struct {
	Name string
	Args string
}

const (
	currentUser = 0x80000001

	stringType = 1
	binaryType = 3
	numberType = 4
)

// Tests use other keys.
var (
	startupKey = `Software\Microsoft\Windows\CurrentVersion\Run`
	// Turning a program off in Task Manager or in the settings of Windows does
	// not remove its entry. It makes the first byte of a value here odd.
	switchKey = `Software\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\Run`
)

func (s Startup) command() (string, error) {
	exe, err := os.Executable()
	return `"` + exe + `" ` + s.Args, err
}

// On says whether Windows will start this program, rather than a copy of it in
// another folder.
func (s Startup) On() bool {
	var stored [2 * syscall.MAX_PATH]uint16
	var turnedOff [64]byte
	command, err := s.command()
	return err == nil &&
		readValue(startupKey, s.Name, unsafe.Pointer(&stored), unsafe.Sizeof(stored)) &&
		strings.EqualFold(syscall.UTF16ToString(stored[:]), command) &&
		!(readValue(switchKey, s.Name, unsafe.Pointer(&turnedOff), unsafe.Sizeof(turnedOff)) && turnedOff[0]&1 == 1)
}

// Set adds an entry for this program, or removes it.
func (s Startup) Set(on bool) error {
	if err := deleteValue(switchKey, s.Name); err != nil {
		return err
	}
	if !on {
		return deleteValue(startupKey, s.Name)
	}
	command, err := s.command()
	if err != nil {
		return err
	}
	value, err := syscall.UTF16FromString(command)
	if err != nil {
		return err
	}
	return setValue(startupKey, s.Name, stringType, unsafe.Slice((*byte)(unsafe.Pointer(&value[0])), 2*len(value)))
}

// readValue returns false if there is no such value, or no room for it.
func readValue(key, name string, to unsafe.Pointer, room uintptr) bool {
	const anyOfThem = 2 | 8 | 16
	size := uint32(room)
	r, _, _ := Advapi32.NewProc("RegGetValueW").Call(currentUser, uintptr(unsafe.Pointer(UTF16(key))), uintptr(unsafe.Pointer(UTF16(name))),
		anyOfThem, 0, uintptr(to), uintptr(unsafe.Pointer(&size)))
	return r == 0
}

func setValue(key, name string, kind uintptr, value []byte) error {
	r, _, _ := Advapi32.NewProc("RegSetKeyValueW").Call(currentUser, uintptr(unsafe.Pointer(UTF16(key))), uintptr(unsafe.Pointer(UTF16(name))),
		kind, uintptr(unsafe.Pointer(&value[0])), uintptr(len(value)))
	if r != 0 {
		return syscall.Errno(r)
	}
	return nil
}

func deleteValue(key, name string) error {
	r, _, _ := Advapi32.NewProc("RegDeleteKeyValueW").Call(currentUser, uintptr(unsafe.Pointer(UTF16(key))), uintptr(unsafe.Pointer(UTF16(name))))
	if e := syscall.Errno(r); r != 0 && e != syscall.ERROR_FILE_NOT_FOUND {
		return e
	}
	return nil
}
