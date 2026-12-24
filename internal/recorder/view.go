//go:build windows

package recorder

import (
	"cmp"
	"fmt"
	"math"
	"runtime/debug"
	"slices"
	"strconv"

	"github.com/atreas/task-recorder/internal/history"
	"github.com/atreas/task-recorder/internal/process"
)

// This file turns what the history or the last sample holds into the tables
// that the window shows. The recorder does this work, so that the window only
// has to add new ticks to what it has.

// Units of the numbers that go to the window. All of them are small enough to
// be sent as whole numbers.
//
//	CPU      1/100 % of the whole PC
//	Memory   MB
//	Disk     KB/s
//	Network  kbit/s

// convert turns an amount, or a level times ms, over ms of time into the unit
// for the window.
func convert(m history.Metric, amount, ms float64, threads uint64) float64 {
	if ms == 0 {
		return 0
	}
	rate := amount / ms
	switch m {
	case history.CPU: // µs per ms
		return rate * 10 / float64(max(threads, 1))
	case history.Mem, history.Swap: // KB
		return rate / 1024
	case history.Disk: // bytes per ms
		return rate * 1000 / 1024
	case history.Net:
		return rate * 8
	}
	return rate
}

// values holds one number per step.
type values []float64

// figures are the values of one group, or of one side, by metric. A metric
// that never came up is nil.
type figures [history.NumMetrics]values

func (f *figures) at(m history.Metric, step int) float64 {
	if f == nil || f[m] == nil {
		return 0
	}
	return f[m][step]
}

func (f *figures) scale(m history.Metric, step int, by float64) {
	if f[m] != nil {
		f[m][step] *= by
	}
}

func (f *figures) set(m history.Metric, step int, x float64) {
	f[m][step] = x
}

// noticeable says whether anything in it would show up as more than zero.
func (f *figures) noticeable() bool {
	const leastCPU, least = 2, .5
	for m := range history.Metric(history.NumScored) {
		limit := least
		if m == history.CPU {
			limit = leastCPU
		}
		if slices.ContainsFunc(f[m], func(x float64) bool { return x >= limit }) {
			return true
		}
	}
	return false
}

func newFigures(steps int) figures {
	var f figures
	for m := range history.NumScored {
		f[m] = make(values, steps)
	}
	return f
}

// The part of a row that does not change. It is only sent once.
type identity struct {
	Name    string `json:"name"`
	About   string `json:"sub"`
	Side    string `json:"side"`
	Note    string `json:"note"`
	Exe     string `json:"exe"` // for the icon
	Program string `json:"prog"`
}

// row is one line of the table: an app, a program or a process.
type row struct {
	Key string `json:"k"`
	*identity
	Values figures `json:"v"`
}

const (
	sideWindows = "win"
	sideWSL     = "wsl"
)

func (r *row) inWSL() bool { return r.Side == sideWSL }

// seen is what the window knows already. Later answers leave it out. There is
// one for all windows, because only one can be open.
type seen struct {
	groups, members         map[string]bool // whose identity was sent
	wantGroups, wantMembers map[string]bool // processes that keep their row, however small
}

// introduce drops the identity of a row that was sent before.
func introduce(known map[string]bool, r *row) {
	if known[r.Key] {
		r.identity = nil
	}
	known[r.Key] = true
}

// mode is what the table lists.
type mode string

const (
	byProgram mode = "program"
	byProcess mode = "process"
	// anything else is by owner
)

func (m mode) key() history.KeyFunc {
	switch m {
	case byProgram:
		return func(source string, d *history.Def) string { return source + keySeparator + d.Program }
	case byProcess:
		return processKey
	}
	return ownerKey
}

func processKey(source string, d *history.Def) string {
	return source + keySeparator + strconv.FormatUint(uint64(d.PID), 10) + keySeparator + strconv.FormatInt(d.Start, 10)
}

// span is the time a view covers.
type span struct {
	from, step int64
	steps      int
}

// The number of single processes that get a row. There can be thousands.
const (
	mostProcesses = 150
	mostMembers   = 120
)

