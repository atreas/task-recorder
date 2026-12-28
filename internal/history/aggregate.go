package history

import (
	"cmp"
	"errors"
	"io"
	"io/fs"
	"slices"
)

// Metric is one thing that is measured per group of processes.
type Metric int

// The metrics up to GPU make a group stand out; see Group.Score.
const (
	CPU Metric = iota
	Mem
	Disk
	Net
	GPU
	Count // of processes
	Swap
	NumMetrics

	NumScored = int(GPU) + 1
)

// Group is a set of processes that are shown as one: everything with the same
// key. Values holds, for each metric and step, an amount or a level times ms.
// A metric that never came up is nil.
type Group struct {
	Key, Source string
	Def         *Def // the process seen last
	Icon        *Def // the largest process stands for the group
	Values      [NumMetrics][]float32
	Score       [NumScored]float64

	iconMem uint64

	// The state while a segment is read.
	mem, swap uint64
	running   int
	missed    int64 // ms of the current tick that some of them were not there for
}

// Biggest makes d the face of the group if no process seen so far used more memory.
func (g *Group) Biggest(d *Def, mem uint64) {
	if g.Icon == nil || mem > g.iconMem {
		g.Icon, g.iconMem = d, mem
	}
}

// KeyFunc says which group a process belongs to.
type KeyFunc func(source string, d *Def) string

// Aggregate adds ticks up into N steps of Step ms, starting at From.
//
// Levels are kept as level * ms and have to be divided by the ms of data in
// their step: VMLength for VM, and Covered for the rest.
type Aggregate struct {
	From, Step int64
	N          int
	ScoresOnly bool // leave Values empty, for a first look at which groups matter
	Groups     map[string]*Group
	Length     map[string][]float64 // ms of data, by source
	Last       int64                // end of the newest Windows tick

	Win, WinPeak [NumScored][]float64   // the whole machine
	Busy         []float64              // of the busiest disk
	VM           [NumVMTotals][]float64 // the WSL virtual machine
	VMLength     []float64
	GPULength    []float64 // ms in which the use of the GPU is known

	Threads, MemTotal, VMMemTotal uint64

	key KeyFunc
}

// NewAggregate returns an empty one.
func NewAggregate(from, step int64, n int, key KeyFunc) *Aggregate {
	a := &Aggregate{From: from, Step: step, N: n, key: key,
		Groups: map[string]*Group{}, Length: map[string][]float64{},
		VMLength: make([]float64, n), GPULength: make([]float64, n), Busy: make([]float64, n)}
	for i := range a.Win {
		a.Win[i], a.WinPeak[i] = make([]float64, n), make([]float64, n)
	}
	for i := range a.VM {
		a.VM[i] = make([]float64, n)
	}
	return a
}

// Covered returns the ms of data in each step for a metric of a source, or nil
// if there is none. Windows can be measured without its GPU.
func (a *Aggregate) Covered(source string, m Metric) []float64 {
	if m == GPU && source == Windows {
		return a.GPULength
	}
	return a.Length[source]
}

// Group returns the group with this key, and makes it if needed.
func (a *Aggregate) Group(key, source string) *Group {
	g := a.Groups[key]
	if g == nil {
		g = &Group{Key: key, Source: source}
		a.Groups[key] = g
	}
	return g
}

// Add counts x towards a metric of g.
func (a *Aggregate) Add(g *Group, m Metric, step int, x float64) {
	if x == 0 {
		return
	}
	if int(m) < NumScored {
		g.Score[m] += x
	}
	if a.ScoresOnly {
		return
	}
	if g.Values[m] == nil {
		g.Values[m] = make([]float32, a.N)
	}
	g.Values[m][step] += float32(x)
}

// AddTotals adds the machine-wide numbers of a tick, or of the given share of
// one, that covers length ms.
func (a *Aggregate) AddTotals(source string, totals []uint64, step int, length, share float64) {
	switch {
	case source == Windows && len(totals) >= numWinTotals:
		a.addWindows(totals, step, length, share)
	case source != Windows && len(totals) >= NumVMTotals:
		a.addVM(totals, step, length, share)
	}
}

