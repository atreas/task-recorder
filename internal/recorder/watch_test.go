//go:build windows

package recorder

import (
	"testing"
	"time"

	"github.com/atreas/task-recorder/internal/agentproto"
	"github.com/atreas/task-recorder/internal/process"
)

func TestWarnings(t *testing.T) {
	r, pc := newTest(t)
	given := make(chan string, 9)
	r.cfg.Warn = func(title, _ string) { given <- title }
	now := boot
	r.Step(now)
	d := r.Attach("Ubuntu", newFakeAgent(), now)
	full := func(cpu uint64) *agentproto.VM {
		return &agentproto.VM{CPU: cpu, MemTotal: 16 << 20, MemUsed: 14 << 20, Threads: 4}
	}
	for i := range 5 {
		d.say(now.Add(seconds(i)), full(uint64(i)))
	}
	if got := <-given; got != "WSL has 2.0 GB of memory left" {
		t.Errorf("warning %q", got)
	}

	app := pc.start(20, "tool.exe", 500)
	step := func(minutes int) {
		for range minutes * 60 {
			now = now.Add(seconds(1))
			r.Step(now)
		}
	}
	step(11)
	app.Mem = 6 << 20
	step(1)
	if got := <-given; got != "tool grew by 5.5 GB" {
		t.Errorf("warning %q", got)
	}
	select {
	case again := <-given:
		t.Errorf("%q comes again and again", again)
	case <-time.After(20 * time.Millisecond):
	}
}

func TestAShortageOfMemoryIsNotRepeated(t *testing.T) {
	r, _ := newTest(t)
	given := make(chan string, 99)
	r.cfg.Warn = func(title, _ string) { given <- title }
	d := r.Attach("Ubuntu", newFakeAgent(), boot)
	now := boot
	has := func(leftGB float64, during time.Duration) (warned []string) {
		for range during / time.Minute {
			now = now.Add(time.Minute)
			const total = 32 << 20
			d.say(now, &agentproto.VM{MemTotal: total, MemUsed: total - uint64(leftGB*kbPerGB), Threads: 4})
		}
		time.Sleep(20 * time.Millisecond) // it is given on another goroutine
		for len(given) > 0 {
			warned = append(warned, <-given)
		}
		return warned
	}
	for i, step := range []struct {
		left   float64
		during time.Duration
		want   int
	}{
		{10, time.Hour, 0},
		{3.5, 5 * time.Hour, 1}, // below 4 GB, and it stays there
		{4.5, time.Hour, 0},     // a little better
		{3.5, time.Hour, 0},
		{1.9, time.Hour, 1}, // only half is left
		{0, time.Hour, 1},
		{10, time.Hour, 0},
		{3.5, 2 * time.Minute, 1}, // it starts over
		{10, 5 * time.Minute, 0},
		{3.5, 2 * time.Minute, 0}, // the last warning is not old yet
		{3.5, time.Hour, 1},
	} {
		if got := has(step.left, step.during); len(got) != step.want {
			t.Errorf("step %d, %v GB left: warned %q, want %d", i, step.left, got, step.want)
		}
	}
}

// Claude Code can go on with another session. That one has not grown by what
// its processes have used all along.
func TestAnotherOwnerIsNotGrowth(t *testing.T) {
	r, _ := newTest(t)
	now := boot
	d := r.Attach("Ubuntu", newFakeAgent(), now)
	child := func(pid int, session string) *agentproto.Process {
		p := linux(pid, 10, uint64(pid), "server")
		p.Session = session
		return p
	}
	step := func(minutes int) {
		for range minutes * 60 {
			now = now.Add(seconds(1))
			r.Step(now)
		}
	}
	claude := linux(10, 1, 10, "claude")
	d.say(now, claude, child(20, "old"), &agentproto.Usage{PID: 10, Mem: 5 << 20}, &agentproto.Usage{PID: 20, Mem: 2 << 20})
	step(5)
	d.say(now, child(30, "new"))
	if got := d.procs[10].Owner; got != process.KindSession+":new" {
		t.Fatalf("the owner is %q", got)
	}
	step(5)
	if e := r.events.newest(grown, func(*Event) bool { return true }); e != nil {
		t.Errorf("event %+v", e)
	}
	d.say(now, &agentproto.Usage{PID: 10, Mem: 9 << 20})
	step(1)
	if e := r.events.newest(grown, func(*Event) bool { return true }); e == nil || e.Value != 9 {
		t.Errorf("after it has really grown: event %+v", e)
	}
}

// What a distro has used while it was not connected is unknown, not nothing.
func TestADistroThatConnectsHasNotGrown(t *testing.T) {
	r, _ := newTest(t)
	now := boot
	connect := func() *Distro {
		d := r.Attach("Ubuntu", newFakeAgent(), now)
		d.say(now, linux(20, 1, 100, "server"), &agentproto.Usage{PID: 20, Mem: 6 << 20})
		return d
	}
	step := func(minutes int) {
		for range minutes * 60 {
			now = now.Add(seconds(1))
			r.Step(now)
		}
	}
	growths := func() (n int) {
		for _, e := range r.events.list {
			if e.Kind == grown {
				n++
			}
		}
		return n
	}

	step(1)
	d := connect()
	step(3)
	d.Detach(now)
	step(1)
	d = connect()
	step(3)
	if n := growths(); n != 0 {
		t.Errorf("%d events although it has used 6 GB all the time", n)
	}
	d.say(now, &agentproto.Usage{PID: 20, Mem: 11 << 20})
	step(1)
	if n := growths(); n != 1 {
		t.Errorf("%d events after it has grown by 5 GB, want 1", n)
	}
}
