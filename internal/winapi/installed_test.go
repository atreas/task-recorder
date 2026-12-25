//go:build windows

package winapi

import (
	"os"
	"path/filepath"
	"testing"
	"unsafe"
)

func TestSwitch(t *testing.T) {
	const key = `Software\TaskRecorderSwitchTest`
	defer Advapi32.NewProc("RegDeleteKeyW").Call(currentUser, uintptr(unsafe.Pointer(UTF16(key))))
	for _, byDefault := range []bool{true, false} {
		if s := (Switch{key, "Test", byDefault}); s.On() != byDefault {
			t.Errorf("%v before there was a choice", s.On())
		}
	}
	for _, on := range []bool{false, true} {
		s := Switch{key, "Test", !on}
		if err := s.Set(on); err != nil || s.On() != on {
			t.Errorf("%v after it was set to %v, %v", s.On(), on, err)
		}
	}
}

func TestNotInstalled(t *testing.T) {
	if Installed("io.github.atreas.task-recorder") {
		t.Error("this test is no installed program")
	}
}

func TestIsRunning(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	idle := filepath.Join(t.TempDir(), "idle.exe")
	if err := os.WriteFile(idle, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if !IsRunning(self) || IsRunning(idle) || IsRunning(idle+"x") {
		t.Errorf("this one %v, an idle one %v, one that is not there %v", IsRunning(self), IsRunning(idle), IsRunning(idle+"x"))
	}
}
