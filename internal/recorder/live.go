//go:build windows

package recorder

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/atreas/task-recorder/internal/history"
	"github.com/atreas/task-recorder/internal/process"
	"github.com/atreas/task-recorder/internal/winsample"
)

// While the window is open it asks for one tick at a time. That comes straight
// from memory: no history is read, and the names that the window has already
// are left out.

// liveRequest is what the window shows at the moment.
type liveRequest struct {
	after   int64 // the last tick it has
	mode    mode
	group   string // whose processes it shows, or ""
	process string // the key of the process it shows, or ""
	threads bool   // whether it shows each thread
}

type liveAnswer struct {
	Table   *table   `json:"table"`
	Members *members `json:"members,omitempty"`
	Now     present  `json:"now"`
}

// present is what is known only about now and is not in the history.
type present struct {
	Machine winsample.Machine `json:"machine"`
	Own     cost              `json:"own"`
	Threads *threadTick       `json:"threads,omitempty"`
	Process *presentProcess   `json:"process,omitempty"`
}

// live waits for a tick that the window does not have yet.
func (r *Recorder) live(ctx context.Context, q liveRequest) (*liveAnswer, error) {
	if err := r.waitFor(ctx, q); err != nil {
		return nil, err
	}
	r.viewMu.Lock()
	defer r.viewMu.Unlock()
	r.mu.Lock()
	alive := r.alive()
	r.seen.forgetEnded(alive)
	groups, _ := r.snapshot(q.mode, "")
	x := &liveAnswer{Now: present{Machine: r.cfg.Windows.Machine(), Own: r.own}}
	if q.group != "" {
		a, total := r.snapshot(q.mode, q.group)
		x.Members = memberTable(a, total, alive)
		r.seen.members = r.seen.members.introduce(x.Members.Processes, q.after, x.Members.Last)
	}
	if q.threads {
		x.Now.Threads = r.threads.newest()
	}
	if q.process != "" {
		x.Now.Process = r.describe(q.process)
	}
	r.mu.Unlock()
	x.Table = r.table(groups, q.mode)
	r.seen.groups = r.seen.groups.introduce(x.Table.Groups, q.after, x.Table.Last)
	return x, nil
}

// waitFor notes that a window is open and returns when there is a tick that it
// does not have. That can be an older one, if the clock was set back.
func (r *Recorder) waitFor(ctx context.Context, q liveRequest) error {
	const patience = 6 * time.Second
	ctx, cancel := context.WithTimeoutCause(ctx, patience, errors.New("there are no new numbers; the PC may be too busy"))
	defer cancel()
	r.mu.Lock()
	defer r.mu.Unlock()
	r.liveUntil = time.Now().Add(attention)
	if !r.fast {
		select {
		case r.wake <- struct{}{}:
		default:
		}
	}
	return r.await(ctx, func() bool { return r.windows != nil && r.last != q.after })
}

// await returns once ok holds, which can change with every sample, or with the
// reason why ctx has ended. r.mu is held, except while it waits.
func (r *Recorder) await(ctx context.Context, ok func() bool) error {
	for !ok() {
		sampled := r.sampled
		r.mu.Unlock()
		select {
		case <-sampled:
		case <-ctx.Done():
		}
		r.mu.Lock()
		if ctx.Err() != nil {
			return context.Cause(ctx)
		}
	}
	return nil
}

