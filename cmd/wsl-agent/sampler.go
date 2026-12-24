//go:build linux

package main

import (
	"bufio"
	"bytes"
	"cmp"
	"os"
	"slices"
	"strconv"
	"syscall"
	"time"

	"github.com/atreas/task-recorder/internal/agentproto"
	"github.com/atreas/task-recorder/internal/gitrepo"
)

const (
	usPerClockTick = uint64(agentproto.ClockTick / time.Microsecond)
	recheckEvery   = 15 // ticks until idle processes are looked at closely again
	describeAgain  = 3  // ticks after which a process has settled into what it is
)

var pageKB = uint64(os.Getpagesize() / 1024)

// proc is a process and what it used that has not been reported.
type proc struct {
	pid, ppid int
	parent    *proc  // nil if it is outside of this distro
	start     uint64 // clock ticks since boot; with the PID it is unique
	comm      string
	session   string
	statFD    int  // /proc/<pid>/stat, or -1
	zombie    bool // it has ended, but its parent has not reaped it yet
	ended     bool // it is gone

	cpu, childCPU uint64 // clock ticks: its own, and of the children it has reaped
	disk          uint64 // bytes, reaped children included
	childFaults   uint64 // grows whenever a child is reaped
	mem, swap     uint64 // KB
	ledgers       [ledgerKinds]ledger
	age           int  // ticks
	fresh         bool // it has not been reported yet
	active        bool // it ran since the last tick, or reaped a child
	reaped        bool

	pending           agentproto.Usage
	sentMem, sentSwap uint64
	ownsSockets       bool
}

// sampler reads the processes of this distro.
type sampler struct {
	reader
	out      *bufio.Writer
	root     string // where /proc is
	tick     uint32
	running  []*proc       // the oldest first, so parents come before their children
	procs    map[int]*proc // the same by PID
	repos    *gitrepo.Finder
	sockets  sockets
	oomKills uint64
	onLook   func() // tests let time pass here
}

func newSampler(out *bufio.Writer) *sampler {
	s := &sampler{reader: reader{make([]byte, 256<<10)}, out: out, root: "/proc", procs: map[int]*proc{}, sockets: newSockets(), oomKills: unknown, onLook: func() {}}
	s.repos = gitrepo.NewFinder(func(folder string) bool { return isLocalFolder(s.file(s.root+"/self/mountinfo"), folder) })
	return s
}

const unknown = ^uint64(0)

// The fields of /proc/<pid>/stat that are used, counted from the one after
// the name.
const (
	statState       = 0
	statParent      = 1
	statChildFaults = 8
	statUser        = 11
	statSystem      = 12
	statChildUser   = 13
	statChildSystem = 14
	statStart       = 19
	statFields      = 20
)

// splitStat takes /proc/<pid>/stat apart. The name can hold anything, so its
// end is the last parenthesis.
func splitStat(b []byte) (comm []byte, f [statFields][]byte, ok bool) {
	open, end := bytes.IndexByte(b, '('), bytes.LastIndexByte(b, ')')
	if open < 0 || end < open || end+2 >= len(b) {
		return nil, f, false
	}
	comm, rest := b[open+1:end], b[end+2:]
	for i := range f {
		if f[i], rest, _ = bytes.Cut(rest, []byte{' '}); len(f[i]) == 0 {
			return nil, f, false
		}
	}
	return comm, f, true
}

// sample looks at every process once, parents before their children.
func (s *sampler) sample() {
	s.tick++
	for _, p := range s.running {
		if !s.look(p) {
			p.ended = true
			agentproto.Write(s.out, agentproto.Gone{PID: p.pid})
		}
	}
	var fresh []int
	for pid := range processes(s.root) {
		if p := s.procs[pid]; p == nil || p.ended {
			fresh = append(fresh, pid)
		}
	}
	slices.Sort(fresh)
	for _, pid := range fresh {
		if p := (&proc{pid: pid, statFD: -1, fresh: true}); s.look(p) {
			s.running = append(s.running, p)
			s.procs[pid] = p
		}
	}
	if len(fresh) > 0 {
		slices.SortStableFunc(s.running, func(a, b *proc) int { return cmp.Compare(a.start, b.start) })
	}
	s.bury()
	s.settle()
}

// processes yields the PIDs in a proc file system, or the threads in a folder
// called task.
func processes(root string) func(yield func(pid int) bool) {
	return func(yield func(int) bool) {
		dir, err := os.Open(root)
		if err != nil {
			return
		}
		names, _ := dir.Readdirnames(-1)
		dir.Close()
		for _, name := range names {
			if pid, err := strconv.Atoi(name); err == nil && !yield(pid) {
				return
			}
		}
	}
}