// view reads the table for a span of time from the history.
func (r *Recorder) view(s span, m mode) *table {
	r.viewMu.Lock()
	defer r.viewMu.Unlock()
	defer debug.FreeOSMemory() // a long span takes a lot, and may be asked for only once
	r.seen.groups = map[string]bool{}
	var only map[string]bool
	if m == byProcess {
		first := r.aggregate(s, m.key(), nil, true)
		only = first.Best(mostProcesses)
		for key, g := range first.Groups {
			if g.Def.Owner == process.OwnerVM { // the balance needs it
				only[key] = true
			}
		}
		r.seen.wantGroups = only
	}
	return r.table(r.aggregate(s, m.key(), only, false), m)
}

// members reads the processes of one group.
func (r *Recorder) members(s span, m mode, group string) *memberTable {
	r.viewMu.Lock()
	defer r.viewMu.Unlock()
	defer debug.FreeOSMemory()
	r.seen.members = map[string]bool{}
	groupOf := m.key()
	key := func(source string, d *history.Def) string {
		if groupOf(source, d) != group {
			return ""
		}
		return processKey(source, d)
	}
	first := r.aggregate(s, key, nil, true)
	delete(first.Groups, "")
	r.seen.wantMembers = first.Best(mostMembers)
	return r.memberTable(r.aggregate(s, key, r.seen.wantMembers, false), len(first.Groups))
}

func (r *Recorder) aggregate(s span, key history.KeyFunc, only map[string]bool, scoresOnly bool) *history.Aggregate {
	a := history.NewAggregate(s.from, s.step, s.steps, key)
	a.Only, a.ScoresOnly = only, scoresOnly
	a.Read(r.store)
	return a
}

// newRow converts a group, without its name.
func newRow(a *history.Aggregate, g *history.Group) *row {
	r := &row{Key: g.Key, identity: &identity{Side: sideWSL}}
	if g.Source == history.Windows {
		r.Side = sideWindows
	}
	if g.Icon != nil {
		r.Exe, r.Program = g.Icon.Exe, g.Icon.Program
	}
	length := a.Length[g.Source]
	for m, amounts := range g.Values {
		if amounts == nil {
			continue
		}
		v := make(values, a.N)
		for i, x := range amounts {
			v[i] = convert(history.Metric(m), float64(x), length[i], a.Threads)
		}
		r.Values[m] = v
	}
	return r
}

// table is the answer for the whole PC. Win and WSL add up to it.
type table struct {
	From      int64     `json:"from"`
	Step      int64     `json:"step"`
	Steps     int       `json:"n"`
	Threads   uint64    `json:"cpus"`
	Memory    uint64    `json:"ram"`    // MB
	VMMemory  uint64    `json:"wslRam"` // MB
	Last      int64     `json:"last"`
	NetFull   int64     `json:"netTop"` // kbit/s that count as 100 %
	Traced    bool      `json:"traced"` // whether network by Windows app is known
	WSL       [4]series `json:"wsl"`
	Win       [4]series `json:"win"`
	Peak      [4]series `json:"peak"` // the highest second in each step
	Cache     series    `json:"cache"`
	Swap      series    `json:"swap"`
	Busy      series    `json:"busy"` // the busiest disk, 1/100 %
	SwapTotal int64     `json:"swapTotal"`
	Groups    []*row    `json:"groups"`
}

func (r *Recorder) table(a *history.Aggregate, m mode) *table {
	b := newBalance(a, m)
	r.mu.Lock()
	for _, g := range a.Groups {
		x := newRow(a, g)
		if g.Def.Owner == process.OwnerVM {
			b.vm = &x.Values
			continue
		}
		switch owner, about := r.names.owner(g.Source, g.Def); m {
		case byProgram:
			x.Name, x.About = g.Def.Program, side(g.Source)
		case byProcess:
			x.Name, x.About = g.Def.Program, fmt.Sprintf("PID %d, %s", g.Def.PID, owner)
		default:
			x.Name, x.About = owner, about
		}
		b.add(x)
	}
	netFull := r.settings.NetMbps * 1000
	r.mu.Unlock()
	b.settle()

	t := &table{
		From: a.From, Step: a.Step, Steps: a.N, Threads: a.Threads, Memory: a.MemTotal / 1024, VMMemory: a.VMMemTotal / 1024,
		Last: a.Last, NetFull: int64(netFull), Traced: b.traced(), Cache: series{b.cached, b.length}, Groups: b.rows,
	}
	for m := range history.Metric(history.NumScored) {
		t.WSL[m] = series{b.wsl[m], b.length}
		t.Win[m] = series{b.win[m], b.length}
		t.Peak[m] = series{peaks(a, m), b.length}
	}
	swap, total, busy := make(values, a.N), make(values, a.N), make(values, a.N)
	for i := range a.N {
		swap[i] = convert(history.Swap, a.VM[history.VMSwap][i], a.VMLength[i], 0)
		total[i] = convert(history.Swap, a.VM[history.VMSwapTotal][i], a.VMLength[i], 0)
		if a.BusyLength[i] > 0 {
			busy[i] = a.Busy[i] / a.BusyLength[i]
		}
	}
	t.Swap, t.SwapTotal, t.Busy = series{swap, a.VMLength}, int64(slices.Max(total)), series{busy, a.BusyLength}
	for _, x := range t.Groups {
		introduce(r.seen.groups, x)
	}
	return t
}

