//go:build windows

package demo

import (
	"math"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/atreas/task-recorder/internal/agentproto"
	"github.com/atreas/task-recorder/internal/history"
	"github.com/atreas/task-recorder/internal/process"
	"github.com/atreas/task-recorder/internal/winsample"
)

// The made-up PC.
const (
	threads    = 16
	totalMB    = 32 << 10
	vmMB       = 14 << 10
	vmSwapMB   = 4 << 10
	distroName = "Ubuntu"
	mbps       = 1e6 / 8 // bytes per second
)

// World is the made-up PC. It is a recorder.Sampler for its Windows side, and
// takes the commands for its WSL side.
type World struct {
	now, start time.Time // between them lies the made-up past

	mu       sync.Mutex
	windows  side
	wsl      side
	procs    map[uint32]*process.Proc // on Windows
	diskBusy float64
	cpu      float64 // of the whole PC, 0 to 1
	inside   load    // what WSL does as a whole
	counters agentproto.VM
	oomSeen  bool
	watched  bool
}

// NewWorld makes a PC whose past ends now.
func NewWorld(now time.Time) *World {
	w := &World{now: now, start: now.Add(-past), procs: map[uint32]*process.Proc{}}
	w.windows = side{programs: windowsPrograms(), running: map[uint32]bool{}, at: w.start}
	w.wsl = side{programs: wslPrograms(), running: map[uint32]bool{}, at: w.start}
	return w
}

// side is one of the two systems.
type side struct {
	programs []*program
	running  map[uint32]bool // by PID
	at       time.Time       // of the last sample
}

// load is what something uses: processor threads, MB, MB/s and Mb/s.
type load struct{ threads, memory, disk, net float64 }

func (l *load) add(o load) {
	l.threads += o.threads
	l.memory += o.memory
	l.disk += o.disk
	l.net += o.net
}

// alive says whether a program runs at a time, which is given relative to the
// end of the made-up past.
func (p *program) alive(t time.Duration) bool {
	return !p.stopped && (p.from == 0 || t >= p.from) && (p.to == 0 || t < p.to)
}

// at returns the load at a time, with some noise so that it looks alive.
func (p *program) at(t time.Duration) load {
	l := p.use(t)
	seed := uint64(p.pid)
	l.threads *= .45 + 1.1*noise(seed, t, 4*time.Second)
	l.memory *= .96 + .08*noise(seed+1, t, 50*time.Second)
	l.disk *= 1.6 * noise(seed+2, t, 3*time.Second)
	l.net *= .3 + 1.4*noise(seed+3, t, 5*time.Second)
	return l
}

// noise is a smooth random curve between 0 and 1 that is always the same for
// the same seed.
func noise(seed uint64, t, period time.Duration) float64 {
	x := float64(t) / float64(period)
	i := math.Floor(x)
	f := x - i
	f = f * f * (3 - 2*f)
	at := func(n int64) float64 {
		h := (seed+1)*0x9E3779B97F4A7C15 ^ uint64(n)*0xC2B2AE3D27D4EB4F
		h ^= h >> 29
		h *= 0xBF58476D1CE4E5B9
		h ^= h >> 32
		return float64(h%4096) / 4095
	}
	return at(int64(i))*(1-f) + at(int64(i)+1)*f
}

// ---- Windows

// Sample moves the Windows side on by length ms.
func (w *World) Sample(length int64) (totals []uint64, gone []*process.Proc) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.windows.at = w.windows.at.Add(time.Duration(length) * time.Millisecond)
	t, seconds := w.windows.at.Sub(w.now), float64(length)/1000
	sum := load{threads: .35, memory: 3100, disk: .4 * noise(1, t, 4*time.Second)} // Windows itself
	var fresh []*process.Proc
	for _, x := range w.windows.programs {
		p := w.procs[x.pid]
		if !x.alive(t) {
			if p != nil {
				gone = append(gone, p)
				delete(w.procs, x.pid)
			}
			continue
		}
		if p == nil {
			p = x.start(w.now)
			p.Parent = w.procs[x.ppid]
			w.procs[x.pid] = p
			fresh = append(fresh, p)
		}
		l := x.at(t)
		if x.vm {
			l = w.vmFromOutside()
		}
		sum.add(l)
		l.record(p, seconds)
	}
	process.ClassifyAll(fresh, false)
	w.cpu = min(1, sum.threads/threads)
	w.diskBusy = min(1, sum.disk/420)
	return []uint64{
		history.WinCPU:      uint64(w.cpu * threads * seconds * 1e6),
		history.WinMem:      uint64(sum.memory * 1024),
		history.WinDisk:     uint64(sum.disk * seconds * 1e6),
		history.WinNet:      uint64(sum.net * seconds * mbps),
		history.WinMemTotal: totalMB * 1024,
		history.WinThreads:  threads,
		history.WinDiskBusy: uint64(w.diskBusy * 10_000),
	}, gone
}

// vmFromOutside is the virtual machine as Windows sees it. It never gives
// memory back.
func (w *World) vmFromOutside() load {
	l := w.inside
	l.memory = max(l.memory, float64(vmMB)*.82)
	return l
}

func (l load) record(p *process.Proc, seconds float64) {
	p.Mem = uint64(l.memory * 1024)
	p.Now = process.Usage{CPU: uint64(l.threads * seconds * 1e6), Disk: uint64(l.disk * seconds * 1e6), Net: uint64(l.net * seconds * mbps)}
	p.PendCPU += p.Now.CPU
	p.PendDisk += p.Now.Disk
	p.PendNet += p.Now.Net
	p.TotalCPU += p.Now.CPU
	p.TotalIO += p.Now.Disk
	p.Threads, p.Handles = 12+p.PID%30, 200+p.PID%900
}

