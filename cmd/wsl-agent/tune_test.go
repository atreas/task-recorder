//go:build linux

package main

import (
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/atreas/task-recorder/internal/agentproto"
)

func TestTune(t *testing.T) {
	c, _ := victim(t, "tr-test-tune")
	pid := c.Process.Pid
	threads := func() []os.DirEntry {
		tasks, _ := os.ReadDir(fmt.Sprintf("/proc/%d/task", pid))
		return tasks
	}
	for end := time.Now().Add(5 * time.Second); len(threads()) < 2; time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("a Go program should have several threads")
		}
	}
	target := func(start uint64) []string { return []string{fmt.Sprintf("%d:%d", pid, start)} }
	start := startOf(t, pid)
	before := tune(1, agentproto.Same, agentproto.Same, target(start))
	if before.Request != 1 || before.Count != 1 || before.Every == 0 || before.Every != before.Any || before.Nicest != before.Rudest {
		t.Fatalf("at first %+v", before)
	}
	first := before.Any & -before.Any // the first thread of the processor that there is
	nicer := min(19, before.Nicest+7) // which everybody may do
	x := tune(2, fmt.Sprint(nicer), fmt.Sprint(first), target(start))
	if x.Count != 1 || x.Refused != 0 || x.Nicest != nicer || x.Rudest != nicer || x.Every != first || x.Any != first {
		t.Errorf("changed to %+v", x)
	}
	for _, task := range threads() {
		var id int
		fmt.Sscan(task.Name(), &id)
		if n, err := niceness(id); err == nil && n != nicer || affinity(id) != first {
			t.Errorf("thread %d has niceness %d and may run on %b", id, n, affinity(id))
		}
	}
	for name, targets := range map[string][]string{
		"another start time": target(start + 1), "init": {"1:0"}, "itself": {fmt.Sprintf("%d:%d", os.Getpid(), startOf(t, os.Getpid()))}, "nonsense": {"x", "5", ":", "-1:3"},
	} {
		if x := tune(3, "19", agentproto.Same, targets); x.Count != 0 {
			t.Errorf("%s: %+v", name, x)
		}
	}
	if n, _ := niceness(os.Getpid()); n == 19 {
		t.Error("it has changed itself")
	}
}
