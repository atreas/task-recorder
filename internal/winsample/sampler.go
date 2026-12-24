//go:build windows

// Package winsample measures Windows: every process, and the processor,
// memory, disks and network adapters as a whole. It needs no administrator
// rights.
package winsample

import (
	"maps"
	"runtime"
	"syscall"
	"unsafe"

	"github.com/atreas/task-recorder/internal/history"
	"github.com/atreas/task-recorder/internal/process"
	"github.com/atreas/task-recorder/internal/winapi"
)

var (
	ntdll         = syscall.NewLazyDLL("ntdll.dll")
	querySystem   = ntdll.NewProc("NtQuerySystemInformation")
	memoryStatus  = winapi.Kernel32.NewProc("GlobalMemoryStatusEx")
	systemTimes   = winapi.Kernel32.NewProc("GetSystemTimes")
	tickCount     = winapi.Kernel32.NewProc("GetTickCount64")
	deviceControl = winapi.Kernel32.NewProc("DeviceIoControl")
)

// Classes of NtQuerySystemInformation.
const (
	systemProcesses   = 5
	systemProcessPath = 88
)

// Sampler reads Windows. It is not safe for use by several goroutines.
type Sampler struct {
	buf     []byte
	procs   map[uint32]*process.Proc
	tick    uint32
	count   counts
	memory  memoryStatusEx
	cpu     cpuMeter
	disks   disks
	net     adapters
	details details
	perApp  map[uint32]uint64 // network bytes by PID, from the trace
}

// counts are sums over all processes.
type counts struct{ processes, threads, handles int }

// New prepares a sampler. The first call of Sample only sets the baseline.
func New() *Sampler {
	return &Sampler{buf: make([]byte, 2<<20), procs: map[uint32]*process.Proc{},
		cpu: newCPUMeter(), disks: openDisks(), net: adapters{row: make([]uint64, rowSize/8)}, details: newDetails()}
}

// Procs returns the processes of the last sample, by PID.
func (s *Sampler) Procs() map[uint32]*process.Proc { return s.procs }

// AddNetwork takes in what the network trace saw. It counts in the next sample.
func (s *Sampler) AddNetwork(bytes map[uint32]uint64) {
	if s.perApp == nil {
		s.perApp = bytes
		return
	}
	for pid, n := range bytes {
		s.perApp[pid] += n
	}
}

// systemProcess is the documented and the well-known part of
// SYSTEM_PROCESS_INFORMATION. The threads of the process follow it.
type systemProcess struct {
	next                     uint32
	threads                  uint32
	privateWorkingSet        uint64 // bytes, the figure Task Manager shows
	hardFaults               uint32
	maxThreads               uint32
	cycles                   uint64
	created, user, kernel    uint64 // 100 ns
	nameLength, nameMax      uint16 // bytes
	name                     *uint16
	basePriority             int32
	pid, parent              uint64
	handles                  uint32
	session                  uint32
	key                      uintptr
	peakVirtual, virtual     uintptr
	pageFaults               uint32
	peakWorkingSet           uintptr
	workingSet               uintptr
	pool                     [4]uintptr
	pagefile, peakPagefile   uintptr
	private                  uintptr
	reads, writes, others    uint64
	read, written, otherwise uint64 // bytes
}

const (
	statusLengthMismatch = 0xC0000004
	largestBuffer        = 64 << 20
	unixEpoch            = 116_444_736_000_000_000 // in 100 ns since 1601
	hundredNs            = 10                      // per µs
)

// listProcesses fills s.buf with a snapshot of all processes. It is one system
// call, but Windows walks every thread of the machine for it, and that is
// nearly all the work the recorder does. So nothing else here may ask for the
// same list a second time, not even indirectly, as GetPerformanceInfo does.
func (s *Sampler) listProcesses() bool {
	for {
		var need uint32
		r, _, _ := querySystem.Call(systemProcesses, uintptr(unsafe.Pointer(&s.buf[0])), uintptr(len(s.buf)), uintptr(unsafe.Pointer(&need)))
		if r == 0 {
			return true
		}
		if uint32(r) != statusLengthMismatch || len(s.buf) > largestBuffer {
			return false
		}
		s.buf = make([]byte, int(need)+512<<10)
	}
}

// Sample measures everything once. length is the time since the last call in
// ms. It returns the totals in the order of history.WinCPU and so on, and the
// processes that have ended. totals is nil if Windows did not answer.
func (s *Sampler) Sample(length int64) (totals []uint64, gone []*process.Proc) {
	if !s.listProcesses() {
		return nil, nil
	}
	s.tick++
	used := s.cpu.sample()
	s.count = counts{}
	var fresh []*process.Proc
	for offset := 0; ; {
		x := (*systemProcess)(unsafe.Pointer(&s.buf[offset]))
		if x.pid != 0 { // the idle process is not one
			p, isNew, before := s.take(x)
			if before != nil {
				gone = append(gone, before)
			}
			if isNew {
				fresh = append(fresh, p)
			}
		}
		s.count.processes++
		s.count.threads += int(x.threads)
		s.count.handles += int(x.handles)
		if x.next == 0 {
			break
		}
		offset += int(x.next)
	}
	for pid, p := range s.procs {
		if p.Seen != s.tick {
			gone = append(gone, p)
			delete(s.procs, pid)
		}
	}
	s.introduce(fresh)
	s.addNetwork()
	s.memory.read()
	moved, busy := s.disks.sample()
	return []uint64{
		history.WinCPU:      used,
		history.WinMem:      (s.memory.total - s.memory.available) / 1024,
		history.WinDisk:     moved,
		history.WinNet:      s.net.sample(length),
		history.WinMemTotal: s.memory.total / 1024,
		history.WinThreads:  uint64(runtime.NumCPU()),
		history.WinDiskBusy: uint64(busy*10_000 + 0.5),
	}, gone
}

