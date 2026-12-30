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
	"github.com/atreas/task-recorder/internal/recorder"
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
	booted     time.Time // when WSL started

	mu       sync.Mutex
	windows  side
	wsl      side
	procs    map[uint32]*process.Proc // on Windows
	tuned    tunings
	diskBusy float64
	cpu      float64 // of the whole PC, 0 to 1
	gpu      float64
	inside   load // what WSL does as a whole
	counters agentproto.VM
	oomSeen  bool

	distro *recorder.Distro // where its side of WSL reports
}

// NewWorld makes a PC whose past ends now.
func NewWorld(now time.Time) *World {
	w := &World{now: now, start: now.Add(-past), procs: map[uint32]*process.Proc{}, tuned: tunings{}}
	w.booted = w.start.Add(-time.Hour)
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

// load is what something uses: processor threads, MB, MB/s, Mb/s, and the
// GPU from 0 to 1.
type load struct{ threads, memory, disk, net, gpu float64 }

func (l *load) add(o load) {
	l.threads += o.threads
	l.memory += o.memory
	l.disk += o.disk
	l.net += o.net
	l.gpu += o.gpu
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
	l.gpu *= .6 + .7*noise(seed+4, t, 4*time.Second)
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

// Sample moves the Windows side on.
func (w *World) Sample(now time.Time) *winsample.Sample {
	w.mu.Lock()
	defer w.mu.Unlock()
	result := &winsample.Sample{Length: now.Sub(w.windows.at).Milliseconds()}
	w.windows.at = now
	t, seconds := now.Sub(w.now), float64(result.Length)/1000
	sum := load{threads: .35, memory: 3100, disk: .4 * noise(1, t, 4*time.Second), gpu: .004} // Windows itself
	for _, x := range w.windows.programs {
		p := w.procs[x.pid]
		if !x.alive(t) {
			if p != nil {
				result.Gone = append(result.Gone, p)
				delete(w.procs, x.pid)
			}
			continue
		}
		if p == nil {
			p = x.start(w.now)
			p.Parent = w.procs[x.ppid]
			w.procs[x.pid] = p
			result.Fresh = append(result.Fresh, p)
		}
		l := x.at(t)
		if x.vm {
			l = w.vmFromOutside()
		}
		sum.add(l)
		l.record(p, seconds)
	}
	w.cpu = min(1, sum.threads/threads)
	w.diskBusy = min(1, sum.disk/420)
	w.gpu = min(1, sum.gpu)
	result.GPU = history.GPULoad{Known: true, Used: uint64(w.gpu * seconds * 1e6)}
	result.Totals = []uint64{
		history.WinCPU:      uint64(w.cpu * threads * seconds * 1e6),
		history.WinMem:      uint64(sum.memory * 1024),
		history.WinDisk:     uint64(sum.disk * seconds * 1e6),
		history.WinNet:      uint64(sum.net * seconds * mbps),
		history.WinMemTotal: totalMB * 1024,
		history.WinThreads:  threads,
		history.WinDiskBusy: uint64(w.diskBusy * 10_000),
	}
	for i := range threads {
		share := w.cpu * 2 * noise(uint64(100+i), t, 5*time.Second)
		result.Threads = append(result.Threads, int(100*min(1, share)))
	}
	return result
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
	p.Now = process.Usage{CPU: uint64(l.threads * seconds * 1e6), Disk: uint64(l.disk * seconds * 1e6), Net: uint64(l.net * seconds * mbps), GPU: uint64(l.gpu * seconds * 1e6)}
	p.PendCPU += p.Now.CPU
	p.PendDisk += p.Now.Disk
	p.PendNet += p.Now.Net
	p.PendGPU += p.Now.GPU
	p.TotalCPU += p.Now.CPU
	p.TotalIO += p.Now.Disk
	p.Threads, p.Handles = 12+p.PID%30, 200+p.PID%900
}

// Procs returns the processes on the Windows side.
func (w *World) Procs() map[uint32]*process.Proc { return w.procs }

// Machine describes the hardware.
func (w *World) Machine() winsample.Machine {
	w.mu.Lock()
	defer w.mu.Unlock()
	t := time.Since(w.now)
	const free = 9 << 10 // MB
	read := int64(float64(w.diskBusy) * 260e3)
	return winsample.Machine{
		MHz: 3400 + int(900*w.cpu), Processes: 212, Threads: 3140, Handles: 104_300, Up: int64((52*time.Hour + t).Seconds()),
		Installed: totalMB, Available: free, Committed: 30 << 10, CommitLimit: 48 << 10,
		Disks: []winsample.Disk{
			{Name: "C:", Model: "Example SSD 1TB", SSD: true, Busy: int(w.diskBusy * 10_000), Read: read, Written: read / 3},
			{Name: "D:", Model: "Example HDD 4TB", Busy: int(60 * noise(9, t, 7*time.Second))},
		},
		Adapters: []winsample.Adapter{{Name: "Ethernet", Received: int64(3000 * noise(5, t, 6*time.Second)), Sent: int64(500 * noise(6, t, 6*time.Second))}},
		GPUs:     []winsample.GPU{{Name: "Example Graphics 12 GB", Busy: int(w.gpu * 10_000), Memory: 2600 + int64(5000*w.gpu), Installed: 12 << 10}},
	}
}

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

// Send takes the commands that would go to the agent. Only those that are about
// processes matter.
func (w *World) Send(command string) bool {
	f := strings.Fields(command)
	if len(f) > 3 && f[0] == agentproto.CmdTune {
		go w.distro.Receive(w.tuneLinux(f), time.Now()) // the recorder is busy sending
	}
	if len(f) < 2 || f[0] != agentproto.CmdStop {
		return true
	}
	pid, err := strconv.ParseUint(f[1], 10, 32)
	if err != nil {
		return false
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.wsl.stop(uint32(pid))
	return true
}

// Tune changes how the made-up processor is shared out, which makes no
// difference to what a program does.
func (w *World) Tune(p *process.Proc, change process.Tuning) (process.Tuning, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.tuned.change(p.PID, change), nil
}

// tunings are what was changed, by PID.
type tunings map[uint32]process.Tuning

func (t tunings) change(pid uint32, change process.Tuning) process.Tuning {
	now, ok := t[pid]
	if !ok {
		now = process.Tuning{Priority: process.Normal, Threads: 1<<threads - 1}
	}
	if change.Priority != "" {
		now.Priority = change.Priority
	}
	if change.Threads != 0 {
		now.Threads = change.Threads
	}
	t[pid] = now
	return now
}

// tuneLinux answers agentproto.Tune.
func (w *World) tuneLinux(f []string) agentproto.Tuned {
	w.mu.Lock()
	defer w.mu.Unlock()
	var change process.Tuning
	request, _ := strconv.ParseUint(f[1], 10, 64)
	if nice, err := strconv.Atoi(f[2]); err == nil {
		change.Priority = process.OfNice(nice)
	}
	change.Threads, _ = strconv.ParseUint(f[3], 10, 64) // 0 if it is to stay the same
	x := agentproto.Tuned{Request: request, Threads: threads}
	for _, target := range f[4:] {
		id, _, _ := strings.Cut(target, ":")
		pid, err := strconv.ParseUint(id, 10, 32)
		if err != nil {
			continue
		}
		now := w.tuned.change(uint32(pid), change)
		nice, _ := now.Priority.Nice()
		if x.Count == 0 {
			x.Nicest, x.Rudest, x.Every = nice, nice, now.Threads
		}
		x.Nicest, x.Rudest = max(x.Nicest, nice), min(x.Rudest, nice)
		x.Every &= now.Threads
		x.Any |= now.Threads
		x.Count++
	}
	return x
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
	var used []*agentproto.Usage
	if len(w.wsl.running) == 0 {
		messages = append(messages, agentproto.Boot{ID: "demo"})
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
			messages = append(messages, x.introduce(w.now.Sub(w.booted)))
		}
		l := x.at(t)
		inside.add(l)
		u := &agentproto.Usage{PID: int(x.pid), CPU: uint64(l.threads * seconds * 1e6), Mem: uint64(l.memory * 1024),
			Disk: uint64(l.disk * seconds * 1e6), Net: uint64(l.net * seconds * mbps)}
		used, messages = append(used, u), append(messages, u)
	}
	// What does not fit into the memory is swapped out, the same share of all.
	swapped := max(0, inside.memory-vmMB*.985)
	for _, u := range used {
		u.Swap = uint64(float64(u.Mem) * swapped / inside.memory)
		u.Mem -= u.Swap
	}
	inside.memory -= swapped
	if t >= floodEnd-20*time.Second && t < floodEnd && !w.oomSeen {
		w.oomSeen = true
		messages = append(messages, agentproto.OOM{Name: "chrome", Mem: 412 << 10})
	}
	messages = append(messages, w.vmCounters(inside, swapped, seconds), agentproto.Frame{Time: at.Sub(w.booted).Milliseconds()})
	return messages
}

func (w *World) vmCounters(l load, swapped, seconds float64) *agentproto.VM {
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
