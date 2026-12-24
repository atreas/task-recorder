//go:build windows

package recorder

import (
	"slices"

	"github.com/atreas/task-recorder/internal/history"
)

// balance makes the table add up. The whole PC is measured by Windows, the
// WSL virtual machine by Linux, and both list their processes; the three
// never agree exactly. What the processes do not explain gets rows of its own,
// and where they claim more than was used, they are scaled down.
type balance struct {
	a      *history.Aggregate
	length []float64 // ms of data from Windows, by step
	rows   []*row
	vm     *figures // the virtual machine as Windows sees it, if it ran

	claimed  map[string]*figures // the sum of all rows, by side
	wsl, win figures             // what each side really used
	cached   values              // memory that the virtual machine holds without using it

	// The rows for what is left over.
	restWSL, restWin, cache, blind *row
}

func newBalance(a *history.Aggregate, m mode) *balance {
	n := a.N
	b := &balance{a: a, length: a.Length[history.Windows], wsl: newFigures(n), win: newFigures(n), cached: make(values, n)}
	if b.length == nil {
		b.length = make([]float64, n)
	}
	inWSL, inWindows := newFigures(n), newFigures(n)
	b.claimed = map[string]*figures{sideWSL: &inWSL, sideWindows: &inWindows}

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

// add takes in the row of a group. One that is too small to show still counts.
func (b *balance) add(x *row) {
	claimed := b.claimed[x.Side]
	for m := range history.NumScored {
		for i, v := range x.Values[m] {
			claimed[m][i] += v
		}
	}
	if x.Values.noticeable() {
		b.rows = append(b.rows, x)
	}
}

// traced says whether network traffic is known for any Windows app.
func (b *balance) traced() bool {
	return slices.ContainsFunc(b.rows, func(x *row) bool { return !x.inWSL() && x != b.restWin && x.Values[history.Net] != nil })
}

// settle works out what each side used, and adds the rows for the rest.
func (b *balance) settle() {
	for i, ms := range b.length {
		if ms == 0 {
			continue
		}
		for m := range history.Metric(history.NumScored) {
			b.settleStep(m, i)
		}
	}
	if !b.traced() {
		b.restWin.Note += " All Windows network traffic is here too, because Windows only reveals it per program to an administrator."
	}
	for _, x := range []*row{b.restWSL, b.cache, b.blind, b.restWin} {
		if x.Values.noticeable() {
			b.rows = append(b.rows, x)
		}
	}
	slices.SortFunc(b.rows, byKey)
}

// The totals of the virtual machine that match the metrics.
var vmTotals = [history.NumScored]int{history.VMCPU, history.VMMem, history.VMDisk, history.VMNet}

func (b *balance) settleStep(m history.Metric, i int) {
	a := b.a
	total := convert(m, a.Win[m][i], b.length[i], a.Threads)
	host := b.vm.at(m, i)
	guest := convert(m, a.VM[vmTotals[m]][i], a.VMLength[i], a.Threads)
	reporting := a.VMLength[i] > 0
	inWSL, inWindows := b.claimed[sideWSL][m][i], b.claimed[sideWindows][m][i]

	used := host // by WSL
	switch {
	case m == history.CPU:
		used = max(host, min(guest, total))
	case reporting:
		used = guest
	}
	if m == history.Mem && reporting {
		b.cached[i] = max(0, host-guest)
		b.cache.Values.set(m, i, b.cached[i])
	}
	if m == history.CPU && inWSL > used { // the two clocks differ a little
		b.shrink(sideWSL, m, i, used/inWSL)
		inWSL = used
	}
	rest := max(0, used-inWSL)
	if reporting {
		b.restWSL.Values.set(m, i, rest)
	} else {
		b.blind.Values.set(m, i, rest)
	}
	used = max(used, min(inWSL, total))
	if m == history.Disk && inWSL > used { // Linux counts a write when it is made, not when it reaches the disk
		b.shrink(sideWSL, m, i, used/inWSL)
	}
	b.wsl.set(m, i, used)

	left := total - used // for Windows itself
	if m == history.Mem {
		left -= b.cached[i]
	}
	left = max(0, left)
	b.win.set(m, i, left)
	b.restWin.Values.set(m, i, max(0, left-inWindows))
	if m == history.Disk && inWindows > left { // Windows counts what came from its cache as a read
		b.shrink(sideWindows, m, i, left/inWindows)
	}
}

func (b *balance) shrink(side string, m history.Metric, step int, by float64) {
	for _, x := range b.rows {
		if x.Side == side {
			x.Values.scale(m, step, by)
		}
	}
}