// take updates one process from the list. before is an ended one that had the
// same PID.
func (s *Sampler) take(x *systemProcess) (p *process.Proc, isNew bool, before *process.Proc) {
	pid := uint32(x.pid)
	cpu, io := (x.user+x.kernel)/hundredNs, x.read+x.written
	p = s.procs[pid]
	if p != nil && p.StartKey != x.created {
		p, before = nil, p
	}
	if isNew = p == nil; isNew {
		p = &process.Proc{Source: history.Windows, StartKey: x.created, WinSession: x.session}
		p.PID, p.PPID = pid, uint32(x.parent)
		p.Start = max(0, (int64(x.created)-unixEpoch)/hundredNs/1000)
		if x.name != nil {
			p.Name = syscall.UTF16ToString(unsafe.Slice(x.name, x.nameLength/2))
		}
		if s.tick == 1 { // what came before the recorder does not count
			p.TotalCPU, p.TotalIO = cpu, io
		}
		s.procs[pid] = p
	}
	p.Seen = s.tick
	p.Mem = x.privateWorkingSet / 1024
	p.Threads, p.Handles = x.threads, x.handles
	p.Now = process.Usage{CPU: s.cpu.adjust(cpu - min(cpu, p.TotalCPU)), Disk: io - min(io, p.TotalIO)}
	p.TotalCPU, p.TotalIO = cpu, io
	p.PendCPU += p.Now.CPU
	p.PendDisk += p.Now.Disk
	return p, isNew, before
}

// introduce finds out what new processes are and whom they belong to.
func (s *Sampler) introduce(fresh []*process.Proc) {
	for _, p := range fresh {
		s.details.read(p)
	}
	for _, p := range fresh {
		// A parent that is younger than its child is a stranger with a reused PID.
		if parent := s.procs[p.PPID]; parent != nil && parent != p && parent.StartKey <= p.StartKey {
			p.Parent = parent
		}
	}
	process.ClassifyAll(fresh, false)
}

func (s *Sampler) addNetwork() {
	for pid, n := range s.perApp {
		if p := s.procs[pid]; p != nil {
			p.Now.Net = n
			p.PendNet += n
		}
	}
	s.perApp = nil
}

type memoryStatusEx struct {
	size, load                          uint32
	total, available                    uint64 // bytes
	commitLimit, commitAvailable        uint64
	virtual, virtualAvailable, extended uint64
}

func (m *memoryStatusEx) read() {
	m.size = uint32(unsafe.Sizeof(*m))
	memoryStatus.Call(uintptr(unsafe.Pointer(m)))
}

// Machine is what is known about the present only. It is not in the history.
type Machine struct {
	MHz       int       `json:"mhz"`
	Processes int       `json:"procs"`
	Threads   int       `json:"threads"`
	Handles   int       `json:"handles"`
	Up        int64     `json:"up"` // seconds
	Available int64     `json:"avail"`
	Commit    int64     `json:"commit"` // MB, like the ones around it
	CommitMax int64     `json:"commitMax"`
	Disks     []Disk    `json:"disks"`
	Adapters  []Adapter `json:"nics"`
}

// Machine describes the PC as of the last sample.
func (s *Sampler) Machine() Machine {
	const mb = 1 << 20
	up, _, _ := tickCount.Call()
	return Machine{
		MHz: s.cpu.clock(), Processes: s.count.processes, Threads: s.count.threads, Handles: s.count.handles, Up: int64(up / 1000),
		Available: int64(s.memory.available / mb), CommitMax: int64(s.memory.commitLimit / mb),
		Commit: int64((s.memory.commitLimit - s.memory.commitAvailable) / mb),
		Disks:  s.disks.present(), Adapters: s.net.list(),
	}
}

// Threads returns the load of every logical processor over the last sample in
// percent, or nil. It is only measured between calls of WatchThreads.
func (s *Sampler) Threads() []int { return s.cpu.threads() }

// WatchThreads starts or ends measuring each logical processor.
func (s *Sampler) WatchThreads(on bool) { s.cpu.watchThreads(on) }

// DiskBusy is the share of time the busiest disk worked in the last sample.
func (s *Sampler) DiskBusy() float64 { return s.disks.busy }

// CPUFactor turns plain CPU time into the figure Task Manager shows.
func (s *Sampler) CPUFactor() float64 { return s.cpu.factor }

// All yields the processes in the form the history takes them.
func (s *Sampler) All(yield func(*history.Tracked) bool) {
	for p := range maps.Values(s.procs) {
		if !yield(&p.Tracked) {
			return
		}
	}
}
