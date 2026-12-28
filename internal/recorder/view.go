//go:build windows

package recorder

import (
	"cmp"
	"fmt"
	"maps"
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
//	GPU      1/100 % of the whole GPU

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
	case history.GPU: // µs per ms
		return rate * 10
	}
	return rate
}

// values holds one number per step.
type values []float64

// figures are the values of one group, or of one side, by metric. A metric
// that never came up is nil.
type figures [history.NumMetrics]values

// add adds the metrics that make a group stand out. f has all of them.
func (f *figures) add(o *figures) {
	for m := range history.NumScored {
		for i, x := range o[m] {
			f[m][i] += x
		}
	}
}

// noticeable says whether anything in it would show up as more than zero.
func (f *figures) noticeable() bool {
	const leastPercent, least = 2, .5
	for m := range history.Metric(history.NumScored) {
		limit := least
		if m == history.CPU || m == history.GPU {
			limit = leastPercent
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

// row is one line of a table: an app, a program or a process.
type row struct {
	Key string `json:"key"`
	*identity
	Values figures `json:"values"`
	Live   bool    `json:"live,omitempty"` // whether a process inside a group still runs
}

// identity is the part of a row that hardly ever changes. The window gets it
// once, and again with a new name; see introduce.
type identity struct {
	Name    string `json:"name"`
	About   string `json:"about"`
	Side    string `json:"side"`
	Note    string `json:"note"`
	Exe     string `json:"exe"` // for the icon
	Program string `json:"program"`
	*particulars
}

// particulars are only sent for a process inside a group.
type particulars struct {
	PID     uint32 `json:"pid"`
	Start   int64  `json:"start"`
	Command string `json:"command"`
	Folder  string `json:"folder"`
	Chain   string `json:"chain"`
}

const (
	sideWindows = "win"
	sideWSL     = "wsl"
)

// seen is what the window knows already. There is one for all windows, because
// only one can be open.
type seen struct {
	groups, members         sent
	wantGroups, wantMembers map[string]bool // processes that keep their row, however small
}

func newSeen() seen {
	return seen{wantGroups: map[string]bool{}, wantMembers: map[string]bool{}}
}

// forgetEnded drops the processes that do not run any more.
func (s *seen) forgetEnded(alive map[string]bool) {
	for _, want := range []map[string]bool{s.wantGroups, s.wantMembers} {
		maps.DeleteFunc(want, func(key string, _ bool) bool { return !alive[key] })
	}
}

// sent holds what the rows of the last answer are called.
type sent map[string]introduction

type introduction struct {
	name, about string
	at          int64 // the tick that brought it
}

// introduce drops the identities that the window has. A window can give up on
// a request before the answer arrives, so having sent one is not enough: the
// window also has to have asked for what comes after that tick. Sessions and
// containers can get their name late, and then they are introduced again.
func (s sent) introduce(rows []*row, after, now int64) sent {
	next := make(sent, len(rows))
	for _, x := range rows {
		is := introduction{x.Name, x.About, now}
		if was, known := s[x.Key]; known && was.at <= after && was.name == is.name && was.about == is.about {
			is, x.identity = was, nil
		}
		next[x.Key] = is
	}
	return next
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

// within gives each process of one group its own key, and "" to all others.
func (m mode) within(group string) history.KeyFunc {
	groupOf := m.key()
	return func(source string, d *history.Def) string {
		if groupOf(source, d) != group {
			return ""
		}
		return processKey(source, d)
	}
}

// only leaves the processes in keys apart, and the virtual machine of WSL. The
// others are put together, because the balance needs them all the same.
func only(keys map[string]bool, key history.KeyFunc) history.KeyFunc {
	return func(source string, d *history.Def) string {
		if k := key(source, d); keys[k] || d.Owner == process.OwnerVM {
			return k
		}
		return restKey(source)
	}
}

func processKey(source string, d *history.Def) string {
	started := cmp.Or(d.StartID, uint64(d.Start))
	return source + keySeparator + strconv.FormatUint(uint64(d.PID), 10) + keySeparator + strconv.FormatUint(started, 10)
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
	fewMembers    = mostMembers / history.NumScored // so few all have a row
)

// view reads the table for a span of time from the history.
func (r *Recorder) view(s span, m mode) *table {
	r.viewMu.Lock()
	defer r.viewMu.Unlock()
	defer debug.FreeOSMemory() // a long span takes a lot, and may be asked for only once
	key := m.key()
	if m == byProcess {
		r.seen.wantGroups = r.aggregate(s, key, true).Best(mostProcesses)
		key = only(r.seen.wantGroups, key)
	}
	t := r.table(r.aggregate(s, key, false), m)
	r.seen.groups = sent{}.introduce(t.Groups, 0, t.Last)
	return t
}

// members reads the processes of one group.
func (r *Recorder) members(s span, m mode, group string) *members {
	r.viewMu.Lock()
	defer r.viewMu.Unlock()
	defer debug.FreeOSMemory()
	key := m.within(group)
	first := r.aggregate(s, key, true)
	delete(first.Groups, "")
	r.seen.wantMembers = first.Best(mostMembers)
	a := r.aggregate(s, only(r.seen.wantMembers, key), false)
	r.mu.Lock()
	defer r.mu.Unlock()
	t := memberTable(a, len(first.Groups), r.alive())
	r.seen.members = sent{}.introduce(t.Processes, 0, t.Last)
	return t
}

// alive returns the keys of all running processes; r.mu is held.
func (r *Recorder) alive() map[string]bool {
	keys := map[string]bool{}
	for p := range r.running() {
		keys[processKey(p.Source, &p.Def)] = true
	}
	return keys
}

func (r *Recorder) aggregate(s span, key history.KeyFunc, scoresOnly bool) *history.Aggregate {
	a := history.NewAggregate(s.from, s.step, s.steps, key)
	a.ScoresOnly = scoresOnly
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
	for m, amounts := range g.Values {
		if amounts == nil {
			continue
		}
		length := a.Covered(g.Source, history.Metric(m))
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
	From      int64  `json:"from"`
	Step      int64  `json:"step"`
	Steps     int    `json:"steps"`
	Threads   uint64 `json:"threads"`
	Memory    uint64 `json:"memory"`    // MB
	WSLMemory uint64 `json:"wslMemory"` // MB
	Last      int64  `json:"last"`
	NetFull   int64  `json:"netFull"` // kbit/s that count as 100 %
	Traced    bool   `json:"traced"`  // whether network by Windows app is known
	WSL       scored `json:"wsl"`
	Win       scored `json:"win"`
	Peak      scored `json:"peak"` // the highest second in each step
	Cache     series `json:"cache"`
	Swap      series `json:"swap"`
	Busy      series `json:"busy"` // the busiest disk, 1/100 %
	SwapTotal int64  `json:"swapTotal"`
	Groups    []*row `json:"groups"`
}

// scored has a series for each metric that has a line in the graph.
type scored [history.NumScored]series

func (r *Recorder) table(a *history.Aggregate, m mode) *table {
	b := newBalance(a, m)
	r.mu.Lock()
	b.fill(func(x *row, g *history.Group) {
		switch owner, about := r.names.owner(g.Source, g.Def); m {
		case byProgram:
			x.Name, x.About = g.Def.Program, side(g.Source)
		case byProcess:
			x.Name, x.About = g.Def.Program, fmt.Sprintf("PID %d, %s", g.Def.PID, owner)
		default:
			x.Name, x.About = owner, about
		}
	})
	netFull := r.settings.NetMbps * 1000
	r.mu.Unlock()

	t := &table{
		From: a.From, Step: a.Step, Steps: a.N, Threads: a.Threads, Memory: a.MemTotal / 1024, WSLMemory: a.VMMemTotal / 1024,
		Last: a.Last, NetFull: int64(netFull), Groups: b.settle(), Traced: b.traced, Cache: series{b.cached, b.length},
	}
	for m := range history.Metric(history.NumScored) {
		length := b.length
		if m == history.GPU {
			length = a.GPULength
		}
		t.WSL[m] = series{b.wsl.used[m], length}
		t.Win[m] = series{b.win.used[m], length}
		t.Peak[m] = series{peaks(a, m), length}
	}
	swap, total, busy := make(values, a.N), make(values, a.N), make(values, a.N)
	for i := range a.N {
		swap[i] = convert(history.Swap, a.VM[history.VMSwap][i], a.VMLength[i], 0)
		total[i] = convert(history.Swap, a.VM[history.VMSwapTotal][i], a.VMLength[i], 0)
		busy[i] = a.Busy[i] / max(1, b.length[i])
	}
	t.Swap, t.SwapTotal, t.Busy = series{swap, a.VMLength}, int64(slices.Max(total)), series{busy, b.length}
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

// members is the answer for the processes in one group.
type members struct {
	From      int64  `json:"from"`
	Step      int64  `json:"step"`
	Steps     int    `json:"steps"`
	Last      int64  `json:"last"`
	Total     int    `json:"total"` // also those without a row
	Processes []*row `json:"processes"`
}

// memberTable makes it. alive has the keys of the processes that still run,
// and they keep their row even if they do nothing.
func memberTable(a *history.Aggregate, total int, alive map[string]bool) *members {
	t := &members{From: a.From, Step: a.Step, Steps: a.N, Last: a.Last, Total: total, Processes: []*row{}}
	b := newBalance(a, byProcess)
	b.fill(func(x *row, g *history.Group) {
		x.Live = alive[g.Key]
		x.Name, x.About = g.Def.Program, g.Def.Name
		x.particulars = &particulars{g.Def.PID, g.Def.Start, g.Def.Cmd, g.Def.Cwd, g.Def.Chain}
		t.Processes = append(t.Processes, x)
	})
	b.settle()
	t.Processes = slices.DeleteFunc(t.Processes, func(x *row) bool { return !x.Live && !x.Values.noticeable() })
	return t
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