// stat returns the stat file of a process. If it is open, it belongs to this
// process for good, even after the PID has been reused.
func (s *sampler) stat(p *proc, dir string) []byte {
	if p.statFD >= 0 {
		return s.again(p.statFD)
	}
	return s.file(dir + "/stat")
}

// look takes in the state of a process. It returns false if that is gone.
func (s *sampler) look(p *proc) bool {
	s.onLook()
	dir := s.root + "/" + strconv.Itoa(p.pid)
	comm, f, ok := splitStat(s.stat(p, dir))
	start, isNew := number(f[statStart]), p.age == 0
	if !ok || !isNew && start != p.start {
		return false
	}
	cpu := number(f[statUser]) + number(f[statSystem])
	childCPU := number(f[statChildUser]) + number(f[statChildSystem])
	childFaults := number(f[statChildFaults])
	if isNew {
		p.start = start
		if s.tick == 1 { // what came before the agent does not count
			p.cpu, p.childCPU, p.childFaults = cpu, childCPU, childFaults
		}
	}
	if ppid := int(number(f[statParent])); p.parent == nil || ppid != p.ppid {
		p.ppid, p.parent = ppid, s.procs[ppid]
	}
	renamed := p.comm != string(comm)
	if renamed {
		p.comm = string(comm)
	}
	p.zombie = f[statState][0] == 'Z'
	p.age++
	p.reaped = childFaults != p.childFaults
	p.active = isNew || p.reaped || cpu != p.cpu
	p.pending.CPU += (cpu - min(cpu, p.cpu)) * usPerClockTick
	p.ledgers[cpuTime].received += childCPU - min(childCPU, p.childCPU)
	p.cpu, p.childCPU, p.childFaults = cpu, childCPU, childFaults

	// From here on s.buf is reused, and comm and f are no longer valid.
	if p.statFD < 0 && p.age == 2 { // most processes do not live that long
		if fd, err := syscall.Open(dir+"/stat", syscall.O_RDONLY|syscall.O_CLOEXEC, 0); err == nil {
			p.statFD = fd
		}
	}
	due := (s.tick+uint32(p.pid))%recheckEvery == 0
	switch {
	case p.zombie:
		p.mem, p.swap = 0, 0
	case isNew || due:
		status := s.file(dir + "/status")
		p.mem, p.swap = value(status, "\nRssAnon"), value(status, "\nVmSwap")
	case p.active:
		if m := bytes.Fields(s.file(dir + "/statm")); len(m) > 2 {
			resident, shared := number(m[1]), number(m[2])
			p.mem = (resident - min(shared, resident)) * pageKB
		}
	}
	if p.active || due {
		s.readIO(p, dir)
	}
	if isNew || !p.zombie && (renamed || p.age == describeAgain) {
		s.describe(p, dir)
	}
	return true
}

// readIO takes in how much a process has read and written. Linux does not tell
// what of it came from children, only that some did.
func (s *sampler) readIO(p *proc, dir string) {
	b := s.file(dir + "/io")
	if b == nil {
		return
	}
	total := value(b, "\nread_bytes") + value(b, "\nwrite_bytes")
	switch more := total - min(total, p.disk); {
	case p.age == 1 && s.tick == 1: // it came before the agent
	case p.reaped:
		p.ledgers[diskTraffic].received += more
	default:
		p.pending.Disk += more
	}
	p.disk = total
}

func (s *sampler) forget(p *proc) {
	if p.statFD >= 0 {
		syscall.Close(p.statFD)
	}
	if s.procs[p.pid] == p { // the PID may have a new owner
		delete(s.procs, p.pid)
	}
}

// report writes the processes that changed enough to matter. Smaller amounts
// wait.
func (s *sampler) report() {
	for _, p := range s.running {
		u := &p.pending
		if !p.fresh && u.CPU < usPerClockTick && u.Disk < 16<<10 && u.Net < 4<<10 &&
			!moved(p.mem, p.sentMem, 512) && !moved(p.swap, p.sentSwap, 1024) {
			continue
		}
		u.PID, u.Mem, u.Swap = p.pid, p.mem, p.swap
		agentproto.Write(s.out, u)
		p.sentMem, p.sentSwap, p.fresh = p.mem, p.swap, false
		*u = agentproto.Usage{}
	}
}

// moved says whether a level changed by at least this many KB and 2 %.
func moved(now, sent, atLeast uint64) bool {
	d := max(now, sent) - min(now, sent)
	return d >= atLeast && d*50 >= sent
}