// Procs returns the processes on the Windows side.
func (w *World) Procs() map[uint32]*process.Proc { return w.procs }

// All yields them for the history.
func (w *World) All(yield func(*history.Tracked) bool) {
	for _, p := range w.procs {
		if !yield(&p.Tracked) {
			return
		}
	}
}

// Machine describes the hardware.
func (w *World) Machine() winsample.Machine {
	w.mu.Lock()
	defer w.mu.Unlock()
	t := time.Since(w.now)
	const free = 9 << 10 // MB
	read := int64(float64(w.diskBusy) * 260e3)
	return winsample.Machine{
		MHz: 3400 + int(900*w.cpu), Processes: 212, Threads: 3140, Handles: 104_300, Up: int64((52*time.Hour + t).Seconds()),
		Available: free, Commit: 30 << 10, CommitMax: 48 << 10,
		Disks: []winsample.Disk{
			{Name: "C:", Model: "Example SSD 1TB", SSD: true, Busy: int(w.diskBusy * 10_000), Read: read, Write: read / 3},
			{Name: "D:", Model: "Example HDD 4TB", Busy: int(60 * noise(9, t, 7*time.Second))},
		},
		Adapters: []winsample.Adapter{{Name: "Ethernet", Speed: 1_000_000, In: int64(3000 * noise(5, t, 6*time.Second)), Out: int64(500 * noise(6, t, 6*time.Second))}},
	}
}

// WatchThreads turns the load of each thread on or off.
func (w *World) WatchThreads(on bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.watched = on
}

// Threads spreads the load over the threads.
func (w *World) Threads() []int {
	w.mu.Lock()
	defer w.mu.Unlock()
	if !w.watched {
		return nil
	}
	loads := make([]int, threads)
	for i := range loads {
		loads[i] = int(100 * min(1, w.cpu*2*noise(uint64(100+i), time.Since(w.now), 5*time.Second)))
	}
	return loads
}

// DiskBusy is the share of time that the disk works.
func (w *World) DiskBusy() float64 { return w.diskBusy }

// CPUFactor is 1: the made-up processor always runs at its rated speed.
func (w *World) CPUFactor() float64 { return 1 }

// AddNetwork does nothing, because the traffic by app is made up too.
func (w *World) AddNetwork(map[uint32]uint64) {}

// Stop ends a made-up process on the Windows side.
func (w *World) Stop(p *process.Proc) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.windows.stop(p.PID)
	return nil
}

func (s *side) stop(pid uint32) {
	for _, x := range s.programs {
		if x.pid == pid {
			x.stopped = true
		}
	}
}

// ---- WSL

// Send takes the commands that would go to the agent. Only stopping matters.
func (w *World) Send(command string) {
	f := strings.Fields(command)
	if len(f) < 2 || f[0] != agentproto.CmdStop {
		return
	}
	if pid, err := strconv.ParseUint(f[1], 10, 32); err == nil {
		w.mu.Lock()
		defer w.mu.Unlock()
		w.wsl.stop(uint32(pid))
	}
}

// Close is part of recorder.Commands.
func (w *World) Close() error { return nil }

// linux moves the WSL side on and returns what the agent would report.
func (w *World) linux(at time.Time) (messages []any) {
	w.mu.Lock()
	defer w.mu.Unlock()
	t, seconds := at.Sub(w.now), at.Sub(w.wsl.at).Seconds()
	w.wsl.at = at
	inside := load{threads: .1, memory: 700}
	if len(w.wsl.running) == 0 {
		for id, title := range sessionTitles {
			messages = append(messages, agentproto.Title{Session: id, Text: title})
		}
	}
	for _, x := range w.wsl.programs {
		if !x.alive(t) {
			if w.wsl.running[x.pid] {
				messages = append(messages, agentproto.Gone{PID: int(x.pid)})
				delete(w.wsl.running, x.pid)
			}
			continue
		}
		if !w.wsl.running[x.pid] {
			w.wsl.running[x.pid] = true
			messages = append(messages, x.introduce(w.now))
		}
		l := x.at(t)
		inside.add(l)
		messages = append(messages, &agentproto.Usage{PID: int(x.pid), CPU: uint64(l.threads * seconds * 1e6), Mem: uint64(l.memory * 1024),
			Disk: uint64(l.disk * seconds * 1e6), Net: uint64(l.net * seconds * mbps)})
	}
	if t >= floodEnd-20*time.Second && t < floodEnd && !w.oomSeen {
		w.oomSeen = true
		messages = append(messages, agentproto.OOM{Name: "chrome", Mem: 412 << 10})
	}
	messages = append(messages, w.vmCounters(inside, seconds), agentproto.Frame{Time: at.UnixMilli(), Others: len(w.wsl.running)})
	return messages
}

func (w *World) vmCounters(l load, seconds float64) *agentproto.VM {
	const room = vmMB * .985 // what does not fit is swapped out
	swapped := max(0, l.memory-room)
	l.memory -= swapped
	w.inside = l
	c := &w.counters
	c.CPU += uint64(l.threads * seconds * 1e6)
	c.Disk += uint64(l.disk * seconds * 1e6)
	c.Net += uint64(l.net * seconds * mbps)
	c.MemTotal, c.MemUsed = vmMB<<10, uint64(l.memory*1024)
	c.SwapTotal, c.SwapUsed = vmSwapMB<<10, uint64(min(vmSwapMB, 180+swapped)*1024)
	c.SwapIO += uint64(swapped * seconds * 30e3)
	c.Threads = threads
	now := *c
	return &now
}
