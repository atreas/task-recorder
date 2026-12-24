//go:build linux

// Command wsl-agent is the part of Task Recorder that runs inside a WSL
// distro. The recorder starts it as root, because only root can see what the
// processes of every user do. It samples /proc and writes what changed to its
// standard output, in the protocol of package agentproto. It opens no network
// port, writes no files, and ends when its standard input closes.
package main

import (
	"bufio"
	"os"
	"runtime"
	"runtime/debug"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"github.com/atreas/task-recorder/internal/agentproto"
	"github.com/atreas/task-recorder/internal/session"
)

const (
	defaultEvery = 2 * time.Second
	minEvery     = 500 * time.Millisecond
)

// output writes whole messages from several goroutines.
type output struct {
	mu sync.Mutex
	w  *bufio.Writer
}

// say sends one message right away.
func (o *output) say(message any) {
	o.mu.Lock()
	defer o.mu.Unlock()
	agentproto.Write(o.w, message)
	o.w.Flush() // the main loop notices when nobody listens any more
}

func main() {
	os.Remove(os.Args[0]) // it is only a copy for this run
	keepResponsive()
	out := &output{w: bufio.NewWriterSize(os.Stdout, 64<<10)}
	g := &guard{out: out}
	var every atomic.Int64
	every.Store(int64(defaultEvery))
	go func() {
		obey(os.Stdin, out, &every, g)
		os.Exit(0) // the recorder went away
	}()
	go g.run()
	running := make(chan []string)
	go watchTitles(running, out)
	out.say(agentproto.Boot{ID: bootID()})
	run(out, &every, running)
}

func bootID() string {
	b, _ := os.ReadFile("/proc/sys/kernel/random/boot_id")
	return strings.TrimSpace(string(b))
}

func run(out *output, every *atomic.Int64, sessions chan<- []string) {
	s := newSampler(out.w)
	next := time.Now()
	for {
		if err := frame(s, out); err != nil {
			return
		}
		select {
		case sessions <- s.sessions():
		default: // it is still reading
		}
		next = next.Add(time.Duration(every.Load()))
		if d := time.Until(next); d > 0 {
			time.Sleep(d)
		} else {
			next = time.Now() // too slow; do not try to catch up
		}
	}
}

func frame(s *sampler, out *output) error {
	out.mu.Lock()
	defer out.mu.Unlock()
	s.sample()
	s.sockets.sample(s)
	s.report()
	s.vm()
	agentproto.Write(out.w, agentproto.Frame{Time: sinceBoot().Milliseconds()})
	return out.w.Flush()
}

// sinceBoot reads the clock that Linux dates the start of processes with.
func sinceBoot() time.Duration {
	const bootTime = 7 // CLOCK_BOOTTIME
	var t syscall.Timespec
	syscall.Syscall(syscall.SYS_CLOCK_GETTIME, bootTime, uintptr(unsafe.Pointer(&t)), 0)
	return time.Duration(t.Nano())
}

// watchTitles sends what the sessions are called. It is kept apart from
// sampling, because the home folders may be somewhere slow.
func watchTitles(running <-chan []string, out *output) {
	titles := session.NewTitles("/home/*", "/root")
	for ids := range running {
		titles.Look(ids, time.Now(), func(id, title string) { out.say(agentproto.Title{Session: id, Text: title}) })
	}
}

// keepResponsive lets the agent go on answering while the rest of the VM is
// starved: it stays in memory, is the last thing the OOM killer picks, and
// runs slightly ahead of normal work. All of it is optional.
func keepResponsive() {
	const current, future, onFault = 1, 2, 4
	runtime.GOMAXPROCS(2)
	debug.SetGCPercent(50)
	syscall.Mlockall(current | future | onFault)
	os.WriteFile("/proc/self/oom_score_adj", []byte("-1000"), 0)
	for range 2 { // each thread has its own priority, and passes it on to those it starts meanwhile
		for thread := range processes("/proc/self/task") {
			syscall.Setpriority(syscall.PRIO_PROCESS, thread, -10)
		}
	}
	var files syscall.Rlimit
	if syscall.Getrlimit(syscall.RLIMIT_NOFILE, &files) == nil {
		files.Cur = files.Max // a file stays open for each process
		syscall.Setrlimit(syscall.RLIMIT_NOFILE, &files)
	}
}
