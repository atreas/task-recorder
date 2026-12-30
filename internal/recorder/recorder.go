//go:build windows

// Package recorder ties everything together: it samples Windows and WSL at a
// steady pace, writes the history, notices what is unusual, and answers the
// window through a local API.
package recorder

import (
	"context"
	"fmt"
	"iter"
	"maps"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/atreas/task-recorder/internal/agentproto"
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
	// roundEvery is the time between the things that not every sample needs.
	roundEvery = 30 * time.Second
)

// Sampler measures Windows. It is winsample.Sampler, or a made-up PC for the
// demo.
type Sampler interface {
	// Sample returns what has happened since the last call, or nil if it could
	// not be measured. now is the time that it is recorded under.
	Sample(now time.Time) *winsample.Sample
	Procs() map[uint32]*process.Proc
	Machine() winsample.Machine
	CPUFactor() float64
	AddNetwork(bytes map[uint32]uint64)
	Stop(p *process.Proc) error
	// Tune changes what is set in change, and returns how it is then.
	Tune(p *process.Proc, change process.Tuning) (now process.Tuning, err error)
}

// Switch is a choice that is not kept with the settings, because Windows or
// the setup program have it too.
type Switch interface {
	On() bool
	Set(on bool) error
}

// Updates installs new releases by itself while it is on.
type Updates interface {
	Switch
	Waiting() string                                    // the version that waits for the window to close, or ""
	Look(ctx context.Context) (newer string, err error) // now; "" if there is none
	Install(ctx context.Context) error                  // now, and opens the window again
}

// Config is what a Recorder needs from outside.
type Config struct {
	Dir     string // where history and settings are kept
	Windows Sampler
	Startup Switch // starts when the person signs in

	// The rest is optional.

	Version    string
	Updates    Updates                              // nil for a copy that cannot be updated
	Show       func(levels tray.Levels, tip string) // after every sample
	Warn       func(title, text string)
	Containers func() (map[string]string, error) // their names by short ID
	// TraceNetwork starts the network trace, or returns false if the person has
	// refused. It is nil if Windows samples have the traffic of each app anyway.
	TraceNetwork func() bool
}

// Recorder is the running program. One mutex guards all state that changes
// with every sample. The only files that are used while holding it are on local
// drives: the history, and what new processes run and where. Whatever can take
// longer has a goroutine of its own.
type Recorder struct {
	cfg   Config
	store *history.Store
	wake  chan struct{} // ends the current pause early

	saving sync.Mutex            // guards saved; taken before mu
	saved  map[string]savedState // what is on disk, by file

	viewMu sync.Mutex // guards seen; taken before mu
	seen   seen

	mu       sync.Mutex // guards what follows
	closed   bool
	sampled  chan struct{}     // closed after every sample
	last     int64             // end of the last sample, Unix time in ms
	windows  *winsample.Sample // the last one that is more than the baseline, or nil
	threads  threadLog
	vmUp     bool
	rounded  time.Time // when the last round was; see round
	settings Settings
	names    names
	events   eventLog
	warnings warnings
	shortage int // of memory in WSL: how many warnings it has led to; see watchFree
	growth   growth
	own      cost
	distros  map[string]*Distro
	primary  string // the distro that reports for the whole VM
	tunings  tunings
	left     map[string]uint64 // the StartID of init in the idle distros that the agent has left; see Distro.idle

	fast        bool
	liveUntil   time.Time // a window is open until then
	tracedUntil time.Time // the network trace runs until then
	traceError  string    // or this is why it does not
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
		saved: map[string]savedState{}, seen: newSeen(),
		settings: DefaultSettings(float64(cfg.Windows.Machine().Installed) / 1024), names: newNames(), events: newEventLog(),
		warnings: warnings{}, tunings: tunings{waiting: map[uint64]chan<- agentproto.Tuned{}}, distros: map[string]*Distro{}, left: map[string]uint64{},
	}
	r.restore()
	return r, nil
}

// Run samples Windows until stop is closed.
func (r *Recorder) Run(stop <-chan struct{}) {
	go r.keepSaved(stop)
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
	r.sample(now)
	if now.Sub(r.rounded).Abs() >= roundEvery {
		r.rounded = now
		r.round(now)
	}
	r.setPace(now)
	close(r.sampled)
	r.sampled = make(chan struct{})
	return r.pause()
}

func (r *Recorder) sample(now time.Time) {
	x := r.cfg.Windows.Sample(now)
	if x == nil {
		return // the next one covers this time too
	}
	procs := r.cfg.Windows.Procs()
	r.vmUp = false
	r.welcome(x.Fresh, procs, now)
	for _, p := range procs {
		r.vmUp = r.vmUp || p.Owner == process.OwnerVM
	}
	if x.Length == 0 { // only the baseline
		return
	}
	at := now.UnixMilli()
	if slept := time.Duration(at-r.last-x.Length) * time.Millisecond; slept > attention {
		r.wokeUp(now)
	}
	r.last, r.windows = at, x
	r.chargeVM(procs)
	r.threads.add(threadTick{End: at, Length: x.Length, Loads: x.Threads})
	r.write(history.Windows, &history.Tick{End: at, Length: x.Length, Totals: x.Totals, GPU: x.GPU}, procs, x.Gone)
	r.countOwn()
	r.watchWindows(now)
	r.showLevels()
}

// chargeVM books what programs in WSL did with the GPU on the process of its
// virtual machine. Windows only says that it was somebody in there. r.mu is held.
func (r *Recorder) chargeVM(procs map[uint32]*process.Proc) {
	for _, p := range procs {
		if p.Owner == process.OwnerVM {
			p.Now.GPU += r.windows.OtherGPU
			p.PendGPU += r.windows.OtherGPU
			return
		}
	}
}

