//go:build linux

package main

import (
	"bufio"
	"io"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"github.com/atreas/task-recorder/internal/agentproto"
)

// obey carries out the commands of the recorder until in closes.
func obey(in io.Reader, out *output, every *atomic.Int64, g *guard) {
	const longest = 1 << 20 // a command that names thousands of processes
	lines := bufio.NewScanner(in)
	lines.Buffer(nil, longest)
	for lines.Scan() {
		f := strings.Fields(lines.Text())
		if len(f) < 2 {
			continue
		}
		n, err := strconv.ParseInt(f[1], 10, 64)
		if err != nil {
			continue
		}
		switch f[0] {
		case agentproto.CmdEvery:
			every.Store(int64(max(minEvery, time.Duration(n)*time.Millisecond)))
		case agentproto.CmdGuard:
			g.limit.Store(n)
		case agentproto.CmdStop:
			if len(f) == 3 {
				start, _ := strconv.ParseUint(f[2], 10, 64)
				go func() { out.say(agentproto.Stopped{PID: int(n), Result: stop(int(n), start)}) }()
			}
		case agentproto.CmdTune:
			if len(f) >= 4 {
				go func() { out.say(tune(uint64(n), f[2], f[3], f[4:])) }()
			}
		}
	}
}

// pidFD refers to one process for good, even after its PID has been reused.
type pidFD int

// Not in package syscall; the numbers are the same on every architecture.
const (
	sysPidfdSendSignal = 424
	sysPidfdOpen       = 434
)

func openPID(pid int) (pidFD, error) {
	fd, _, errno := syscall.Syscall(sysPidfdOpen, uintptr(pid), 0, 0)
	if errno != 0 {
		return -1, errno
	}
	return pidFD(fd), nil
}

func (p pidFD) close() { syscall.Close(int(p)) }

func (p pidFD) signal(s syscall.Signal) error {
	if _, _, errno := syscall.Syscall6(sysPidfdSendSignal, uintptr(p), uintptr(s), 0, 0, 0, 0); errno != 0 {
		return errno
	}
	return nil
}

// ended waits until the process has ended, or the time is up.
func (p pidFD) ended(within time.Duration) bool {
	const pollIn = 1
	poll := struct {
		fd              int32
		events, revents int16
	}{fd: int32(p), events: pollIn}
	timeout := syscall.NsecToTimespec(int64(within))
	n, _, _ := syscall.Syscall6(syscall.SYS_PPOLL, uintptr(unsafe.Pointer(&poll)), 1, uintptr(unsafe.Pointer(&timeout)), 0, 0, 0)
	return n == 1
}

const hadEnded = "had ended already"

// stop ends the process with this PID and start time: politely at first, and
// by force if that does not help. It returns what became of it.
func stop(pid int, start uint64) string {
	const patience = 5 * time.Second
	if pid <= 1 || pid == os.Getpid() || start == 0 {
		return "refused"
	}
	p, err := openPID(pid)
	if err == syscall.ESRCH {
		return hadEnded
	} else if err != nil {
		return err.Error() // the kernel is older than 5.3
	}
	defer p.close()
	// The process is pinned now, so this cannot be about another one.
	r := reader{make([]byte, 4096)}
	if _, f, ok := splitStat(r.file("/proc/" + strconv.Itoa(pid) + "/stat")); !ok || number(f[statStart]) != start {
		return hadEnded
	}
	if err := p.signal(syscall.SIGTERM); err != nil {
		return err.Error()
	}
	if p.ended(patience) {
		return "ended"
	}
	if err := p.signal(syscall.SIGKILL); err != nil {
		return err.Error()
	}
	return "ended by force"
}
