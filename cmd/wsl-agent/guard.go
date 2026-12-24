//go:build linux

package main

import (
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/atreas/task-recorder/internal/agentproto"
)

// browsers are the processes that the guard may stop. Browsers under test are
// what usually fills the VM, and they are easy to start again.
var browsers = map[string]bool{"chrome": true, "chromium": true, "chrome-headless": true, "headless_shell": true, "chrome_crashpad": true}

// guard stops browsers when memory is nearly gone, before Linux picks a victim
// that matters more. It is off unless the person turned it on.
type guard struct {
	limit atomic.Int64 // KB of available memory; 0 is off
	out   *output
}

// run is kept apart from sampling, so that a blocked pipe cannot delay it.
func (g *guard) run() {
	r := reader{make([]byte, 8192)}
	for {
		limit := g.limit.Load()
		if limit <= 0 {
			time.Sleep(2 * time.Second)
			continue
		}
		time.Sleep(500 * time.Millisecond)
		free := value(r.file("/proc/meminfo"), "MemAvailable")
		if free == 0 || int64(free) >= limit {
			continue
		}
		if n := stopAll(browsers); n > 0 {
			go g.out.say(agentproto.Guarded{Count: n})
			time.Sleep(5 * time.Second) // the memory takes a moment to come back
		}
	}
}

// stopAll ends every process with one of these names at once.
func stopAll(names map[string]bool) (stopped int) {
	dir, err := os.Open("/proc")
	if err != nil {
		return 0
	}
	entries, _ := dir.Readdirnames(-1)
	dir.Close()
	for _, e := range entries {
		pid, err := strconv.Atoi(e)
		if err != nil {
			continue
		}
		p, err := openPID(pid)
		if err != nil {
			continue
		}
		comm, _ := os.ReadFile("/proc/" + e + "/comm")
		if names[strings.TrimSpace(string(comm))] && p.signal(syscall.SIGKILL) == nil {
			stopped++
		}
		p.close()
	}
	return stopped
}
