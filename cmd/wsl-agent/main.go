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
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/atreas/task-recorder/internal/agentproto"
)

const (
	defaultEvery = 2 * time.Second
	minEvery     = 500 * time.Millisecond
	titlesEvery  = 3 // ticks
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
	run(out, &every)
}

func run(out *output, every *atomic.Int64) {
	s := newSampler(out.w)
	next := time.Now()
	for {
		if err := frame(s, out); err != nil {
			return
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
	others := s.sample()
	s.sockets.sample(s)
	s.report()
	s.vm()
	if s.tick%titlesEvery == 0 {
		s.titles.report(s)
	}
	agentproto.Write(out.w, agentproto.Frame{Time: time.Now().UnixMilli(), Others: others})
	return out.w.Flush()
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
	syscall.Setpriority(syscall.PRIO_PROCESS, 0, -10)
	var files syscall.Rlimit
	if syscall.Getrlimit(syscall.RLIMIT_NOFILE, &files) == nil {
		files.Cur = files.Max // a file stays open for each process
		syscall.Setrlimit(syscall.RLIMIT_NOFILE, &files)
	}
}
