//go:build windows

package winsample

import (
	"errors"
	"syscall"

	"github.com/atreas/task-recorder/internal/process"
	"github.com/atreas/task-recorder/internal/winapi"
)

// ErrEnded means that a process is not there any more.
var ErrEnded = errors.New("the process has already ended")

// Stop ends a process at once, like Task Manager does.
func (s *Sampler) Stop(p *process.Proc) error {
	const terminate, queryLimited, exitCode = 0x0001, 0x1000, 1
	h, err := syscall.OpenProcess(terminate|queryLimited, false, p.PID)
	if err != nil {
		return err
	}
	defer winapi.CloseHandle(h)
	// The open handle keeps the PID from being reused after this check.
	var created, ended, kernel, user syscall.Filetime
	if err := syscall.GetProcessTimes(h, &created, &ended, &kernel, &user); err != nil {
		return err
	}
	if uint64(created.HighDateTime)<<32|uint64(created.LowDateTime) != p.StartKey {
		return ErrEnded
	}
	return syscall.TerminateProcess(h, exitCode)
}
