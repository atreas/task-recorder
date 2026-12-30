//go:build linux

package main

import (
	"os"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"unsafe"

	"github.com/atreas/task-recorder/internal/agentproto"
)

// tune changes how the processor is shared out to some processes, and says how
// it is then. nice and threads can be agentproto.Same.
func tune(request uint64, nice, threads string, targets []string) agentproto.Tuned {
	x := agentproto.Tuned{Request: request, Threads: runtime.NumCPU()}
	r := reader{make([]byte, 4096)}
	for _, target := range targets {
		pid, start, _ := strings.Cut(target, ":")
		id, err1 := strconv.Atoi(pid)
		started, err2 := strconv.ParseUint(start, 10, 64)
		if err1 != nil || err2 != nil || id <= 1 || id == os.Getpid() {
			continue
		}
		// Linux could only give the PID to another process in the next few
		// microseconds if it had used up all the others.
		if _, f, ok := splitStat(r.file("/proc/" + pid + "/stat")); !ok || number(f[statStart]) != started {
			continue
		}
		if !retune(id, nice, threads) {
			x.Refused++
		}
		n, err := niceness(id)
		if err != nil {
			continue
		}
		may := affinity(id)
		if x.Count == 0 {
			x.Nicest, x.Rudest, x.Every = n, n, may
		}
		x.Nicest, x.Rudest = max(x.Nicest, n), min(x.Rudest, n)
		x.Every &= may
		x.Any |= may
		x.Count++
	}
	return x
}

// retune changes each thread of a process, because Linux keeps both settings
// by thread. New threads take them over from the one that starts them, so it
// is done when a look at the list finds no new one.
func retune(pid int, nice, threads string) (done bool) {
	n, err := strconv.Atoi(nice)
	setNice := err == nil
	mask, err := strconv.ParseUint(threads, 10, 64)
	setMask := err == nil && mask != 0
	if !setNice && !setMask {
		return true
	}
	const mostLooks = 5
	seen := map[string]bool{}
	done = true
	for range mostLooks {
		tasks, err := os.ReadDir("/proc/" + strconv.Itoa(pid) + "/task")
		if err != nil {
			return false
		}
		before := len(seen)
		for _, task := range tasks {
			id, err := strconv.Atoi(task.Name())
			if err != nil || seen[task.Name()] {
				continue
			}
			seen[task.Name()] = true
			if setNice && failed(syscall.Setpriority(syscall.PRIO_PROCESS, id, n)) {
				done = false
			}
			if setMask && failed(setAffinity(id, mask)) {
				done = false
			}
		}
		if len(seen) == before {
			break
		}
	}
	return done
}

// failed ignores that a thread has ended in the meantime.
func failed(err error) bool { return err != nil && err != syscall.ESRCH }

func niceness(pid int) (int, error) {
	const offset = 20 // the system call returns 1 to 40, so that no result looks like an error
	n, err := syscall.Getpriority(syscall.PRIO_PROCESS, pid)
	return offset - n, err
}

// affinity returns the first 64 threads of the processor that a process may
// run on, as bits.
func affinity(pid int) uint64 {
	var mask [16]uint64 // the kernel refuses a mask that is too short for it
	syscall.RawSyscall(syscall.SYS_SCHED_GETAFFINITY, uintptr(pid), unsafe.Sizeof(mask), uintptr(unsafe.Pointer(&mask)))
	return mask[0]
}

func setAffinity(tid int, mask uint64) error {
	if _, _, errno := syscall.RawSyscall(syscall.SYS_SCHED_SETAFFINITY, uintptr(tid), unsafe.Sizeof(mask), uintptr(unsafe.Pointer(&mask))); errno != 0 {
		return errno
	}
	return nil
}
