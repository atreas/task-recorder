//go:build windows

package recorder

import (
	"fmt"
	"hash/crc32"
	"io"
	"log"
	"maps"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/atreas/task-recorder/internal/agentproto"
	"github.com/atreas/task-recorder/internal/history"
	"github.com/atreas/task-recorder/internal/process"
)

// Commands takes what is sent to an agent. Send must not block; it returns
// false if the command could not be taken.
type Commands interface {
	Send(command string) bool
	io.Closer
}

// Distro is a WSL distro with an agent in it.
type Distro struct {
	r        *Recorder
	name     string
	commands Commands
	waiting  []any  // messages whose frame is not complete yet; see Receive
	boot     uint32 // tells one run of the virtual machine from another

	// The rest is guarded by r.mu.

	procs       map[uint32]*process.Proc
	fresh, gone []*process.Proc // since the last frame
	frames      uint32
	last        int64 // end of the last frame, by the clock of Windows, or 0
	at          int64 // and by the clock of the VM
	length      int64 // of the last frame, in ms
	clock       clockGap
	counters    *agentproto.VM // as last reported
	totals      []uint64       // what they grew by, in the order of history.VMCPU; nil until that is known
	heard       time.Time      // when the last frame came
	inUse       time.Time      // when something besides the agent last kept the distro running
}

// Attach begins to record a distro. Its messages go to Receive.
func (r *Recorder) Attach(name string, c Commands, now time.Time) *Distro {
	r.mu.Lock()
	defer r.mu.Unlock()
	d := &Distro{r: r, name: name, commands: c, procs: map[uint32]*process.Proc{}, frames: 1, length: calm.Milliseconds(), heard: now, inUse: now}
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
	d.takeIn(now) // the last words may say why
	delete(r.distros, d.name)
	if d.last != 0 {
		all := slices.Collect(maps.Values(d.procs))
		r.write(d.name, &history.Tick{End: d.last + 1, Length: 1}, nil, all)
	}
}

func (d *Distro) setPace(every time.Duration) {
	d.commands.Send(agentproto.Every(every.Milliseconds()))
}

// Receive takes in a message of the agent. Nothing counts before its frame is
// complete, so nobody ever sees half of one. It returns false when the agent
// should go; see idle.
func (d *Distro) Receive(message any, now time.Time) (stay bool) {
	if answer, ok := message.(agentproto.Tuned); ok { // somebody waits for it
		d.r.mu.Lock()
		defer d.r.mu.Unlock()
		d.r.tunings.answer(answer)
		return true
	}
	frame, complete := message.(agentproto.Frame)
	if !complete {
		d.waiting = append(d.waiting, message)
		return true
	}
	r := d.r
	r.mu.Lock()
	defer r.mu.Unlock()
	d.takeIn(now)
	d.frame(frame, now)
	return !d.idle(now)
}

func (d *Distro) takeIn(now time.Time) {
	r := d.r
	for _, message := range d.waiting {
		switch m := message.(type) {
		case agentproto.Boot:
			d.boot = crc32.ChecksumIEEE([]byte(m.ID))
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
			r.names.session(m.Session, now).Name = m.Text
		case agentproto.Guarded:
			r.guardActed(m, now)
		case agentproto.Stopped:
			log.Printf("%s: stop PID %d: %s", d.name, m.PID, m.Result)
		}
	}
	clear(d.waiting)
	d.waiting = d.waiting[:0]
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
	known := p != nil && p.StartKey == m.Start
	if !known {
		if p != nil {
			d.gone = append(d.gone, p)
		}
		p = &process.Proc{Source: d.name, StartKey: m.Start}
		p.PID, p.StartID = pid, uint64(d.boot)<<32|m.Start&math.MaxUint32
		d.procs[pid] = p
	}
	before := p.Def
	p.PPID, p.Name, p.Cwd, p.Exe, p.Cmd = uint32(m.PPID), m.Name, m.Cwd, m.Exe, m.Cmd
	p.Redefine = p.Redefine || known && p.Def != before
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

// clockGap is what separates the clock of the virtual machine from that of
// Windows. The two drift apart. A late message can only make the gap look
// larger, so the smallest of the last ones is the best guess.
type clockGap struct {
	last  [30]int64 // ms
	count int
}

// correct returns their time by our clock, given the time a message arrived.
func (c *clockGap) correct(theirs, ours int64) int64 {
	c.last[c.count%len(c.last)] = ours - theirs
	c.count++
	return theirs + slices.Min(c.last[:min(c.count, len(c.last))])
}

// frame closes a tick: the processes are sorted and what they did is written.
func (d *Distro) frame(m agentproto.Frame, now time.Time) {
	r := d.r
	end := d.clock.correct(m.Time, now.UnixMilli())
	first := d.last == 0
	if !first {
		d.length = max(1, m.Time-d.at)
	}
	d.last, d.at, d.heard = end, m.Time, now
	for _, p := range d.fresh {
		if p.Start == 0 {
			p.Start = end - m.Time + int64(p.StartKey)*agentproto.ClockTick.Milliseconds()
		}
		if parent := d.procs[p.PPID]; parent != nil && parent != p {
			p.Parent = parent
		} else if p.PPID == 0 {
			p.Parent = nil
		}
	}
	r.welcome(d.fresh, d.procs, now)
	d.fresh = nil
	for _, p := range d.procs {
		if p.Seen != d.frames {
			p.Now = process.Usage{}
		}
	}
	d.frames++
	if !first { // the first one only sets the baseline
		tick := &history.Tick{End: end, Length: d.length}
		if d.totals != nil && r.reporter() == d {
			tick.Totals = d.totals
			r.watchVM(d, now)
		}
		r.write(d.name, tick, d.procs, d.gone)
	}
	d.gone = nil
}

// WSL shuts a distro down when the last program on the Windows side has let go
// of it, no matter what still runs inside. The agent is held by such a program
// too, so it has to leave a distro that nobody else uses, or the distro, and
// with it the virtual machine and all its memory, would stay forever.
//
// For every program that holds on to the distro, WSL has a process in there
// called Relay, with the PID of the first process that the program started.

const relayPrefix = "Relay("

func relayOf(pid uint32) string { return fmt.Sprintf("%s%d)", relayPrefix, pid) }

// idle says whether the agent should leave.
func (d *Distro) idle(now time.Time) bool {
	const patience = 2 * time.Minute
	left, init := d.r.left, d.procs[1]
	switch {
	case d.held():
		delete(left, d.name)
		d.inUse = now
	case init == nil, left[d.name] == init.StartID: // it went on without the agent, so something else needs it
		d.inUse = now
	case now.Sub(d.inUse) >= patience:
		left[d.name] = init.StartID
		return true
	}
	return false
}

// held says whether anyone but an agent holds on to the distro. If that cannot
// be told, because this version of WSL works in another way, it says so too.
func (d *Distro) held() bool {
	var relays, agents []string
	for _, p := range d.procs {
		switch {
		case p.Name == agentproto.Program:
			agents = append(agents, relayOf(p.PID))
		case strings.HasPrefix(p.Name, relayPrefix):
			relays = append(relays, p.Name)
		}
	}
	others := 0
	for _, name := range relays {
		if !slices.Contains(agents, name) {
			others++
		}
	}
	return others > 0 || len(relays) == 0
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
