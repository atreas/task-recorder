//go:build windows

package recorder

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/atreas/task-recorder/internal/agentproto"
	"github.com/atreas/task-recorder/internal/history"
	"github.com/atreas/task-recorder/internal/process"
	"github.com/atreas/task-recorder/internal/tray"
)

func TestTicksCoverWhatWasMissed(t *testing.T) {
	r, pc := newTest(t)
	now := boot
	r.Step(now)
	if r.last != 0 {
		t.Error("the first sample is only the baseline")
	}
	now = now.Add(seconds(1))
	r.Step(now)
	pc.silent = true
	r.Step(now.Add(seconds(1)))
	if r.last != now.UnixMilli() {
		t.Error("a tick without a sample")
	}
	v := r.view(span{now.Add(-seconds(1)).UnixMilli(), 1000, 1}, "")
	if got := v.Win[history.CPU].values[0]; got != 4000 { // 40 %
		t.Errorf("CPU %.0f", got)
	}
}

func TestNothingIsWrittenAfterClose(t *testing.T) {
	r, pc := newTest(t)
	now := time.Now() // old history is deleted
	pc.start(20, "tool.exe", 100)
	r.Step(now)
	r.Step(now.Add(seconds(1)))
	agent := newFakeAgent()
	d := r.Attach("Ubuntu", agent, now)
	r.Close()
	r.Close()
	if len(agent.closed) != 1 {
		t.Errorf("the agent was closed %d times", len(agent.closed))
	}
	r.Step(now.Add(seconds(2)))
	d.say(now.Add(seconds(2)))
	d.say(now.Add(seconds(3)))
	d.Detach(now.Add(seconds(4)))
	files, err := filepath.Glob(filepath.Join(r.cfg.Dir, "history", "*"))
	if err != nil || len(files) != 2 { // every tick, and by the minute
		t.Errorf("files %v, %v", files, err)
	}
	for _, f := range files {
		if strings.Contains(f, "live") {
			t.Errorf("%s is not finished", f)
		}
	}
}

func TestLevelsAndTip(t *testing.T) {
	r, _ := newTest(t)
	var levels tray.Levels
	var tip string
	r.cfg.Show = func(l tray.Levels, s string) { levels, tip = l, s }
	d := r.Attach("Ubuntu", newFakeAgent(), boot)
	d.say(boot, machine(1))
	d.say(boot.Add(seconds(1)), machine(2))
	r.Step(boot)
	r.Step(boot.Add(seconds(1)))
	if want := (tray.Levels{.4, .5, .01, .08}); levels != want {
		t.Errorf("levels %v, want %v", levels, want)
	}
	for _, want := range []string{"CPU 40%", "Memory 50%", "Disk 1%, 1.0 MB/s", "Network 8%, 8.0 Mb/s", "WSL memory 6.0 of 16.0 GB"} {
		if !strings.Contains(tip, want) {
			t.Errorf("%q does not say %q", tip, want)
		}
	}
}

func TestOwnCost(t *testing.T) {
	r, pc := newTest(t)
	own := pc.start(20, "TaskRecorderBackground.exe", 60)
	r.Step(boot)
	if own.Owner != process.OwnerRecorder {
		t.Fatalf("owner %q", own.Owner)
	}
	for i := range 60 {
		own.Now.CPU = 20_000 // µs in a second
		r.Step(boot.Add(seconds(i + 1)))
	}
	if r.own.CPU < 1.99 || r.own.CPU > 2.01 || r.own.Memory != 60 {
		t.Errorf("cost %+v, want 2 %% and 60 MB", r.own)
	}
}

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