// peaks converts the highest second of each step, which is a rate already.
func peaks(a *history.Aggregate, m history.Metric) values {
	const second = 1000
	v := make(values, a.N)
	for i, x := range a.WinPeak[m] {
		if m == history.Mem {
			x *= second // a level, which convert expects times ms
		}
		v[i] = convert(m, x, second, a.Threads)
	}
	return v
}

// member is a process inside a group.
type member struct {
	row
	*particulars
	Live bool `json:"live"`
}

// particulars belong to the identity of a member and are also sent once.
type particulars struct {
	PID     uint32 `json:"pid"`
	Start   int64  `json:"start"`
	Command string `json:"cmd"`
	Folder  string `json:"cwd"`
	Chain   string `json:"chain"`
}

// memberTable is the answer for one group.
type memberTable struct {
	From  int64     `json:"from"`
	Step  int64     `json:"step"`
	Steps int       `json:"n"`
	Last  int64     `json:"last"`
	Total int       `json:"total"` // processes, also those without a row
	Procs []*member `json:"procs"`
}

func (r *Recorder) memberTable(a *history.Aggregate, total int) *memberTable {
	t := &memberTable{From: a.From, Step: a.Step, Steps: a.N, Last: a.Last, Total: total, Procs: []*member{}}
	r.mu.Lock()
	defer r.mu.Unlock()
	live := map[string]bool{}
	for p := range r.running() {
		live[processKey(p.Source, &p.Def)] = true
	}
	for _, g := range a.Groups {
		x := member{row: *newRow(a, g), Live: live[g.Key], particulars: &particulars{g.Def.PID, g.Def.Start, g.Def.Cmd, g.Def.Cwd, g.Def.Chain}}
		if !x.Values.noticeable() {
			continue
		}
		x.Name, x.About = g.Def.Program, g.Def.Name
		limitDisk(a, x.Values[history.Disk])
		introduce(r.seen.members, &x.row)
		if x.identity == nil {
			x.particulars = nil
		}
		t.Procs = append(t.Procs, &x)
	}
	return t
}

// limitDisk keeps a process from having moved more than the disks did, which
// happens when it read from a cache.
func limitDisk(a *history.Aggregate, disk values) {
	length := a.Length[history.Windows]
	for i := range disk {
		if length != nil && length[i] > 0 {
			most := max(convert(history.Disk, a.Win[history.Disk][i], length[i], 0), convert(history.Disk, a.VM[history.VMDisk][i], a.VMLength[i], 0))
			disk[i] = min(disk[i], most)
		}
	}
}

// series is what goes to the window for each step: a whole number, or -1 where
// length says that nothing was recorded.
type series struct {
	values values
	length []float64
}

// MarshalJSON writes the numbers. With hundreds of rows of hundreds of steps
// it is worth not to go through reflection.
func (s series) MarshalJSON() ([]byte, error) {
	b := append(make([]byte, 0, 4*len(s.values)+2), '[')
	for i, x := range s.values {
		if i > 0 {
			b = append(b, ',')
		}
		if s.length != nil && s.length[i] == 0 {
			b = append(b, "-1"...)
		} else {
			b = strconv.AppendInt(b, int64(math.Round(x)), 10)
		}
	}
	return append(b, ']'), nil
}

// MarshalJSON writes null instead of a list of zeros.
func (v values) MarshalJSON() ([]byte, error) {
	if !slices.ContainsFunc(v, func(x float64) bool { return x >= .5 }) {
		return []byte("null"), nil
	}
	return series{values: v}.MarshalJSON()
}

func byKey(a, b *row) int { return cmp.Compare(a.Key, b.Key) }