// snapshot makes an aggregate with a single step out of the last sample. With
// a group only the processes in it have a key of their own, and total is how
// many there are. Both mutexes are held.
func (r *Recorder) snapshot(m mode, group string) (a *history.Aggregate, total int) {
	key, keep, single := m.key(), r.seen.wantGroups, m == byProcess
	if group != "" {
		key, keep, single = m.within(group), r.seen.wantMembers, true
	}
	shown := key
	if single {
		shown = only(keep, key)
	}
	put := func(p *process.Proc, length int64) {
		if k := key(p.Source, &p.Def); k != "" {
			total++
			if single && (group != "" && len(keep) < fewMembers || r.standsOut(p, length)) {
				keep[k] = true // from now on, or its row would come and go
			}
		}
		addProcess(a, shown(p.Source, &p.Def), p, length)
	}
	length := r.windows.Length
	a = history.NewAggregate(r.last-length, length, 1, shown)
	a.Last = r.last
	addSource(a, history.Windows, r.windows.Totals, length)
	a.AddGPU(r.windows.GPU, 0, float64(length), 1)
	for _, p := range r.cfg.Windows.Procs() {
		put(p, length)
	}
	for _, d := range r.distros {
		if d.last == 0 || time.Since(d.heard) > 3*calm { // nothing yet, or stuck
			continue
		}
		totals := d.totals
		if r.reporter() != d {
			totals = nil
		}
		addSource(a, d.name, totals, d.length)
		for _, p := range d.procs {
			put(p, d.length)
		}
	}
	return a, total
}

func addSource(a *history.Aggregate, name string, totals []uint64, length int64) {
	a.Length[name] = []float64{float64(length)}
	a.AddTotals(name, totals, 0, float64(length), 1)
}

func addProcess(a *history.Aggregate, key string, p *process.Proc, length int64) {
	const leastCounted = 2 << 10 // KB; the history does not have smaller ones either
	ms := float64(length)
	g := a.Group(key, p.Source)
	g.Def = &p.Def
	g.Biggest(&p.Def, p.Mem)
	a.Add(g, history.CPU, 0, float64(p.Now.CPU))
	a.Add(g, history.Disk, 0, float64(p.Now.Disk))
	a.Add(g, history.Net, 0, float64(p.Now.Net))
	a.Add(g, history.GPU, 0, float64(p.Now.GPU))
	a.Add(g, history.Mem, 0, float64(p.Mem)*ms)
	a.Add(g, history.Swap, 0, float64(p.Swap)*ms)
	if p.Mem >= leastCounted || p.Swap >= leastCounted {
		a.Add(g, history.Count, 0, ms)
	}
}

// standsOut gives a process a row in the live picture that it does not have in
// the history.
func (r *Recorder) standsOut(p *process.Proc, length int64) bool {
	const (
		memory = 100 << 10 // KB
		cpu    = 0.005     // of the whole PC
		disk   = 1 << 20   // bytes/s
		net    = 100_000   // bit/s
		gpu    = 0.005     // of the whole GPU
	)
	seconds, threads := float64(length)/1000, float64(r.windows.Totals[history.WinThreads])
	return p.Mem >= memory ||
		float64(p.Now.CPU)/1e6 >= cpu*seconds*threads ||
		float64(p.Now.Disk) >= disk*seconds || float64(p.Now.Net)*8 >= net*seconds ||
		float64(p.Now.GPU)/1e6 >= gpu*seconds
}

type presentProcess struct {
	Key      string `json:"key"`
	Threads  uint32 `json:"threads"`
	Handles  uint32 `json:"handles"`
	CPU      int64  `json:"cpu"`   // seconds since it started
	Moved    int64  `json:"moved"` // MB read and written since then
	Parent   string `json:"parent"`
	Children int    `json:"children"` // that still run
}

// describe adds what only a running process can tell; r.mu is held.
func (r *Recorder) describe(key string) *presentProcess {
	var found *process.Proc
	for p := range r.running() {
		if processKey(p.Source, &p.Def) == key {
			found = p
			break
		}
	}
	if found == nil {
		return nil
	}
	x := &presentProcess{Key: key, Threads: found.Threads, Handles: found.Handles, CPU: int64(found.TotalCPU / 1e6), Moved: int64(found.TotalIO >> 20)}
	if parent := found.Parent; parent != nil {
		x.Parent = fmt.Sprintf("%s (PID %d)", parent.Program, parent.PID)
	}
	for p := range r.running() {
		if p.Parent == found {
			x.Children++
		}
	}
	return x
}