// wokeUp forgets what the distros have said before the PC slept, or before its
// clock was set: they were quiet for a good reason.
func (r *Recorder) wokeUp(now time.Time) {
	for _, d := range r.distros {
		d.heard, d.clock = now, clockGap{}
	}
}

// round does what is not needed with every sample.
func (r *Recorder) round(now time.Time) {
	const stuck = 5 * time.Minute
	r.watchGrowth(now)
	for p := range r.running() {
		r.names.stillThere(p, now)
	}
	r.forget()
	r.nameContainers()
	for _, d := range r.distros {
		if now.Sub(d.heard) > stuck {
			go d.commands.Close() // WatchWSL then connects again
		}
	}
}

// write adds a tick to the history: what the running processes have done, and
// which ones have ended. r.mu is held.
func (r *Recorder) write(source string, t *history.Tick, procs map[uint32]*process.Proc, gone []*process.Proc) {
	if r.closed {
		return
	}
	var changed, ended []*history.Tracked
	for _, p := range procs {
		if p.Changed() {
			changed = append(changed, &p.Tracked)
		}
	}
	for _, p := range gone {
		ended = append(ended, &p.Tracked)
	}
	r.store.Append(source, t, changed, ended, func(yield func(*history.Tracked) bool) {
		for _, p := range procs {
			if !yield(&p.Tracked) {
				return
			}
		}
	})
}

func (r *Recorder) pause() time.Duration {
	if r.fast {
		return lively
	}
	return calm
}

// setPace switches between the two speeds; r.mu is held.
func (r *Recorder) setPace(now time.Time) {
	if fast := now.Before(r.liveUntil); fast != r.fast {
		r.fast = fast
		for _, d := range r.distros {
			d.setPace(r.pause())
		}
	}
}

// load is what the whole PC did in the last sample.
type load struct {
	cpu, memory, disk, gpu float64 // 0 to 1
	diskMB, netMb          float64 // per second
}

func (r *Recorder) pcLoad() load {
	t, ms := r.windows.Totals, float64(r.windows.Length)
	return load{
		cpu:    float64(t[history.WinCPU]) / 1000 / ms / float64(t[history.WinThreads]),
		memory: float64(t[history.WinMem]) / float64(max(1, t[history.WinMemTotal])),
		disk:   float64(t[history.WinDiskBusy]) / 10_000,
		diskMB: float64(t[history.WinDisk]) / 1000 / ms,
		netMb:  float64(t[history.WinNet]) * 8 / 1000 / ms,
		gpu:    float64(r.windows.GPU.Used) / 1000 / ms,
	}
}

func (r *Recorder) showLevels() {
	if r.cfg.Show == nil {
		return
	}
	l := r.pcLoad()
	net := l.netMb / r.settings.NetMbps
	pc := r.windows.Totals
	tip := fmt.Sprintf("CPU %.0f%%   Memory %.1f of %s\nDisk %.0f%%, %.1f MB/s\nNetwork %.0f%%, %.1f Mb/s",
		l.cpu*100, gigabytes(pc[history.WinMem]), sizeText(pc[history.WinMemTotal]), l.disk*100, l.diskMB, net*100, l.netMb)
	if r.windows.GPU.Known {
		tip += fmt.Sprintf("\nGPU %.0f%%", l.gpu*100)
	}
	if d := r.reporter(); d != nil && d.totals != nil {
		tip += fmt.Sprintf("\nWSL memory %.1f of %s", gigabytes(d.totals[history.VMMem]), sizeText(d.totals[history.VMMemTotal]))
	}
	r.cfg.Show(tray.Levels{l.cpu, l.memory, l.disk, net, l.gpu}, tip)
}

// running yields every process on both sides with the length of its last
// sample in ms. The WSL VM is left out while distros report what is inside;
// r.mu is held.
func (r *Recorder) running() iter.Seq2[*process.Proc, int64] {
	return func(yield func(*process.Proc, int64) bool) {
		length := int64(1)
		if r.windows != nil {
			length = r.windows.Length
		}
		for _, p := range r.cfg.Windows.Procs() {
			if (p.Owner != process.OwnerVM || len(r.distros) == 0) && !yield(p, length) {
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

// cost is what this program itself uses: the recorder, its agents and the
// window.
type cost struct {
	CPU    float64 `json:"cpu"`    // % of one thread, averaged over some seconds
	Memory uint64  `json:"memory"` // MB
}

func (r *Recorder) countOwn() {
	const (
		weight = .2               // of the newest sample
		starts = 10 * time.Second // which takes much more, and says nothing about the time after it
	)
	var cpu float64
	var memory uint64
	for p, length := range r.running() {
		if p.Owner == process.OwnerRecorder {
			if r.last-p.Start > starts.Milliseconds() {
				cpu += float64(p.Now.CPU) / float64(length) / 1000 * 100
			}
			memory += p.Mem
		}
	}
	r.own = cost{CPU: r.own.CPU + (cpu-r.own.CPU)*weight, Memory: memory / 1024}
}

// Close saves everything and ends all connections. Nothing is recorded after
// it. Windows may only wait a few seconds for it, so the history comes first.
func (r *Recorder) Close() {
	r.mu.Lock()
	first := !r.closed
	r.closed = true
	distros := slices.Collect(maps.Values(r.distros))
	r.mu.Unlock()
	if !first {
		return
	}
	r.store.Close()
	if err := r.save(); err != nil {
		logError("save", err)
	}
	var ending sync.WaitGroup
	for _, d := range distros {
		ending.Go(func() {
			if err := d.commands.Close(); err != nil {
				logError(d.name, err)
			}
		})
	}
	ending.Wait()
}
