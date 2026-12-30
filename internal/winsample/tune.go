//go:build windows

package winsample

import (
	"syscall"
	"unsafe"

	"github.com/atreas/task-recorder/internal/process"
	"github.com/atreas/task-recorder/internal/winapi"
)

var (
	getPriority = winapi.Kernel32.NewProc("GetPriorityClass")
	setPriority = winapi.Kernel32.NewProc("SetPriorityClass")
	getAffinity = winapi.Kernel32.NewProc("GetProcessAffinityMask")
	setAffinity = winapi.Kernel32.NewProc("SetProcessAffinityMask")
)

// classes are the numbers that Windows has for the priorities.
var classes = map[process.Priority]uintptr{
	process.Low: 0x40, process.BelowNormal: 0x4000, process.Normal: 0x20,
	process.AboveNormal: 0x8000, process.High: 0x80, process.Realtime: 0x100,
}

// Tune changes how the processor is shared out to p, unless change is empty,
// and returns how it is now.
func (s *Sampler) Tune(p *process.Proc, change process.Tuning) (now process.Tuning, err error) {
	const setInformation = 0x0200
	access := uint32(queryLimited)
	if change != (process.Tuning{}) {
		access |= setInformation
	}
	h, err := openSame(p, access)
	if err != nil {
		return now, err
	}
	defer winapi.CloseHandle(h)
	if change.Priority != "" {
		if ok, _, err := setPriority.Call(uintptr(h), classes[change.Priority]); ok == 0 {
			return now, err
		}
	}
	if change.Threads != 0 {
		if ok, _, err := setAffinity.Call(uintptr(h), uintptr(change.Threads)); ok == 0 {
			return now, err
		}
	}
	class, _, err := getPriority.Call(uintptr(h))
	if class == 0 {
		return now, err
	}
	for priority, c := range classes {
		if c == class {
			now.Priority = priority
		}
	}
	var own, all uintptr
	if ok, _, err := getAffinity.Call(uintptr(h), uintptr(unsafe.Pointer(&own)), uintptr(unsafe.Pointer(&all))); ok == 0 {
		return now, err
	}
	now.Threads = uint64(own)
	return now, nil
}

const queryLimited = 0x1000

// openSame opens p, unless its PID belongs to another process by now. While
// the handle is open, the PID is not used again.
func openSame(p *process.Proc, access uint32) (syscall.Handle, error) {
	const (
		noSuchPID   = syscall.Errno(87) // ERROR_INVALID_PARAMETER
		stillActive = 259
	)
	h, err := syscall.OpenProcess(access|queryLimited, false, p.PID)
	if err == noSuchPID {
		return 0, ErrEnded
	}
	if err != nil {
		return 0, err
	}
	var created, ended, kernel, user syscall.Filetime
	var exitCode uint32
	err = syscall.GetProcessTimes(h, &created, &ended, &kernel, &user)
	if err == nil {
		err = syscall.GetExitCodeProcess(h, &exitCode)
	}
	// Somebody can keep a handle to a process that has ended, and then it can still be opened.
	if err == nil && (uint64(created.HighDateTime)<<32|uint64(created.LowDateTime) != p.StartKey || exitCode != stillActive) {
		err = ErrEnded
	}
	if err != nil {
		winapi.CloseHandle(h)
		return 0, err
	}
	return h, nil
}
