//go:build windows

// Package winapi holds the parts of the Windows API that the standard library
// lacks and that several packages here need. Calls that only one package needs
// live next to their use.
package winapi

import (
	"context"
	"encoding/binary"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"unicode/utf16"
	"unsafe"
)

var (
	Kernel32 = syscall.NewLazyDLL("kernel32.dll")
	User32   = syscall.NewLazyDLL("user32.dll")
	Shell32  = syscall.NewLazyDLL("shell32.dll")
	Advapi32 = syscall.NewLazyDLL("advapi32.dll")
)

// Windows looks for DLLs next to the program first, so a version.dll planted
// in the Downloads folder would be loaded from there. This limits the search
// to System32. kernel32 itself is always loaded already, and every other DLL
// here is loaded on first use, which comes later.
func init() {
	const searchSystem32 = 0x800
	Kernel32.NewProc("SetDefaultDllDirectories").Call(searchSystem32)
}

// UTF16 converts s for a call. Strings with a zero byte become empty.
func UTF16(s string) *uint16 {
	p, err := syscall.UTF16PtrFromString(s)
	if err != nil {
		p, _ = syscall.UTF16PtrFromString("")
	}
	return p
}

// CopyUTF16 fills dst with s, cut if need be, and always ends it with a zero.
func CopyUTF16(dst []uint16, s string) {
	n := copy(dst[:len(dst)-1], utf16.Encode([]rune(s)))
	dst[n] = 0
}

// FromUTF16 decodes little-endian UTF-16 bytes.
func FromUTF16(b []byte) string {
	u := make([]uint16, len(b)/2)
	for i := range u {
		u[i] = binary.LittleEndian.Uint16(b[2*i:])
	}
	return string(utf16.Decode(u))
}

// SystemFile returns the full path of a program in System32, so that nothing
// of the same name elsewhere on the PATH can take its place.
func SystemFile(name string) string {
	buf := make([]uint16, syscall.MAX_PATH)
	n, _, _ := Kernel32.NewProc("GetSystemDirectoryW").Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	return filepath.Join(syscall.UTF16ToString(buf[:n]), name)
}

// Hidden prepares a console program so that it shows no window. It is killed
// when ctx ends.
func Hidden(ctx context.Context, path string, args ...string) *exec.Cmd {
	const createNoWindow = 0x08000000
	c := exec.CommandContext(ctx, path, args...)
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
	return c
}

// RunElevated starts a program with administrator rights, for which Windows
// asks the person. It returns false if they say no.
func RunElevated(path string, args ...string) bool {
	const hide, lowestSuccess = 0, 33
	var line []string
	for _, a := range args {
		line = append(line, syscall.EscapeArg(a))
	}
	r, _, _ := Shell32.NewProc("ShellExecuteW").Call(0, uintptr(unsafe.Pointer(UTF16("runas"))), uintptr(unsafe.Pointer(UTF16(path))),
		uintptr(unsafe.Pointer(UTF16(strings.Join(line, " ")))), 0, hide)
	return r >= lowestSuccess
}

// AboveNormalPriority keeps this program going while the PC is swamped, which
// is when its recording matters most.
func AboveNormalPriority() {
	const aboveNormal = 0x8000
	self, _ := syscall.GetCurrentProcess()
	Kernel32.NewProc("SetPriorityClass").Call(uintptr(self), aboveNormal)
}

// OnlyInstance reports whether this is the first program in this Windows
// session to ask for name. The claim lasts until the program ends.
func OnlyInstance(name string) bool {
	h, _, err := Kernel32.NewProc("CreateMutexW").Call(0, 0, uintptr(unsafe.Pointer(UTF16(`Local\`+name))))
	return h != 0 && err != syscall.ERROR_ALREADY_EXISTS
}

// CloseHandle closes a handle that can only be read from, for which an error
// means nothing.
func CloseHandle(h syscall.Handle) { _ = syscall.CloseHandle(h) }
