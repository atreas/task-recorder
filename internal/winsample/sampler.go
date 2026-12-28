//go:build windows

// Package winsample measures Windows: every process, and the processor,
// memory, disks, network adapters and GPU as a whole. It needs no administrator
// rights.
package winsample

import (
	"syscall"
	"time"
	"unsafe"

	"github.com/atreas/task-recorder/internal/history"
	"github.com/atreas/task-recorder/internal/process"
	"github.com/atreas/task-recorder/internal/winapi"
)

var (
	ntdll         = syscall.NewLazyDLL("ntdll.dll")
	querySystem   = ntdll.NewProc("NtQuerySystemInformation")
	memoryStatus  = winapi.Kernel32.NewProc("GlobalMemoryStatusEx")
	tickCount     = winapi.Kernel32.NewProc("GetTickCount64")
	deviceControl = winapi.Kernel32.NewProc("DeviceIoControl")
	unbiasedTime  = syscall.NewLazyDLL("kernelbase.dll").NewProc("QueryUnbiasedInterruptTimePrecise")
)

// Classes of NtQuerySystemInformation.
const (
	systemProcesses   = 5
	systemProcessPath = 88
)

// Sampler reads Windows. It is not safe for use by several goroutines.
type Sampler struct {
	threads int // of the processor
	buf     []byte
	procs   map[uint32]*process.Proc
	tick    uint32
	at      uint64 // the time of the last sample; see awake
	count   counts
	memory  memoryStatusEx
	cpu     cpuMeter
	disks   disks
	net     adapters
	gpu     gpuMeter
	details details
	perApp  map[uint32]uint64 // network bytes by PID, from the trace
}

// counts are sums over all processes.
type counts struct{ processes, threads, handles int }

// Sample is what Windows did since the sample before.
type Sample struct {
	Length int64    // ms, without the time that the PC slept; 0 for the first one, which only sets the baseline
	Totals []uint64 // in the order of history.WinCPU and so on
	GPU    history.GPULoad
	// µs of it that virtual machines used, which usually means WSL. Windows
	// does not say which process they are.
	OtherGPU uint64
	Threads  []int           // the load of each logical processor in percent, or nil if it is not known
	Fresh    []*process.Proc // processes that are new, or were there from the beginning
	Gone     []*process.Proc // and that have ended
}

// New prepares a sampler.
func New() *Sampler {
	s := &Sampler{threads: processorThreads(), buf: make([]byte, 2<<20), procs: map[uint32]*process.Proc{},
		cpu: newCPUMeter(), net: adapters{row: make([]uint64, rowSize/8)}, gpu: newGPUMeter(), details: newDetails()}
	s.memory.read()
	return s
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

// awake is how long the PC has been running, without the time that it slept,
// in 100 ns.
func awake() (t uint64) {
	unbiasedTime.Call(uintptr(unsafe.Pointer(&t)))
	return t
}

// since returns the ms since the last sample, at least 1, or 0 if this is the
// first one.
func (s *Sampler) since(now uint64) int64 {
	if s.at == 0 {
		return 0
	}
	return max(1, int64((now-s.at+hundredNs*500)/(hundredNs*1000)))
}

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

// Sample measures everything once. It returns nil if Windows did not answer;
// then the next sample covers this time too. The clock on the wall does not
// matter here.
func (s *Sampler) Sample(time.Time) *Sample {
	now := awake()
	if !s.listProcesses() {
		return nil
	}
	x := &Sample{Length: s.since(now)}
	s.at = now
	s.tick++
	used, loads := s.cpu.sample() // first, because it finds the factor for the processes
	x.Threads = loads
	s.takeAll(x)
	s.introduce(x.Fresh)
	s.addNetwork()
	x.GPU, x.OtherGPU = s.gpu.sample(x.Length, s.procs)
	s.memory.read()
	moved, busy := s.disks.sample(x.Length)
	x.Totals = []uint64{
		history.WinCPU:      uint64(used * float64(x.Length) * 1000 * float64(s.threads)),
		history.WinMem:      (s.memory.total - s.memory.available) / 1024,
		history.WinDisk:     moved,
		history.WinNet:      s.net.sample(x.Length),
		history.WinMemTotal: s.memory.total / 1024,
		history.WinThreads:  uint64(s.threads),
		history.WinDiskBusy: uint64(busy*10_000 + 0.5),
	}
	return x
}

// takeAll goes through the list of processes.
func (s *Sampler) takeAll(result *Sample) {
	s.count = counts{}
	for offset := 0; ; {
		x := (*systemProcess)(unsafe.Pointer(&s.buf[offset]))
		if x.pid != 0 { // the idle process is not one
			p, isNew, before := s.take(x)
			if before != nil {
				result.Gone = append(result.Gone, before)
			}
			if isNew {
				result.Fresh = append(result.Fresh, p)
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
			result.Gone = append(result.Gone, p)
			delete(s.procs, pid)
		}
	}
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

// introduce finds out what new processes are and what started them.
func (s *Sampler) introduce(fresh []*process.Proc) {
	for _, p := range fresh {
		s.details.read(p)
		// A parent that is younger than its child is a stranger with a reused PID.
		if parent := s.procs[p.PPID]; parent != nil && parent != p && parent.StartKey <= p.StartKey {
			p.Parent = parent
		}
	}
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
	MHz         int       `json:"mhz"`
	Processes   int       `json:"processes"`
	Threads     int       `json:"threads"`
	Handles     int       `json:"handles"`
	Up          int64     `json:"up"` // seconds
	Installed   int64     `json:"-"`  // MB of memory, like the next ones; the history has it too
	Available   int64     `json:"available"`
	Committed   int64     `json:"committed"`
	CommitLimit int64     `json:"commitLimit"`
	Disks       []Disk    `json:"disks"`
	Adapters    []Adapter `json:"adapters"`
	GPUs        []GPU     `json:"gpus"`
}

// Machine describes the PC as of the last sample.
func (s *Sampler) Machine() Machine {
	const mb = 1 << 20
	up, _, _ := tickCount.Call()
	return Machine{
		MHz: s.cpu.clock(), Processes: s.count.processes, Threads: s.count.threads, Handles: s.count.handles, Up: int64(up / 1000),
		Installed: int64(s.memory.total / mb), Available: int64(s.memory.available / mb), CommitLimit: int64(s.memory.commitLimit / mb),
		Committed: int64((s.memory.commitLimit - s.memory.commitAvailable) / mb),
		Disks:     s.disks.list(), Adapters: s.net.list(), GPUs: s.gpu.list(),
	}
}

// CPUFactor turns plain CPU time into the figure Task Manager shows.
func (s *Sampler) CPUFactor() float64 { return s.cpu.factor }
