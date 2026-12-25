//go:build windows

package winapi

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"
)

// Installed says whether the setup program with this ID has put this program
// where it is, rather than someone who has unpacked or built it.
func Installed(id string) bool {
	var folder [2 * syscall.MAX_PATH]uint16
	exe, err := os.Executable()
	return err == nil &&
		readValue(`Software\Microsoft\Windows\CurrentVersion\Uninstall\`+id+`_is1`, "InstallLocation", unsafe.Pointer(&folder), unsafe.Sizeof(folder)) &&
		strings.EqualFold(filepath.Clean(syscall.UTF16ToString(folder[:])), filepath.Dir(exe))
}

// Switch is a choice that the setup program offers as well, so it is in the
// registry.
type Switch struct {
	Key     string
	Name    string
	Default bool
}

// On returns the choice, or the default if there was none yet.
func (s Switch) On() bool {
	var on uint32
	if !readValue(s.Key, s.Name, unsafe.Pointer(&on), unsafe.Sizeof(on)) {
		return s.Default
	}
	return on != 0
}

// Set stores a choice.
func (s Switch) Set(on bool) error {
	var value [4]byte
	if on {
		value[0] = 1
	}
	return setValue(s.Key, s.Name, numberType, value[:])
}

// IsRunning says whether a program with this file name runs, or might.
func IsRunning(name string) bool {
	list, err := syscall.CreateToolhelp32Snapshot(syscall.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return true
	}
	defer CloseHandle(list)
	p := syscall.ProcessEntry32{Size: uint32(unsafe.Sizeof(syscall.ProcessEntry32{}))}
	for err = syscall.Process32First(list, &p); err == nil; err = syscall.Process32Next(list, &p) {
		if strings.EqualFold(syscall.UTF16ToString(p.ExeFile[:]), name) {
			return true
		}
	}
	return err != syscall.ERROR_NO_MORE_FILES
}

// OpenUnchanging opens a file that nobody can write to, replace or delete
// until it is closed.
func OpenUnchanging(path string) (*os.File, error) {
	h, err := syscall.CreateFile(UTF16(path), syscall.GENERIC_READ, syscall.FILE_SHARE_READ, nil, syscall.OPEN_EXISTING, syscall.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return nil, &os.PathError{Op: "open", Path: path, Err: err}
	}
	return os.NewFile(uintptr(h), path), nil
}
