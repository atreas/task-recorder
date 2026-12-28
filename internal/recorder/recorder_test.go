//go:build windows

package recorder

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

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
	r, pc := newTest(t)
	pc.gpu = history.GPULoad{Known: true, Used: 250_000}
	var levels tray.Levels
	var tip string
	r.cfg.Show = func(l tray.Levels, s string) { levels, tip = l, s }
	d := r.Attach("Ubuntu", newFakeAgent(), boot)
	d.say(boot, machine(1))
	d.say(boot.Add(seconds(1)), machine(2))
	r.Step(boot)
	r.Step(boot.Add(seconds(1)))
	if want := (tray.Levels{.4, .5, .01, .08, .25}); levels != want {
		t.Errorf("levels %v, want %v", levels, want)
	}
	for _, want := range []string{"CPU 40%", "Memory 8.0 of 16.0 GB", "Disk 1%, 1.0 MB/s", "Network 8%, 8.0 Mb/s", "GPU 25%", "WSL memory 6.0 of 16.0 GB"} {
		if !strings.Contains(tip, want) {
			t.Errorf("%q does not say %q", tip, want)
		}
	}
}

// Windows does not list the virtual machine as a user of the GPU.
func TestWSLGetsTheGPUThatNobodyElseHas(t *testing.T) {
	r, pc := newTest(t)
	pc.gpu = history.GPULoad{Known: true, Used: 950_000}
	pc.otherGPU = 900_000
	pc.start(8, "vmmem", 1024)
	for i := range 10 {
		r.Step(boot.Add(seconds(i)))
	}
	v := r.view(span{boot.UnixMilli(), 1000, 9}, "")
	if wsl, win := v.WSL[history.GPU].values[8], v.Win[history.GPU].values[8]; wsl != 9000 || win != 500 {
		t.Errorf("WSL %.0f, Windows %.0f", wsl, win)
	}
	e := r.events.list[len(r.events.list)-1]
	if e.Kind != busyGPU || e.Name != "WSL" || !slices.ContainsFunc(v.Groups, func(x *row) bool { return x.Key == e.Who }) {
		t.Errorf("event %+v does not lead to a row", e)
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
