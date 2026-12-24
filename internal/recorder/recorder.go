//go:build windows

// Package recorder ties everything together: it samples Windows and WSL at a
// steady pace, writes the history, notices what is unusual, and answers the
// window through a local API.
package recorder

import (
	"fmt"
	"iter"
	"maps"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/atreas/task-recorder/internal/history"
	"github.com/atreas/task-recorder/internal/process"
	"github.com/atreas/task-recorder/internal/tray"
	"github.com/atreas/task-recorder/internal/winsample"
)

const (
	calm   = 2 * time.Second // between samples while no window is open
	lively = time.Second     // and while one is
	// attention is how long a window counts as open after its last request.
	attention = 5 * time.Second
	saveEvery = 30_000 // ms between saving events and names
)

// Sampler measures Windows. It is winsample.Sampler, or a made-up PC for the
// demo.
type Sampler interface {
	Sample(length int64) (totals []uint64, gone []*process.Proc)
	Procs() map[uint32]*process.Proc
	All(yield func(*history.Tracked) bool)
	Machine() winsample.Machine
	WatchThreads(on bool)
	Threads() []int
	DiskBusy() float64
	CPUFactor() float64
	AddNetwork(bytes map[uint32]uint64)
	Stop(p *process.Proc) error
}

// Startup says whether the recorder starts when the person signs in.
type Startup interface {
	On() bool
	Set(on bool) error
}

// Config is what a Recorder needs from outside.
type Config struct {
	Dir     string // where history and settings are kept
	Windows Sampler
	Startup Startup

	// The rest is optional.

	Show         func(levels tray.Levels, tip string) // after every sample
	Warn         func(title, text string)
	TraceNetwork func() bool                       // starts the network trace; false if it was refused
	Containers   func() (map[string]string, error) // their names by short ID
}

// Recorder is the running program. One mutex guards all state that changes
// with every sample; nothing that can block for long is done while holding it.
type Recorder struct {
	cfg   Config
	store *history.Store
	wake  chan struct{} // ends the current pause early

	mu       sync.Mutex
	sampled  chan struct{} // closed after every sample
	closed   bool
	samples  int
	last     int64 // end of the last sample, Unix time in ms
	length   int64 // of the last sample, in ms
	totals   []uint64
	vmUp     bool
	settings Settings
	names    names
	events   eventLog
	warnings warnings
	growth   growth
	distros  map[string]*Distro
	primary  string // the distro that reports for the whole VM

	fast         bool
	liveUntil    time.Time // a window is open until then
	threadsUntil time.Time // and shows each thread until then
	tracedUntil  time.Time // the network trace runs until then

	viewMu sync.Mutex // guards seen; taken before mu
	seen   seen
}

// New opens the history in cfg.Dir and loads what was saved.
func New(cfg Config) (*Recorder, error) {
	store, err := history.Open(filepath.Join(cfg.Dir, "history"), func(err error) { logError("history", err) })
	if err != nil {
		return nil, err
	}
	r := &Recorder{
		cfg: cfg, store: store,
		wake: make(chan struct{}, 1), sampled: make(chan struct{}),
		settings: DefaultSettings(), names: newNames(), events: newEventLog(),
		warnings: warnings{}, distros: map[string]*Distro{},
		seen: seen{groups: map[string]bool{}, members: map[string]bool{}},
	}
	r.restore(time.Now())
	return r, nil
}

// Run samples Windows until stop is closed.
func (r *Recorder) Run(stop <-chan struct{}) {
	next := time.Now()
	for {
		pause := r.Step(time.Now())
		next = next.Add(pause)
		wait := time.Until(next)
		if wait <= 0 {
			next = time.Now() // too slow; do not try to catch up
			wait = 0
		}
		select {
		case <-time.After(wait):
		case <-r.wake: // a window has opened
			next = time.Now()
		case <-stop:
			return
		}
	}
}

// Step takes one sample of Windows and returns the pause until the next one.
func (r *Recorder) Step(now time.Time) time.Duration {
	r.mu.Lock()
	defer r.mu.Unlock()
	before := r.last
	r.sample(now)
	if r.last/saveEvery != before/saveEvery {
		r.save()
	}
	r.setPace(now)
	close(r.sampled)
	r.sampled = make(chan struct{})
	return r.pause()
}