func (a *Aggregate) addWindows(totals []uint64, step int, length, share float64) {
	a.MemTotal, a.Threads = totals[WinMemTotal], totals[WinThreads]
	a.Busy[step] += float64(totals[WinDiskBusy]) * length
	for i := range numPeaks {
		x := float64(totals[i])
		peak := x
		if i == WinMem {
			a.Win[i][step] += x * length
		} else {
			a.Win[i][step] += x * share
			peak = x * share * 1000 / length
		}
		if len(totals) >= numMinute {
			peak = float64(totals[winPeaks+i])
		}
		a.WinPeak[i][step] = max(a.WinPeak[i][step], peak)
	}
}

// AddGPU does the same as AddTotals for the GPU of the PC.
func (a *Aggregate) AddGPU(g GPULoad, step int, length, share float64) {
	if !g.Known {
		return
	}
	peak := float64(g.Peak)
	if g.Peak == 0 {
		peak = float64(g.Used) * share * 1000 / length
	}
	a.GPULength[step] += length
	a.Win[GPU][step] += float64(g.Used) * share
	a.WinPeak[GPU][step] = max(a.WinPeak[GPU][step], peak)
}

func (a *Aggregate) addVM(totals []uint64, step int, length, share float64) {
	a.VMLength[step] += length
	a.VMMemTotal = totals[VMMemTotal]
	for i := range a.VM {
		weight := share
		if vmLevels[i] {
			weight = length
		}
		a.VM[i][step] += float64(totals[i]) * weight
	}
}

// Best returns the keys of about n groups that stand out most in any of the
// scored metrics.
func (a *Aggregate) Best(n int) map[string]bool {
	best := map[string]bool{}
	groups := make([]*Group, 0, len(a.Groups))
	for _, g := range a.Groups {
		groups = append(groups, g)
	}
	for m := range NumScored {
		slices.SortFunc(groups, func(x, y *Group) int { return cmp.Compare(y.Score[m], x.Score[m]) })
		for _, g := range groups[:min(n/3, len(groups))] {
			if g.Score[m] == 0 {
				break
			}
			best[g.Key] = true
		}
	}
	return best
}

// Read adds everything in the store that overlaps the aggregate's time.
func (a *Aggregate) Read(s *Store) {
	s.flush()
	to := a.From + a.Step*int64(a.N)
	for _, f := range a.choose(list(s.dir)) {
		if f.start >= to || f.latest() <= a.From {
			continue
		}
		if in, err := a.open(s.dir, &f); err == nil {
			a.readFile(in, f.source, to)
			in.Close()
		}
	}
}

// open opens f, or what it has become since it was listed.
func (a *Aggregate) open(dir string, f *file) (io.ReadCloser, error) {
	in, err := f.open()
	if !errors.Is(err, fs.ErrNotExist) {
		return in, err
	}
	for _, other := range a.choose(list(dir)) {
		if other.segment() == f.segment() {
			return other.open()
		}
	}
	return nil, err
}

// choose picks one form of every segment. For a moment all three can exist:
// best is the form that suits the step, then the live file, then what is left.
func (a *Aggregate) choose(files []file) []file {
	rank := func(f *file) int {
		switch {
		case f.end == 0:
			return 1
		case f.minute == (a.Step >= minute):
			return 2
		}
		return 0
	}
	var chosen []file
	at := map[segmentID]int{}
	for _, f := range files {
		if i, ok := at[f.segment()]; !ok {
			at[f.segment()] = len(chosen)
			chosen = append(chosen, f)
		} else if rank(&f) > rank(&chosen[i]) {
			chosen[i] = f
		}
	}
	return chosen
}

func (a *Aggregate) readFile(in io.Reader, source string, to int64) {
	if a.Length[source] == nil {
		a.Length[source] = make([]float64, a.N)
	}
	r := &segmentReader{a: a, source: source, to: to, length: a.Length[source],
		procs: map[int]*seen{}, member: map[*Group]bool{}}
	readSegment(in, r.define, r.tick)
	for _, g := range r.groups {
		g.mem, g.swap, g.running = 0, 0, 0
	}
}

// seen is a process while its segment is read.
type seen struct {
	group     *Group
	def       *Def
	mem, swap uint64
	running   bool
}

