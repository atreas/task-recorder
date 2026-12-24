//go:build linux

package main

import (
	"bufio"
	"bytes"
	"cmp"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"
	"syscall"

	"github.com/atreas/task-recorder/internal/agentproto"
)

const (
	usPerClockTick = 10_000 // USER_HZ is 100 on every Linux ABI
	recheckEvery   = 15     // ticks until idle processes are looked at closely again
	describeAgain  = 3      // ticks after which a process has settled into what it is
)

var pageKB = uint64(os.Getpagesize() / 1024)

// proc is a running process and what it used that has not been reported.
type proc struct {
	pid, ppid int
	start     uint64 // clock ticks since boot; with the PID it is unique
	comm      string
	session   string
	statFD    int // /proc/<pid>/stat, or -1

	cpu, childCPU  uint64 // clock ticks: its own, and of the children it has reaped
	disk           uint64 // bytes, reaped children included
	childFaults    uint64 // changes whenever a child is reaped
	mem, swap      uint64 // KB
	ledger         ledger
	ioKnown, fresh bool
	age            int
	seen           uint32
	active         bool // it ran since the last tick

	pending           agentproto.Usage
	sentMem, sentSwap uint64
	diskNew, diskOwed uint64
	diskOwedSince     uint32
	ownsSockets       bool
}

// sampler reads the processes of this distro.
type sampler struct {
	reader
	out      *bufio.Writer
	tick     uint32
	procs    map[int]*proc
	bootTime int64 // Unix time in s
	git      map[string]string
	titles   titles
	sockets  sockets
	oomKills uint64
}

func newSampler(out *bufio.Writer) *sampler {
	s := &sampler{reader: reader{make([]byte, 256<<10)}, out: out, procs: map[int]*proc{}, git: map[string]string{},
		titles: titles{}, sockets: newSockets(), oomKills: ^uint64(0)}
	s.bootTime = int64(value(s.file("/proc/stat"), "\nbtime"))
	return s
}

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
	statResident    = 21
	statFields      = 22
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
		var more bool
		if f[i], rest, more = bytes.Cut(rest, []byte{' '}); !more && i < len(f)-1 {
			return nil, f, false
		}
	}
	return comm, f, true
}

// sample reads every process once. It returns how many there are besides
// WSL's own and this one.
func (s *sampler) sample() (others int) {
	s.tick++
	dir, err := os.Open("/proc")
	if err != nil {
		return 0
	}
	names, _ := dir.Readdirnames(-1)
	dir.Close()
	self := os.Getpid()
	for _, name := range names {
		pid, err := strconv.Atoi(name)
		if err != nil {
			continue
		}
		if p := s.look(pid, "/proc/"+name); p != nil && pid != self && !p.belongsToWSL() {
			others++
		}
	}
	s.bury()
	for _, p := range s.procs {
		p.pending.CPU += p.ledger.settle() * usPerClockTick
		p.settleDisk(s.tick)
	}
	return others
}

func (p *proc) belongsToWSL() bool {
	return p.pid == 1 || p.comm == "init" || p.comm == "sh" || p.comm == "SessionLeader" ||
		strings.HasPrefix(p.comm, "init(") || strings.HasPrefix(p.comm, "Relay(")
}

// stat returns the stat file of a process, from the open file if there is one.
func (s *sampler) stat(pid int, dir string) []byte {
	if p := s.procs[pid]; p != nil && p.statFD >= 0 {
		if b := s.again(p.statFD); len(b) > 0 {
			return b
		}
	}
	return s.file(dir + "/stat") // new, or the PID has a new owner
}

