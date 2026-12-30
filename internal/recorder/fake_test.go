//go:build windows

package recorder

import (
	"cmp"
	"context"
	"testing"
	"time"

	"github.com/atreas/task-recorder/internal/agentproto"
	"github.com/atreas/task-recorder/internal/history"
	"github.com/atreas/task-recorder/internal/process"
	"github.com/atreas/task-recorder/internal/winsample"
)

// fakePC stands in for Windows. In every sample, 4 of its 10 threads were busy
// for a second.
type fakePC struct {
	procs       map[uint32]*process.Proc
	threads     []int // load in %
	gpu         history.GPULoad
	otherGPU    uint64
	fresh, gone []*process.Proc
	silent      bool // Windows does not answer
	sampled     bool
	network     map[uint32]uint64
	stopped     []uint32
	tuned       map[uint32]process.Tuning
	refuses     error // to stop or tune anything
}

func (f *fakePC) Sample(time.Time) *winsample.Sample {
	if f.silent {
		return nil
	}
	x := &winsample.Sample{Fresh: f.fresh, Gone: f.gone, Threads: f.threads, GPU: f.gpu, OtherGPU: f.otherGPU, Totals: []uint64{
		history.WinCPU: 4e6, history.WinMem: 8 << 20, history.WinDisk: 1e6, history.WinNet: 1e6,
		history.WinMemTotal: 16 << 20, history.WinThreads: 10, history.WinDiskBusy: 100,
	}}
	if f.sampled {
		x.Length = 1000
	}
	f.fresh, f.gone, f.sampled = nil, nil, true
	return x
}

func (f *fakePC) Procs() map[uint32]*process.Proc    { return f.procs }
func (f *fakePC) Machine() winsample.Machine         { return winsample.Machine{Installed: 64 << 10} }
func (f *fakePC) CPUFactor() float64                 { return 1 }
func (f *fakePC) AddNetwork(bytes map[uint32]uint64) { f.network = bytes }

func (f *fakePC) Stop(p *process.Proc) error {
	if f.refuses == nil {
		f.stopped = append(f.stopped, p.PID)
	}
	return f.refuses
}

func (f *fakePC) Tune(p *process.Proc, change process.Tuning) (process.Tuning, error) {
	if f.refuses != nil {
		return process.Tuning{}, f.refuses
	}
	now, ok := f.tuned[p.PID]
	if !ok {
		now = process.Tuning{Priority: process.Normal, Threads: 1<<10 - 1}
	}
	now.Priority = cmp.Or(change.Priority, now.Priority)
	now.Threads = cmp.Or(change.Threads, now.Threads)
	f.tuned[p.PID] = now
	return now, nil
}

// start adds a process that uses some memory.
func (f *fakePC) start(pid uint32, name string, mb uint64) *process.Proc {
	p := &process.Proc{Source: history.Windows, StartKey: uint64(pid), WinSession: 1}
	p.PID, p.Name, p.Start, p.Mem = pid, name, int64(pid), mb<<10
	f.procs[pid] = p
	f.fresh = append(f.fresh, p)
	return p
}

type fakeSwitch struct{ on bool }

func (s *fakeSwitch) On() bool          { return s.on }
func (s *fakeSwitch) Set(on bool) error { s.on = on; return nil }

type fakeUpdates struct {
	fakeSwitch
	waiting   string
	installed bool
	err       error
}

func (u *fakeUpdates) Waiting() string                      { return u.waiting }
func (u *fakeUpdates) Look(context.Context) (string, error) { return u.waiting, u.err }

func (u *fakeUpdates) Install(context.Context) error {
	u.installed = u.err == nil
	return u.err
}

// fakeAgent takes commands until it is full.
type fakeAgent struct {
	commands []string
	answer   func(command string) // may be nil
	full     bool
	closed   chan struct{}
}

func newFakeAgent() *fakeAgent { return &fakeAgent{closed: make(chan struct{}, 9)} }

func (a *fakeAgent) Send(command string) bool {
	if !a.full {
		a.commands = append(a.commands, command)
		if a.answer != nil {
			a.answer(command)
		}
	}
	return !a.full
}

func (a *fakeAgent) Close() error {
	select {
	case a.closed <- struct{}{}:
	default: // it is closed again and again until it is gone
	}
	return nil
}

// newTest returns a recorder that watches a fake PC.
func newTest(t *testing.T) (*Recorder, *fakePC) {
	t.Helper()
	pc := &fakePC{procs: map[uint32]*process.Proc{}, tuned: map[uint32]process.Tuning{}}
	return open(t, t.TempDir(), pc), pc
}

func open(t *testing.T, dir string, pc *fakePC) *Recorder {
	t.Helper()
	r, err := New(Config{Dir: dir, Windows: pc, Startup: &fakeSwitch{}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(r.Close)
	return r
}

func seconds(n int) time.Duration { return time.Duration(n) * time.Second }

// boot is when the made-up virtual machine started.
var boot = time.Date(2026, 1, 5, 9, 0, 0, 0, time.UTC)

// say sends a complete frame, and returns whether the agent should stay.
func (d *Distro) say(now time.Time, messages ...any) (stay bool) {
	for _, m := range messages {
		d.Receive(m, now)
	}
	return d.Receive(agentproto.Frame{Time: now.Sub(boot).Milliseconds()}, now)
}
