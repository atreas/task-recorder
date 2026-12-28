//go:build windows

package recorder

import (
	"slices"

	"github.com/atreas/task-recorder/internal/history"
	"github.com/atreas/task-recorder/internal/process"
)

// balance makes the table add up. Windows measures the whole PC, Linux the
// virtual machine of WSL, and both list their processes. The three never agree
// exactly: they use different clocks, and count different things. Here is how
// they are brought together:
//
//   - Windows is right about the whole PC. Nothing in the table is ever more.
//   - Each side has an account. What its processes do not explain becomes a row
//     of its own, and if they claim more than the side used, all of them are
//     scaled down.
//   - The GPU is different; see settleGPU.
//
// For that it always needs all processes, whichever of them get a row. Then an
// app shows the same numbers as the list of its processes.
type balance struct {
	a        *history.Aggregate
	length   []float64 // ms of data from Windows, by step
	vm       figures   // the virtual machine as Windows sees it
	wsl, win account
	cached   values // memory that the virtual machine holds without using it
	traced   bool   // whether network traffic is known for any Windows app

	cache, blind, gpu *row // all are part of WSL
}

// account is what one side used.
type account struct {
	used    figures // measured
	claimed figures // by all rows together
	rows    []*row
	rest    *row // one of them, for what no other explains
}

// madeUp is how the keys of rows start that do not stand for processes.
const madeUp = "x|"

// restKey is the key for all processes of a source that get no row of their own.
func restKey(source string) string { return "x|rest" + keySeparator + source }

func newBalance(a *history.Aggregate, m mode) *balance {
	n := a.N
	b := &balance{a: a, length: a.Length[history.Windows], vm: newFigures(n), cached: make(values, n)}
	if b.length == nil {
		b.length = make([]float64, n)
	}
	extra := func(key, name, side, about, note string) *row {
		return &row{Key: madeUp + key, identity: &identity{Name: name, About: about, Side: side, Note: note}, Values: newFigures(n)}
	}
	wsl := extra("wslrest", "Linux kernel and short commands", sideWSL, "WSL",
		"Work inside WSL that no single process accounts for: swapping, disk and network handling, shared memory, and commands that start and finish between two samples.")
	b.cache = extra("wslcache", "WSL cache and unused memory", sideWSL, "WSL",
		"Memory the WSL virtual machine holds but its programs are not using: cached files, and memory freed by programs that ended. Programs inside WSL can use it at once, but Windows does not get it back.")
	b.blind = extra("wslblind", "WSL, no details", sideWSL, "WSL",
		"WSL was running but nothing inside it was reporting at this moment. It may have been starting, stopping, or too overloaded to answer.")
	b.gpu = extra("wslgpu", "GPU work in WSL", sideWSL, "WSL",
		"All that programs in WSL do with the GPU. Windows lists each of them, but not by name.")
	win := extra("winrest", "Windows kernel and shared memory", sideWindows, "Windows",
		"Drivers, the Windows file cache, memory that several programs share, and programs that start and finish between two samples.")
	if m == byProcess { // only the largest have a row of their own
		wsl.Name = "Smaller processes and Linux kernel"
		wsl.Note = "All WSL processes too small for a row of their own. " + wsl.Note
		win.Name = "Smaller processes and Windows kernel"
		win.Note = "All Windows processes too small for a row of their own. " + win.Note
	}
	b.wsl = account{used: newFigures(n), claimed: newFigures(n), rows: []*row{wsl}, rest: wsl}
	b.win = account{used: newFigures(n), claimed: newFigures(n), rows: []*row{win}, rest: win}
	return b
}

// fill takes in all groups. describe completes the row of one.
func (b *balance) fill(describe func(*row, *history.Group)) {
	for _, g := range b.a.Groups {
		x := newRow(b.a, g)
		if g.Def.Owner == process.OwnerVM { // there are several if WSL was restarted
			b.vm.add(&x.Values)
			continue
		}
		if g.Key == restKey(g.Source) {
			b.side(x).rest.Values.add(&x.Values)
		} else {
			describe(x, g)
			b.side(x).rows = append(b.side(x).rows, x)
		}
		b.claim(x)
	}
}

func (b *balance) side(x *row) *account {
	if x.Side == sideWSL {
		return &b.wsl
	}
	return &b.win
}

func (b *balance) claim(x *row) {
	b.side(x).claimed.add(&x.Values)
	b.traced = b.traced || x.Side == sideWindows && x.Values[history.Net] != nil
}

// settle closes the accounts and returns all rows that are worth showing.
func (b *balance) settle() []*row {
	for i, ms := range b.length {
		if ms == 0 {
			continue
		}
		for m := range history.Metric(len(vmTotals)) {
			b.settleStep(m, i)
		}
		b.settleGPU(i)
	}
	if !b.traced {
		b.win.rest.Note += " All Windows network traffic is here too, because Windows only reveals it per program to an administrator."
	}
	rows := slices.Concat(b.wsl.rows, b.win.rows, []*row{b.cache, b.blind, b.gpu})
	rows = slices.DeleteFunc(rows, func(x *row) bool { return !x.Values.noticeable() })
	slices.SortFunc(rows, byKey)
	return rows
}

// The totals of the virtual machine that match the metrics. It does not know
// about the GPU.
var vmTotals = [...]int{history.VMCPU, history.VMMem, history.VMDisk, history.VMNet}

func (b *balance) settleStep(m history.Metric, i int) {
	a := b.a
	total := convert(m, a.Win[m][i], b.length[i], a.Threads)
	host := min(total, b.vm[m][i])
	guest := min(total, convert(m, a.VM[vmTotals[m]][i], a.VMLength[i], a.Threads))
	reporting, rest := a.VMLength[i] > 0, b.wsl.rest
	if !reporting {
		rest = b.blind
	}

	used := host // by WSL
	switch {
	case !reporting, m == history.CPU && host > 0: // the clock of the total is the better one
	case m == history.Mem && host > 0:
		used = min(host, guest)
		b.cached[i] = host - used
		b.cache.Values[m][i] = host - used
	default: // Windows does not see it, or not whose it is
		used = guest
	}
	left := total - used
	if m == history.Mem {
		left -= b.cached[i]
	}
	b.wsl.settle(m, i, used, rest)
	b.win.settle(m, i, left, b.win.rest)
}

// settleGPU does the same for the GPU. Its engines work side by side: one
// program can keep the 3D engine busy, and another one the video decoder. The
// GPU is as busy as its busiest engine, so together its users can have more
// than that, and nobody is scaled down.
func (b *balance) settleGPU(i int) {
	const m = history.GPU
	total := convert(m, b.a.Win[m][i], b.a.GPULength[i], 0)
	wsl := min(total, b.vm[m][i])
	b.wsl.used[m][i], b.win.used[m][i], b.gpu.Values[m][i] = wsl, total-wsl, wsl
	b.win.rest.Values[m][i] += max(0, total-wsl-b.win.claimed[m][i])
	for _, x := range b.win.rows {
		if v := x.Values[m]; v != nil {
			v[i] = min(v[i], total)
		}
	}
}

// settle sets what the side used in a step. What the rows do not explain is
// added to rest.
func (c *account) settle(m history.Metric, step int, used float64, rest *row) {
	c.used[m][step] = used
	claimed := c.claimed[m][step]
	if claimed <= used {
		rest.Values[m][step] += used - claimed
		return
	}
	for _, x := range c.rows {
		if v := x.Values[m]; v != nil {
			v[step] *= used / claimed
		}
	}
}
