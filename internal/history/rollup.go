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
	mem, swap      level
	at             int64 // the levels are added up until here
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

// roller rewrites a segment at one tick per minute.
type roller struct {
	w          *writer
	procs      map[int]*usage
	sums       []uint64 // of the totals, over the current minute
	areas      [16]uint64
	peaks      [4]uint64
	length     int64 // ms of data in the current minute
	slot       int64 // the current minute
	begin, end int64
	gone       []int
}

// rollup writes the one-minute copy of a segment and returns the last time in it.
func rollup(raw []byte, out io.Writer) (end int64, err error) {
	r := &roller{w: newWriter(out), procs: map[int]*usage{}}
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
			u.mem.now, u.swap.now = e.Mem, e.Swap
		}
	}
	for _, i := range t.Gone {
		if u := r.procs[i]; u != nil {
			u.advance(start)
			u.mem.now, u.swap.now, u.ended = 0, 0, true
		}
	}
}

func (r *roller) total(t *Tick) {
	if len(t.Totals) < len(r.peaks) {
		return
	}
	if r.sums == nil {
		r.sums = make([]uint64, min(len(t.Totals), len(r.areas)))
	}
	for i := range min(len(t.Totals), len(r.sums)) {
		r.sums[i] += t.Totals[i]
		r.areas[i] += t.Totals[i] * uint64(t.Length)
	}
	if t.Length > 0 {
		for i := range r.peaks {
			v := t.Totals[i]
			if i != WinMem {
				v = v * 1000 / uint64(t.Length)
			}
			r.peaks[i] = max(r.peaks[i], v)
		}
	}
}

// close writes the minute that ends at now.
func (r *roller) close(now int64) {
	if r.length == 0 {
		return
	}
	// The end of a process is reported one tick late, so that what it used in
	// its last minute still counts.
	t := Tick{End: now, Length: r.length, Totals: r.totals(), Gone: r.gone}
	r.gone = nil
	span := uint64(max(1, now-r.begin))
	for i, u := range r.procs {
		u.advance(now)
		mem, swap := u.mem.area/span, u.swap.area/span
		if u.cpu|u.disk|u.net != 0 || differs(mem, u.mem.last) || differs(swap, u.swap.last) {
			if u.redefined {
				r.w.define(i, u.def)
				u.written, u.redefined = true, false
			}
			t.Entries = append(t.Entries, Entry{Index: i, CPU: u.cpu, Mem: mem, Swap: swap, Disk: u.disk, Net: u.net})
			u.mem.last, u.swap.last = mem, swap
		}
		u.cpu, u.disk, u.net, u.mem.area, u.swap.area = 0, 0, 0, 0, 0
		if u.ended {
			if u.written {
				r.gone = append(r.gone, i)
			}
			delete(r.procs, i)
		}
	}
	slices.SortFunc(t.Entries, func(a, b Entry) int { return cmp.Compare(a.Index, b.Index) })
	r.w.tick(&t)
	r.sums, r.peaks, r.areas, r.length, r.begin = nil, [4]uint64{}, [16]uint64{}, 0, now
}

// totals returns the sums and averages of the current minute; Windows gets its
// peaks as well.
func (r *roller) totals() []uint64 {
	t := r.sums
	for i := range t {
		if isLevel(len(t), i) {
			t[i] = r.areas[i] / uint64(r.length)
		}
	}
	switch len(t) {
	case numOldTotals:
		return append(t, r.peaks[:]...)
	case numWinTotals:
		busy := r.areas[WinDiskBusy] / uint64(r.length)
		return append(append(t[:rollupPeaks:rollupPeaks], r.peaks[:]...), busy)
	}
	return t
}
