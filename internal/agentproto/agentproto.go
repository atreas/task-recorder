// Package agentproto is the text protocol between the recorder and its agent
// inside WSL. The agent writes one frame per tick to its standard output: a
// line for everything that changed, closed by a Frame. Commands go the other
// way. Lines are tab separated and start with a letter that says what they are.
package agentproto

import (
	"fmt"
	"io"
	"strconv"
	"strings"
)

// Process introduces a process, or describes it again after it has changed.
type Process struct {
	PID, PPID int
	Start     uint64 // clock ticks since boot
	Born      int64  // Unix time in ms, by the clock of the VM
	Name      string
	Cwd       string
	GitRoot   string
	Exe       string
	Session   string
	Container string
	Cmd       string
}

// Usage is what a process used since it was last mentioned, and its memory now.
type Usage struct {
	PID       int
	CPU       uint64 // µs
	Mem, Swap uint64 // KB
	Disk, Net uint64 // bytes
}

// Gone says that a process has ended.
type Gone struct{ PID int }

// VM holds the counters of the whole virtual machine. CPU, SwapIO, Disk, Net
// and OOMKills only ever grow.
type VM struct {
	CPU                 uint64 // µs
	MemTotal, MemUsed   uint64 // KB
	SwapTotal, SwapUsed uint64 // KB
	SwapIO, Disk, Net   uint64 // bytes
	Threads, OOMKills   uint64
}

// OOM is a process that Linux stopped because memory ran out.
type OOM struct {
	Name string
	Mem  uint64 // KB
}

// Title names a Claude Code session.
type Title struct{ Session, Text string }

// Guarded says how many processes the memory guard stopped.
type Guarded struct{ Count int }

// Stopped is the answer to Stop.
type Stopped struct {
	PID    int
	Result string
}

// Frame closes a tick.
type Frame struct {
	Time   int64 // Unix time in ms, by the clock of the VM
	Others int   // processes besides WSL's own and the agent
}

// Write sends one of the messages above. Texts must not contain tabs or line
// breaks. Errors stay in w, as with bufio.Writer.
func Write(w io.Writer, message any) {
	switch m := message.(type) {
	case *Process:
		fmt.Fprintf(w, "N\t%d\t%d\t%d\t%d\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n", m.PID, m.Start, m.Born, m.PPID, m.Name, m.Cwd, m.GitRoot, m.Exe, m.Session, m.Container, m.Cmd)
	case *Usage:
		fmt.Fprintf(w, "P\t%d\t%d\t%d\t%d\t%d\t%d\n", m.PID, m.CPU, m.Mem, m.Swap, m.Disk, m.Net)
	case *VM:
		fmt.Fprintf(w, "V\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\n", m.CPU, m.MemTotal, m.MemUsed, m.SwapTotal, m.SwapUsed, m.SwapIO, m.Disk, m.Net, m.Threads, m.OOMKills)
	case Gone:
		fmt.Fprintf(w, "X\t%d\n", m.PID)
	case OOM:
		fmt.Fprintf(w, "O\t%s\t%d\n", m.Name, m.Mem)
	case Title:
		fmt.Fprintf(w, "S\t%s\t%s\n", m.Session, m.Text)
	case Guarded:
		fmt.Fprintf(w, "G\t%d\n", m.Count)
	case Stopped:
		fmt.Fprintf(w, "K\t%d\t%s\n", m.PID, m.Result)
	case Frame:
		fmt.Fprintf(w, "T\t%d\t%d\n", m.Time, m.Others)
	default:
		panic(fmt.Sprintf("agentproto: cannot write %T", message))
	}
}

// Parse reads one line. It returns nil for anything it does not understand.
func Parse(line string) any {
	f := fields(strings.Split(strings.TrimRight(line, "\r\n"), "\t"))
	switch kind, n := f[0], len(f); {
	case kind == "N" && n == 12:
		return &Process{PID: int(f.uint(1)), Start: f.uint(2), Born: int64(f.uint(3)), PPID: int(f.uint(4)),
			Name: f[5], Cwd: f[6], GitRoot: f[7], Exe: f[8], Session: f[9], Container: f[10], Cmd: f[11]}
	case kind == "P" && n == 7:
		return &Usage{PID: int(f.uint(1)), CPU: f.uint(2), Mem: f.uint(3), Swap: f.uint(4), Disk: f.uint(5), Net: f.uint(6)}
	case kind == "V" && n == 11:
		return &VM{CPU: f.uint(1), MemTotal: f.uint(2), MemUsed: f.uint(3), SwapTotal: f.uint(4), SwapUsed: f.uint(5),
			SwapIO: f.uint(6), Disk: f.uint(7), Net: f.uint(8), Threads: f.uint(9), OOMKills: f.uint(10)}
	case kind == "X" && n == 2:
		return Gone{PID: int(f.uint(1))}
	case kind == "O" && n == 3:
		return OOM{Name: f[1], Mem: f.uint(2)}
	case kind == "S" && n == 3:
		return Title{Session: f[1], Text: f[2]}
	case kind == "G" && n == 2:
		return Guarded{Count: int(f.uint(1))}
	case kind == "K" && n == 3:
		return Stopped{PID: int(f.uint(1)), Result: f[2]}
	case kind == "T" && n == 3:
		return Frame{Time: int64(f.uint(1)), Others: int(f.uint(2))}
	}
	return nil
}

type fields []string

func (f fields) uint(i int) uint64 {
	v, _ := strconv.ParseUint(f[i], 10, 64)
	return v
}

// The commands that the agent takes, as lines of space separated words.
const (
	CmdEvery = "every" // ms between ticks
	CmdGuard = "guard" // KB of free memory below which browsers are stopped; 0 is never
	CmdStop  = "stop"  // PID and start time
)

// Every sets the time between ticks.
func Every(ms int64) string { return fmt.Sprintf("%s %d\n", CmdEvery, ms) }

// Guard sets the limit of the memory guard.
func Guard(kb int64) string { return fmt.Sprintf("%s %d\n", CmdGuard, kb) }

// Stop asks for the end of the process with this PID that started at start.
func Stop(pid uint32, start uint64) string { return fmt.Sprintf("%s %d %d\n", CmdStop, pid, start) }
