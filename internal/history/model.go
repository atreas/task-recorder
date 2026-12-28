// Package history stores what every process used, tick by tick, in compact
// self-contained files, and adds the ticks up again for any range of time.
//
// History is kept per source: Windows itself, or a WSL distro by its name.
// docs/history-format.md describes the files.
package history

// Windows is the name of the source that covers Windows itself. The names of
// distros cannot have an @, so none can be mistaken for it.
const Windows = "@win"

// Def is what is remembered about a process.
type Def struct {
	PID, PPID uint32
	Start     int64  // Unix time in ms
	StartID   uint64 // inside WSL, where Start is an estimate: what tells it from others with the same PID; else 0
	Name      string // image name, or comm on Linux
	Program   string // readable program name
	Cmd, Cwd  string
	Owner     string // stable key of the app, project, session or container it belongs to
	OwnerName string // text for that key, unless it is looked up elsewhere
	Chain     string // the programs that led to it, oldest first
	Exe       string // full path, used to find an icon
}

// Entry is the change of one process in a tick. CPU, Disk, Net and GPU are
// amounts since the previous tick; Mem and Swap are levels.
type Entry struct {
	Index     int    // number of the process within its segment
	CPU       uint64 // µs
	Mem, Swap uint64 // KB
	Disk, Net uint64 // bytes
	GPU       uint64 // µs that its busiest engine worked for the process
}

// Tick is one sample. It holds only the processes that changed.
type Tick struct {
	End     int64 // Unix time in ms
	Length  int64 // ms
	Totals  []uint64
	GPU     GPULoad // only from Windows
	Entries []Entry
	Gone    []int // processes that ended
	Short   []Ran // only in one-minute copies: those that did not run for all of it
}

// GPULoad is what the GPU of the PC did in a tick, WSL included. Its engines
// work side by side, and it is as busy as the busiest one.
type GPULoad struct {
	Known bool
	Used  uint64 // µs
	Peak  uint64 // the highest second, in µs/s; only in one-minute copies
}

// Ran says how much of a tick a process was there for.
type Ran struct {
	Index  int
	Length int64 // ms
}

// Positions in Tick.Totals for Windows: the whole machine, WSL included.
const (
	WinCPU      = iota // µs, summed over all threads
	WinMem             // KB
	WinDisk            // bytes
	WinNet             // bytes
	WinMemTotal        // KB
	WinThreads         // logical processors
	WinDiskBusy        // the busiest disk, in 1/100 %
	numWinTotals

	// A one-minute tick has the highest second of the first four behind these:
	// µs/s, KB, B/s and B/s.
	numPeaks  = WinNet + 1
	winPeaks  = numWinTotals
	numMinute = winPeaks + numPeaks
)

// Positions in Tick.Totals for the distro that reports for the WSL VM. All
// distros share one VM, so only one of them does.
const (
	VMCPU = iota
	VMMem
	VMDisk
	VMNet
	VMMemTotal
	VMThreads
	VMSwap
	VMSwapTotal
	VMSwapIO
	NumVMTotals
)

// The totals that are levels, which are averaged over time. The others are
// amounts, which are added up.
var (
	winLevels = [...]bool{WinMem: true, WinMemTotal: true, WinThreads: true, WinDiskBusy: true}
	vmLevels  = [NumVMTotals]bool{VMMem: true, VMMemTotal: true, VMThreads: true, VMSwap: true, VMSwapTotal: true}
)

// levels returns which totals of a source are levels.
func levels(source string) []bool {
	if source == Windows {
		return winLevels[:]
	}
	return vmLevels[:]
}

// Tracked is a running process together with the amounts that still have to be
// written.
type Tracked struct {
	Def
	Mem, Swap                  uint64 // KB
	PendCPU, PendDisk, PendNet uint64
	PendGPU                    uint64
	Redefine                   bool // Def has changed since it was written
	sentMem, sentSwap          uint64
}

// worthKeeping leaves out the thousands of tiny commands that come and go.
// What they use still counts in the totals.
func (p *Tracked) worthKeeping() bool {
	return p.Mem >= 2<<10 || p.Swap >= 2<<10 || p.PendCPU >= 20_000 || p.PendDisk >= 256<<10 || p.PendNet >= 16<<10 || p.PendGPU >= 20_000
}

// Changed says whether the process did enough since it was last written to be
// part of the next tick. Smaller amounts wait and are never lost.
func (p *Tracked) Changed() bool {
	return p.Redefine || p.PendCPU >= 10_000 || p.PendDisk >= 16<<10 || p.PendNet >= 4<<10 || p.PendGPU >= 10_000 ||
		differs(p.Mem, p.sentMem) || differs(p.Swap, p.sentSwap)
}

// take turns the waiting amounts into an entry.
func (p *Tracked) take(index int) Entry {
	e := Entry{Index: index, CPU: p.PendCPU, Mem: p.Mem, Swap: p.Swap, Disk: p.PendDisk, Net: p.PendNet, GPU: p.PendGPU}
	p.PendCPU, p.PendDisk, p.PendNet, p.PendGPU = 0, 0, 0, 0
	p.sentMem, p.sentSwap = p.Mem, p.Swap
	return e
}

// differs says whether a memory level (KB) moved by at least 512 KB and 2 %.
func differs(now, sent uint64) bool {
	d := max(now, sent) - min(now, sent)
	return d >= 512 && d*50 >= sent || now == 0 && sent != 0
}
