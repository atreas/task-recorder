//go:build windows

package recorder

import (
	"io"
	"log"
	"time"

	"github.com/atreas/task-recorder/internal/agentproto"
	"github.com/atreas/task-recorder/internal/history"
	"github.com/atreas/task-recorder/internal/process"
)

// Commands takes what is sent to an agent. It must not block.
type Commands interface {
	Send(command string)
	io.Closer
}

// Distro is a WSL distro with an agent in it.
type Distro struct {
	r        *Recorder
	name     string
	commands Commands

	procs       map[uint32]*process.Proc
	fresh, gone []*process.Proc // since the last frame
	frames      uint32
	last        int64 // end of the last frame, by the clock of Windows
	length      int64 // of the last frame, in ms
	clock       clockGap
	counters    *agentproto.VM // as last reported
	totals      []uint64       // what they grew by, in the order of history.VMCPU
	heard       time.Time      // when the last frame came
	busy        time.Time      // when something besides WSL itself last ran
}

// Attach begins to record a distro. Its messages go to Receive.
func (r *Recorder) Attach(name string, c Commands, now time.Time) *Distro {
	r.mu.Lock()
	defer r.mu.Unlock()
	d := &Distro{r: r, name: name, commands: c, procs: map[uint32]*process.Proc{}, frames: 1, heard: now, busy: now}
	r.distros[name] = d
	c.Send(guardCommand(r.settings))
	d.setPace(r.pause())
	return d
}

// Detach writes down that everything in the distro is out of sight.
func (d *Distro) Detach(now time.Time) {
	r := d.r
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.distros, d.name)
	if d.last == 0 {
		return
	}
	all := make([]*process.Proc, 0, len(d.procs))
	for _, p := range d.procs {
		all = append(all, p)
	}
	end := max(d.last+1, min(now.UnixMilli(), d.last+calm.Milliseconds()))
	r.append(d.name, &history.Tick{End: end, Length: 1}, nil, all, func(func(*history.Tracked) bool) {})
}

func (d *Distro) setPace(every time.Duration) {
	d.commands.Send(agentproto.Every(every.Milliseconds()))
}

// Receive takes in a message of the agent. It returns false when nothing has
// run in the distro for a while: then the agent should go, or it would keep
// WSL from shutting the distro down.
func (d *Distro) Receive(message any, now time.Time) bool {
	const idle = 2 * time.Minute
	r := d.r
	r.mu.Lock()
	defer r.mu.Unlock()
	switch m := message.(type) {
	case *agentproto.Usage:
		d.usage(m)
	case *agentproto.Process:
		d.process(m)
	case agentproto.Gone:
		if p := d.procs[uint32(m.PID)]; p != nil {
			d.gone = append(d.gone, p)
			delete(d.procs, p.PID)
		}
	case *agentproto.VM:
		d.vm(m)
	case agentproto.OOM:
		if r.reporter() == d { // every distro sees it
			r.ranOut(m, now)
		}
	case agentproto.Title:
		r.names.setSession(m.Session, m.Text, "", now)
	case agentproto.Guarded:
		r.guardActed(m, now)
	case agentproto.Stopped:
		log.Printf("%s: stop PID %d: %s", d.name, m.PID, m.Result)
	case agentproto.Frame:
		d.frame(m, now)
		return now.Sub(d.busy) <= idle
	}
	return true
}

func (d *Distro) usage(m *agentproto.Usage) {
	p := d.procs[uint32(m.PID)]
	if p == nil {
		return
	}
	p.Now = process.Usage{CPU: d.r.adjustCPU(m.CPU), Disk: m.Disk, Net: m.Net}
	p.Mem, p.Swap, p.Seen = m.Mem, m.Swap, d.frames
	p.PendCPU += p.Now.CPU
	p.PendDisk += m.Disk
	p.PendNet += m.Net
}

// adjustCPU turns CPU time as Linux counts it into the figure Task Manager
// would show.
func (r *Recorder) adjustCPU(us uint64) uint64 {
	return uint64(float64(us) * r.cfg.Windows.CPUFactor())
}

func (d *Distro) process(m *agentproto.Process) {
	pid := uint32(m.PID)
	p := d.procs[pid]
	if p == nil || p.StartKey != m.Start {
		if p != nil {
			d.gone = append(d.gone, p)
		}
		p = &process.Proc{Source: d.name, StartKey: m.Start}
		p.PID, p.Start = pid, m.Born+d.clock.gap
		d.procs[pid] = p
	}
	p.PPID, p.Name, p.Cwd, p.Exe, p.Cmd = uint32(m.PPID), m.Name, m.Cwd, m.Exe, m.Cmd
	p.GitRoot, p.Container = m.GitRoot, m.Container
	if m.Session != "" {
		p.Session = m.Session
	}
	d.fresh = append(d.fresh, p)
}