// look takes in the state of one process.
func (s *sampler) look(pid int, dir string) *proc {
	comm, f, ok := splitStat(s.stat(pid, dir))
	if !ok || f[statState][0] == 'Z' {
		return nil
	}
	cpu := number(f[statUser]) + number(f[statSystem])
	childCPU := number(f[statChildUser]) + number(f[statChildSystem])
	childFaults := number(f[statChildFaults])
	start := number(f[statStart])
	ppid := int(number(f[statParent]))
	p := s.procs[pid]
	if p != nil && p.start != start {
		s.remove(p)
		p = nil
	}
	isNew, renamed := p == nil, false
	if isNew {
		p = &proc{pid: pid, start: start, fresh: true, statFD: -1}
		if s.tick == 1 { // what came before the agent does not count
			p.cpu, p.childCPU = cpu, childCPU
		}
		s.procs[pid] = p
	}
	if renamed = p.comm != string(comm); renamed {
		p.comm = string(comm)
	}
	p.ppid, p.seen = ppid, s.tick
	p.age++
	p.active = isNew || cpu != p.cpu || childFaults != p.childFaults
	if cpu > p.cpu {
		p.pending.CPU += (cpu - p.cpu) * usPerClockTick
	}
	if childCPU > p.childCPU {
		p.ledger.reaped += childCPU - p.childCPU
	}
	p.cpu, p.childCPU, p.childFaults = cpu, childCPU, childFaults

	// From here on s.buf is reused, and comm and f are no longer valid.
	if p.statFD < 0 && p.age == 2 { // most processes do not live that long
		if fd, err := syscall.Open(dir+"/stat", syscall.O_RDONLY|syscall.O_CLOEXEC, 0); err == nil {
			p.statFD = fd
		}
	}
	due := (s.tick+uint32(pid))%recheckEvery == 0
	if isNew || due {
		status := s.file(dir + "/status")
		p.mem, p.swap = value(status, "RssAnon"), value(status, "VmSwap")
	} else if p.active {
		if m := bytes.Fields(s.file(dir + "/statm")); len(m) > 2 {
			resident, shared := number(m[1]), number(m[2])
			p.mem = (resident - min(shared, resident)) * pageKB
		}
	}
	if p.active || due {
		s.readIO(p, dir)
	}
	if isNew || renamed || p.age == describeAgain {
		s.describe(p, dir)
	}
	return p
}

func (s *sampler) readIO(p *proc, dir string) {
	b := s.file(dir + "/io")
	if b == nil {
		return
	}
	total := value(b, "\nread_bytes") + value(b, "\nwrite_bytes")
	if (p.ioKnown || s.tick > 1) && total > p.disk {
		p.diskNew = total - p.disk
	}
	p.disk, p.ioKnown = total, true
}

// bury removes what has ended, children before parents, so that amounts travel
// all the way up.
func (s *sampler) bury() {
	var ended []*proc
	for _, p := range s.procs {
		if p.seen != s.tick {
			ended = append(ended, p)
		}
	}
	slices.SortFunc(ended, func(a, b *proc) int {
		return cmp.Or(cmp.Compare(b.start, a.start), cmp.Compare(b.pid, a.pid))
	})
	for _, p := range ended {
		s.remove(p)
	}
}

func (s *sampler) remove(p *proc) {
	if parent := s.procs[p.ppid]; parent != nil && parent != p && p.ppid != 1 {
		// What the parent will receive that has been counted already.
		parent.ledger.owed += p.ledger.passOn(p.cpu + p.childCPU)
		if d := p.disk + p.diskOwed; d != 0 {
			parent.diskOwed += d
			parent.diskOwedSince = s.tick
		}
	}
	if !p.fresh {
		agentproto.Write(s.out, agentproto.Gone{PID: p.pid})
	}
	if p.statFD >= 0 {
		syscall.Close(p.statFD)
	}
	delete(s.procs, p.pid)
}

// report writes the processes that changed enough to matter. Smaller amounts
// wait.
func (s *sampler) report() {
	for _, pid := range slices.Sorted(maps.Keys(s.procs)) {
		p := s.procs[pid]
		u := &p.pending
		if !p.fresh && u.CPU < usPerClockTick && u.Disk < 16<<10 && u.Net < 4<<10 &&
			!moved(p.mem, p.sentMem, 512) && !moved(p.swap, p.sentSwap, 1024) {
			continue
		}
		u.PID, u.Mem, u.Swap = pid, p.mem, p.swap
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