func (p *seen) join(g *Group) {
	if p.running {
		g.mem, g.swap, g.running = g.mem+p.mem, g.swap+p.swap, g.running+1
	}
}

func (p *seen) leave() {
	if g := p.group; p.running {
		g.mem, g.swap, g.running = g.mem-p.mem, g.swap-p.swap, g.running-1
	}
}

// segmentReader adds the ticks of one segment to an aggregate.
type segmentReader struct {
	a      *Aggregate
	source string
	to     int64
	length []float64
	procs  map[int]*seen
	groups []*Group
	member map[*Group]bool // the same groups
	parts  []part
}

func (r *segmentReader) define(i int, d *Def) {
	p := r.procs[i]
	if p == nil {
		p = &seen{}
		r.procs[i] = p
	}
	p.def = d
	g := r.a.Group(r.a.key(r.source, d), r.source)
	g.Def = d
	if !r.member[g] {
		r.member[g] = true
		r.groups = append(r.groups, g)
	}
	if g != p.group { // it is new, or its owner has changed
		p.leave()
		p.join(g)
		p.group = g
	}
}

func (r *segmentReader) tick(t *Tick) {
	r.parts = r.a.split(r.parts[:0], t)
	if r.source == Windows && t.End > r.a.From && t.End <= r.to {
		r.a.Last = max(r.a.Last, t.End)
	}
	for i := range t.Entries {
		if p := r.procs[t.Entries[i].Index]; p != nil {
			r.entry(p, &t.Entries[i])
		}
	}
	for _, x := range t.Short {
		if p := r.procs[x.Index]; p != nil && p.running {
			p.group.missed += t.Length - max(0, min(x.Length, t.Length))
		}
	}
	for _, i := range t.Gone {
		if p := r.procs[i]; p != nil {
			p.leave()
			delete(r.procs, i)
		}
	}
	for _, part := range r.parts {
		ms := float64(t.Length) * part.share
		r.length[part.step] += ms
		for _, g := range r.groups {
			if g.running > 0 {
				r.a.Add(g, Mem, part.step, float64(g.mem)*ms)
				r.a.Add(g, Swap, part.step, float64(g.swap)*ms)
				r.a.Add(g, Count, part.step, max(0, float64(g.running)*ms-float64(g.missed)*part.share))
			}
		}
		r.a.AddTotals(r.source, t.Totals, part.step, ms, part.share)
		r.a.AddGPU(t.GPU, part.step, ms, part.share)
	}
	if len(t.Short) > 0 {
		for _, g := range r.groups {
			g.missed = 0
		}
	}
}

func (r *segmentReader) entry(p *seen, e *Entry) {
	p.leave()
	p.mem, p.swap, p.running = e.Mem, e.Swap, true
	p.join(p.group)
	p.group.Biggest(p.def, e.Mem)
	for _, part := range r.parts {
		r.a.Add(p.group, CPU, part.step, float64(e.CPU)*part.share)
		r.a.Add(p.group, Disk, part.step, float64(e.Disk)*part.share)
		r.a.Add(p.group, Net, part.step, float64(e.Net)*part.share)
		r.a.Add(p.group, GPU, part.step, float64(e.GPU)*part.share)
	}
}

// part is the share of a tick that falls into one step.
type part struct {
	step  int
	share float64
}

// split says where a tick belongs. One that is about as long as a step, or
// longer, has to be shared out so that it leaves no holes.
func (a *Aggregate) split(parts []part, t *Tick) []part {
	if t.Length > a.Step/2 {
		return a.spread(parts, t.End-t.Length, t.End)
	}
	if t.End > a.From && t.End <= a.From+a.Step*int64(a.N) {
		parts = append(parts, part{int((t.End - 1 - a.From) / a.Step), 1})
	}
	return parts
}

func (a *Aggregate) spread(parts []part, start, end int64) []part {
	for i := max(0, (start-a.From)/a.Step); i < int64(a.N); i++ {
		from := a.From + i*a.Step
		if from >= end {
			break
		}
		if overlap := min(end, from+a.Step) - max(start, from); overlap > 0 {
			parts = append(parts, part{int(i), float64(overlap) / float64(end-start)})
		}
	}
	return parts
}
