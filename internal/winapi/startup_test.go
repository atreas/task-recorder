//go:build windows

package winapi

import (
	"syscall"
	"testing"
	"unsafe"
)

func TestStartup(t *testing.T) {
	startupKey, switchKey = `Software\TaskRecorderTest`, `Software\TaskRecorderTest`
	defer Advapi32.NewProc("RegDeleteKeyW").Call(currentUser, uintptr(unsafe.Pointer(UTF16(startupKey))))
	s := Startup{Name: "Test", Args: "--background"}
	if s.On() {
		t.Error("on before it was set")
	}
	if err := s.Set(true); err != nil || !s.On() {
		t.Errorf("not on after it was set: %v", err)
	}
	if other := (Startup{Name: "Test", Args: "--other"}); other.On() {
		t.Error("an entry with another command counts as on")
	}
	for range 2 { // removing it again is no error
		if err := s.Set(false); err != nil || s.On() {
			t.Errorf("still on after it was removed: %v", err)
		}
	}
}

// Task Manager and the settings of Windows can turn a program off as well.
func TestStartupTurnedOffInWindows(t *testing.T) {
	startupKey, switchKey = `Software\TaskRecorderTest`, `Software\TaskRecorderTestSwitch`
	for _, key := range []string{startupKey, switchKey} {
		defer Advapi32.NewProc("RegDeleteKeyW").Call(currentUser, uintptr(unsafe.Pointer(UTF16(key))))
	}
	s := Startup{Name: "Test", Args: "--background"}
	turn := func(on byte) {
		if err := setValue(switchKey, s.Name, binaryType, []byte{on, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0}); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Set(true); err != nil {
		t.Fatal(err)
	}
	if turn(2); !s.On() {
		t.Error("off, although it was turned on in Windows")
	}
	if turn(3); s.On() {
		t.Error("on, although it was turned off in Windows")
	}
	if err := s.Set(true); err != nil || !s.On() {
		t.Errorf("turning it on here does not outdo Windows: %v", err)
	}
}

func TestCopyUTF16(t *testing.T) {
	var dst [4]uint16
	for in, want := range map[string]string{"ab": "ab", "abcdef": "abc", "": ""} {
		if CopyUTF16(dst[:], in); syscall.UTF16ToString(dst[:]) != want {
			t.Errorf("%q became %q", in, syscall.UTF16ToString(dst[:]))
		}
	}
}
