package history

import (
	"bytes"
	"cmp"
	"io"
	"slices"
	"time"
)

const minute = int64(time.Minute / time.Millisecond)

// level is an average over time in the making.
type level struct {
	now  uint64
	area uint64 // level * ms
	last uint64 // as last written
}

// usage adds up one process over a minute.
type usage struct {
	def            *Def
	cpu, disk, net uint64
	gpu            uint64
	mem, swap      level
	at             int64 // the levels are added up until here
	ran            int64 // ms of data in this minute with the process; see run
	running        bool
	written        bool
	redefined      bool
	ended          bool
}

func (u *usage) advance(to int64) {
	if to > u.at {
		u.mem.area += u.mem.now * uint64(to-u.at)
		u.swap.area += u.swap.now * uint64(to-u.at)
		u.at = to
	}
}

// run notes whether the process runs from now on. at is how much data the
// minute has so far.
func (u *usage) run(running bool, at int64) {
	if running && !u.running {
		u.ran -= at
	} else if !running && u.running {
		u.ran += at
	}
	u.running = running
}

// roller rewrites a segment at one tick per minute.
type roller struct {
	w          *writer
	source     string
	procs      map[int]*usage
	slot       int64 // the current minute
	length     int64 // ms of data in it
	begin, end int64
	gone       []int

	// The totals of the current minute: amounts, and levels times ms.
	sums     []uint64
	measured int64 // ms that they cover
	peaks    [numPeaks]uint64
	gpu      GPULoad
}

// rollup writes the one-minute copy of a segment and returns the last time in
// it, or 0 if it is empty.
func rollup(source string, raw []byte, out io.Writer) (end int64, err error) {
	r := &roller{w: newWriter(out), source: source, procs: map[int]*usage{}}
	readSegment(bytes.NewReader(raw), r.define, r.tick)
	if r.end != 0 {
		r.close(r.end)
	}
	return r.end, r.w.flush()
}

func (r *roller) define(i int, d *Def) {
	u := r.procs[i]
	if u == nil {
		u = &usage{at: max(r.end, r.begin)}
		r.procs[i] = u
	}
	u.def, u.redefined = d, true
}

func (r *roller) tick(t *Tick) {
	start := t.End - t.Length
	if r.end == 0 {
		r.begin = start
		for _, u := range r.procs {
			u.at = start
		}
	}
	if slot := (t.End - 1) / minute; slot != r.slot {
		if r.slot != 0 {
			r.close(r.end)
		}
		r.slot = slot
	}
	before := r.length
	r.end = t.End
	r.length += t.Length
	r.total(t)
	for i := range t.Entries {
		e := &t.Entries[i]
		if u := r.procs[e.Index]; u != nil {
			u.advance(start)
			u.cpu += e.CPU
			u.disk += e.Disk
			u.net += e.Net
			u.gpu += e.GPU
			u.mem.now, u.swap.now = e.Mem, e.Swap
			u.run(true, before)
		}
	}
	for _, i := range t.Gone {
		if u := r.procs[i]; u != nil {
			u.advance(start)
			u.mem.now, u.swap.now, u.ended = 0, 0, true
			u.run(false, before)
		}
	}
}

func (r *roller) total(t *Tick) {
	if t.GPU.Known && t.Length > 0 {
		r.gpu.Known = true
		r.gpu.Used += t.GPU.Used
		r.gpu.Peak = max(r.gpu.Peak, t.GPU.Used*1000/uint64(t.Length))
	}
	isLevel := levels(r.source)
	if len(t.Totals) != len(isLevel) || t.Length <= 0 { // another distro had them
		return
	}
	if r.sums == nil {
		r.sums = make([]uint64, len(isLevel))
	}
	r.measured += t.Length
	for i, v := range t.Totals {
		if isLevel[i] {
			r.sums[i] += v * uint64(t.Length)
		} else {
			r.sums[i] += v
		}
	}
	for i := range r.peaks {
		v := t.Totals[i]
		if !isLevel[i] {
			v = v * 1000 / uint64(t.Length)
		}
		r.peaks[i] = max(r.peaks[i], v)
	}
}

// close writes the minute that ends at now.
func (r *roller) close(now int64) {
	if r.length == 0 {
		return
	}
	// The end of a process is reported one tick late, so that what it used in
	// its last minute still counts.
	t := Tick{End: now, Length: r.length, Totals: r.totals(), GPU: r.gpu, Gone: r.gone}
	r.gone = nil
	span := uint64(max(1, now-r.begin))
	for i, u := range r.procs {
		u.advance(now)
		mem, swap := u.mem.area/span, u.swap.area/span
		if u.cpu|u.disk|u.net|u.gpu != 0 || differs(mem, u.mem.last) || differs(swap, u.swap.last) {
			if u.redefined {
				r.w.define(i, u.def)
				u.written, u.redefined = true, false
			}
			t.Entries = append(t.Entries, Entry{Index: i, CPU: u.cpu, Mem: mem, Swap: swap, Disk: u.disk, Net: u.net, GPU: u.gpu})
			u.mem.last, u.swap.last = mem, swap
		}
		still := u.running
		u.run(false, r.length)
		if u.written && u.ran < r.length {
			t.Short = append(t.Short, Ran{i, u.ran})
		}
		u.cpu, u.disk, u.net, u.gpu = 0, 0, 0, 0
		u.mem.area, u.swap.area, u.ran, u.running = 0, 0, 0, still
		if u.ended {
			if u.written {
				r.gone = append(r.gone, i)
			}
			delete(r.procs, i)
		}
	}
	slices.SortFunc(t.Entries, func(a, b Entry) int { return cmp.Compare(a.Index, b.Index) })
	r.w.tick(&t)
	r.length, r.begin = 0, now
	r.sums, r.measured, r.peaks, r.gpu = nil, 0, [numPeaks]uint64{}, GPULoad{}
}

// totals returns the sums and averages of the current minute, and for Windows
// the peaks behind them.
func (r *roller) totals() []uint64 {
	if r.sums == nil {
		return nil
	}
	for i, isLevel := range levels(r.source) {
		if isLevel {
			r.sums[i] /= uint64(r.measured)
		}
	}
	if r.source == Windows {
		return append(r.sums, r.peaks[:]...)
	}
	return r.sums
}
