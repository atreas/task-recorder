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
	const terminate, exitCode = 0x0001, 1
	h, err := openSame(p, terminate)
	if err != nil {
		return err
	}
	defer winapi.CloseHandle(h)
	return syscall.TerminateProcess(h, exitCode)
}
