//go:build windows

package recorder

import (
	"testing"
	"time"

	"github.com/atreas/task-recorder/internal/agentproto"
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