func (r *Recorder) sample(now time.Time) {
	at := now.UnixMilli()
	first := r.last == 0
	length := at - r.last
	if first || length <= 0 {
		length = calm.Milliseconds()
	}
	totals, gone := r.cfg.Windows.Sample(length)
	if totals == nil {
		return // the next sample covers this time too
	}
	halfMinute := at/saveEvery != r.last/saveEvery
	r.last, r.length, r.totals = at, length, totals
	r.samples++
	r.adoptSessions(now)

	r.vmUp = false
	var changed []*process.Proc
	for _, p := range r.cfg.Windows.Procs() {
		if p.Owner == process.OwnerVM {
			r.vmUp = true
		}
		if p.Changed() {
			changed = append(changed, p)
		}
	}
	if first {
		return // it only sets the baseline
	}
	r.append(history.Windows, &history.Tick{End: at, Length: length, Totals: totals}, changed, gone, r.cfg.Windows.All)
	r.watchWindows(now)
	if halfMinute {
		r.watchGrowth(now)
	}
	r.showLevels()
}

// adoptSessions gives Claude Code processes the session that their children
// name, and then sorts everything below them anew.
func (r *Recorder) adoptSessions(now time.Time) {
	news := false
	for _, p := range r.cfg.Windows.Procs() {
		if claude := p.AdoptSession(); claude != nil {
			r.names.setSession(claude.Session, "", claude.Project(), now)
			news = true
		}
	}
	if news {
		all := make([]*process.Proc, 0, len(r.cfg.Windows.Procs()))
		for _, p := range r.cfg.Windows.Procs() {
			all = append(all, p)
		}
		process.ClassifyAll(all, true)
	}
}

// append writes a tick to the history; r.mu is held.
func (r *Recorder) append(source string, t *history.Tick, changed, gone []*process.Proc, all iter.Seq[*history.Tracked]) {
	if !r.closed {
		r.store.Append(source, t, tracked(changed), tracked(gone), all)
	}
}

func tracked(procs []*process.Proc) []*history.Tracked {
	t := make([]*history.Tracked, len(procs))
	for i, p := range procs {
		t[i] = &p.Tracked
	}
	return t
}

func (r *Recorder) pause() time.Duration {
	if r.fast {
		return lively
	}
	return calm
}

// setPace switches between the two speeds; r.mu is held.
func (r *Recorder) setPace(now time.Time) {
	r.cfg.Windows.WatchThreads(now.Before(r.threadsUntil))
	if fast := now.Before(r.liveUntil); fast != r.fast {
		r.fast = fast
		for _, d := range r.distros {
			d.setPace(r.pause())
		}
	}
}

// load is what the whole PC did in the last sample.
type load struct {
	cpu, memory, disk float64 // 0 to 1
	diskMB, netMb     float64 // per second
}

func (r *Recorder) pcLoad() load {
	t, ms := r.totals, float64(r.length)
	return load{
		cpu:    min(1, float64(t[history.WinCPU])/1000/ms/float64(t[history.WinThreads])),
		memory: float64(t[history.WinMem]) / float64(t[history.WinMemTotal]),
		disk:   r.cfg.Windows.DiskBusy(),
		diskMB: float64(t[history.WinDisk]) / 1000 / ms,
		netMb:  float64(t[history.WinNet]) * 8 / 1000 / ms,
	}
}

func (r *Recorder) showLevels() {
	if r.cfg.Show == nil {
		return
	}
	l := r.pcLoad()
	net := l.netMb / r.settings.NetMbps
	tip := fmt.Sprintf("CPU %.0f%%   Memory %.0f%%\nDisk %.0f%%, %.1f MB/s\nNetwork %.0f%%, %.1f Mb/s", l.cpu*100, l.memory*100, l.disk*100, l.diskMB, net*100, l.netMb)
	if d := r.reporter(); d != nil && d.totals != nil {
		tip += fmt.Sprintf("\nWSL memory %.1f of %s", gigabytes(d.totals[history.VMMem]), sizeText(d.totals[history.VMMemTotal]))
	}
	r.cfg.Show(tray.Levels{l.cpu, l.memory, l.disk, net}, tip)
}

// running yields every process on both sides with the length of its last
// sample in ms. The WSL VM is left out while distros report what is inside;
// r.mu is held.
func (r *Recorder) running() iter.Seq2[*process.Proc, int64] {
	return func(yield func(*process.Proc, int64) bool) {
		for _, p := range r.cfg.Windows.Procs() {
			if (p.Owner != process.OwnerVM || len(r.distros) == 0) && !yield(p, r.length) {
				return
			}
		}
		for _, d := range r.distros {
			for _, p := range d.procs {
				if !yield(p, d.length) {
					return
				}
			}
		}
	}
}

// Close ends all connections and saves everything. Nothing is recorded after
// it.
func (r *Recorder) Close() {
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return
	}
	r.closed = true
	r.save()
	distros := slices.Collect(maps.Values(r.distros))
	r.mu.Unlock()
	for _, d := range distros {
		if err := d.commands.Close(); err != nil {
			logError(d.name, err)
		}
	}
	r.store.Close()
}
