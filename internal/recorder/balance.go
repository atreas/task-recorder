//go:build windows

package recorder

import (
	"slices"

	"github.com/atreas/task-recorder/internal/history"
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
type balance struct {
	a        *history.Aggregate
	length   []float64 // ms of data from Windows, by step
	vm       figures   // the virtual machine as Windows sees it
	wsl, win account
	cached   values // memory that the virtual machine holds without using it
	traced   bool   // whether network traffic is known for any Windows app

	// The rows for what no process explains.
	restWSL, restWin, cache, blind *row
}

// account is what one side used.
type account struct {
	used    figures // measured
	claimed figures // by all rows together
	rows    []*row
}

func newBalance(a *history.Aggregate, m mode) *balance {
	n := a.N
	b := &balance{
		a: a, length: a.Length[history.Windows], vm: newFigures(n), cached: make(values, n),
		wsl: account{used: newFigures(n), claimed: newFigures(n)},
		win: account{used: newFigures(n), claimed: newFigures(n)},
	}
	if b.length == nil {
		b.length = make([]float64, n)
	}
	extra := func(key, name, side, about, note string) *row {
		return &row{Key: "x|" + key, identity: &identity{Name: name, About: about, Side: side, Note: note}, Values: newFigures(n)}
	}
	b.restWSL = extra("wslrest", "Linux kernel and short commands", sideWSL, "WSL",
		"Work inside WSL that no single process accounts for: swapping, disk and network handling, shared memory, and commands that start and finish between two samples.")
	b.cache = extra("wslcache", "WSL cache and unused memory", sideWSL, "WSL",
		"Memory the WSL virtual machine holds but its programs are not using: cached files, and memory freed by programs that ended. Programs inside WSL can use it at once, but Windows does not get it back.")
	b.blind = extra("wslblind", "WSL, no details", sideWSL, "WSL",
		"WSL was running but nothing inside it was reporting at this moment. It may have been starting, stopping, or too overloaded to answer.")
	b.restWin = extra("winrest", "Windows kernel and shared memory", sideWindows, "Windows",
		"Drivers, the Windows file cache, memory that several programs share, and programs that start and finish between two samples.")
	if m == byProcess { // only the largest have a row of their own
		b.restWSL.Name = "Smaller processes and Linux kernel"
		b.restWSL.Note = "All WSL processes too small for a row of their own. " + b.restWSL.Note
		b.restWin.Name = "Smaller processes and Windows kernel"
		b.restWin.Note = "All Windows processes too small for a row of their own. " + b.restWin.Note
	}
	return b
}

// add takes in the row of a group.
func (b *balance) add(x *row) {
	if x.Side == sideWSL {
		b.wsl.add(x)
		return
	}
	b.win.add(x)
	b.traced = b.traced || x.Values[history.Net] != nil
}

func (c *account) add(x *row) {
	c.rows = append(c.rows, x)
	c.claimed.add(&x.Values)
}

// settle closes the accounts and returns all rows that are worth showing.
func (b *balance) settle() []*row {
	for i, ms := range b.length {
		if ms == 0 {
			continue
		}
		for m := range history.Metric(history.NumScored) {
			b.settleStep(m, i)
		}
	}
	if !b.traced {
		b.restWin.Note += " All Windows network traffic is here too, because Windows only reveals it per program to an administrator."
	}
	rows := slices.Concat(b.wsl.rows, b.win.rows, []*row{b.restWSL, b.cache, b.blind, b.restWin})
	rows = slices.DeleteFunc(rows, func(x *row) bool { return !x.Values.noticeable() })
	slices.SortFunc(rows, byKey)
	return rows
}

// The totals of the virtual machine that match the metrics.
var vmTotals = [history.NumScored]int{history.VMCPU, history.VMMem, history.VMDisk, history.VMNet}

func (b *balance) settleStep(m history.Metric, i int) {
	a := b.a
	total := convert(m, a.Win[m][i], b.length[i], a.Threads)
	host := min(total, b.vm[m][i])
	guest := min(total, convert(m, a.VM[vmTotals[m]][i], a.VMLength[i], a.Threads))
	reporting, rest := a.VMLength[i] > 0, b.restWSL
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
	b.win.settle(m, i, left, b.restWin)
}

// settle sets what the side used in a step. rest gets what the rows do not
// explain.
func (c *account) settle(m history.Metric, step int, used float64, rest *row) {
	c.used[m][step] = used
	claimed := c.claimed[m][step]
	if claimed <= used {
		rest.Values[m][step] = used - claimed
		return
	}
	for _, x := range c.rows {
		if v := x.Values[m]; v != nil {
			v[step] *= used / claimed
		}
	}
}