// vm turns the counters of the virtual machine into what they grew by.
func (d *Distro) vm(m *agentproto.VM) {
	if b := d.counters; b != nil {
		grew := func(now, before uint64) uint64 { return now - min(now, before) }
		d.totals = []uint64{
			history.VMCPU:       d.r.adjustCPU(grew(m.CPU, b.CPU)),
			history.VMMem:       m.MemUsed,
			history.VMDisk:      grew(m.Disk, b.Disk),
			history.VMNet:       grew(m.Net, b.Net),
			history.VMMemTotal:  m.MemTotal,
			history.VMThreads:   m.Threads,
			history.VMSwap:      m.SwapUsed,
			history.VMSwapTotal: m.SwapTotal,
			history.VMSwapIO:    grew(m.SwapIO, b.SwapIO),
		}
	}
	d.counters = m
}

// clockGap follows the clock of the virtual machine, which drifts away from
// that of Windows. A late delivery only ever makes the gap look larger, so it
// follows the smallest one seen and lets that grow slowly.
type clockGap struct {
	known bool
	gap   int64 // ms to add to the clock of the VM
}

func (c *clockGap) correct(theirs, ours int64) int64 {
	const resumed, creep = 600_000, 2 // ms; the first after the PC has slept
	if gap := ours - theirs; !c.known || gap < c.gap || gap > c.gap+resumed {
		c.gap, c.known = gap, true
	} else {
		c.gap += min(gap-c.gap, creep)
	}
	return theirs + c.gap
}

// frame closes a tick: the processes are sorted and what they did is written.
func (d *Distro) frame(m agentproto.Frame, now time.Time) {
	r := d.r
	end := d.clock.correct(m.Time, now.UnixMilli())
	first := d.last == 0
	d.length = calm.Milliseconds()
	if !first {
		d.length = max(1, end-d.last)
	}
	d.heard = now
	if m.Others > 0 {
		d.busy = now
	}
	d.sort(now)

	tick := &history.Tick{End: end, Length: d.length}
	if d.totals != nil && r.reporter() == d {
		tick.Totals = d.totals
		r.watchVM(d, now)
	}
	var changed []*process.Proc
	for _, p := range d.procs {
		if p.Seen != d.frames {
			p.Now = process.Usage{}
		}
		if p.Changed() {
			changed = append(changed, p)
		}
	}
	if !first { // the first one only sets the baseline
		r.append(d.name, tick, changed, d.gone, d.all)
	}
	d.gone, d.last = nil, end
	d.frames++
}

// sort links the new processes to their parents and finds out whom they
// belong to.
func (d *Distro) sort(now time.Time) {
	r := d.r
	for _, p := range d.fresh {
		if parent := d.procs[p.PPID]; parent != nil && parent != p {
			p.Parent = parent
		} else if p.PPID == 0 {
			p.Parent = nil
		}
	}
	news := false
	for _, p := range d.fresh {
		if p.IsClaude() && p.Session != "" {
			r.names.setSession(p.Session, "", p.Project(), now)
		} else if claude := p.AdoptSession(); claude != nil {
			r.names.setSession(claude.Session, "", claude.Project(), now)
			news = true
		}
		if r.cfg.Containers != nil && p.Container != "" && r.names.ask(p.Container) {
			go r.nameContainers()
		}
	}
	todo := d.fresh
	if news {
		todo = make([]*process.Proc, 0, len(d.procs))
		for _, p := range d.procs {
			todo = append(todo, p)
		}
	}
	process.ClassifyAll(todo, news)
	d.fresh = nil
}

func (d *Distro) all(yield func(*history.Tracked) bool) {
	for _, p := range d.procs {
		if !yield(&p.Tracked) {
			return
		}
	}
}

// reporter picks the one distro whose numbers for the whole virtual machine
// are used, because all distros share it. r.mu is held.
func (r *Recorder) reporter() *Distro {
	if d := r.distros[r.primary]; d != nil {
		return d
	}
	var best *Distro
	for _, d := range r.distros {
		if d.counters != nil && (best == nil || d.name < best.name) {
			best = d
		}
	}
	if best != nil {
		r.primary = best.name
	}
	return best
}
