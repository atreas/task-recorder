package history

import (
	"bufio"
	"encoding/binary"
	"io"
)

// Record kinds. A segment is a list of records, each with its length in front.
const (
	recDef  = 'D'
	recTick = 'T'
	recGPU  = 'G' // belongs to the tick behind it; versions before 1.2 skip it
)

const maxRecord = 16 << 20 // anything longer is damage

// An entry starts with its index, as the distance from the previous one, and
// five bits that say which values follow.
const entryBits = 5

type encoder struct{ buf []byte }

func (e *encoder) uint(v uint64)   { e.buf = binary.AppendUvarint(e.buf, v) }
func (e *encoder) string(s string) { e.uint(uint64(len(s))); e.buf = append(e.buf, s...) }

// decoder reads values until one does not fit; from then on bad is set and
// every value is zero.
type decoder struct {
	buf []byte
	bad bool
}

func (d *decoder) fail() { d.bad, d.buf = true, nil }

func (d *decoder) uint() uint64 {
	v, n := binary.Uvarint(d.buf)
	if n <= 0 {
		d.fail()
		return 0
	}
	d.buf = d.buf[n:]
	return v
}

func (d *decoder) string() string {
	n := d.uint()
	if n > uint64(len(d.buf)) {
		d.fail()
		return ""
	}
	s := string(d.buf[:n])
	d.buf = d.buf[n:]
	return s
}

// writer encodes the records of one segment.
type writer struct {
	w       *bufio.Writer
	rec     encoder
	size    []byte
	lastEnd int64
}

func newWriter(w io.Writer) *writer { return &writer{w: bufio.NewWriterSize(w, 32<<10)} }

func (w *writer) flush() error { return w.w.Flush() }

// put writes the record in w.rec. bufio.Writer keeps the first error, which
// flush returns from then on.
func (w *writer) put() {
	w.size = binary.AppendUvarint(w.size[:0], uint64(len(w.rec.buf)))
	w.w.Write(w.size)
	w.w.Write(w.rec.buf)
}

func (w *writer) define(index int, d *Def) {
	w.rec.buf = append(w.rec.buf[:0], recDef)
	for _, v := range [...]uint64{uint64(index), uint64(d.PID), uint64(d.PPID), uint64(d.Start)} {
		w.rec.uint(v)
	}
	for _, s := range [...]string{d.Name, d.Program, d.Cmd, d.Cwd, d.Owner, d.OwnerName, d.Chain, d.Exe} {
		w.rec.string(s)
	}
	w.rec.uint(d.StartID)
	w.put()
}

// gpu writes the GPU's part of t. It has a record of its own, because few
// processes use the GPU, and so that older versions can read the rest.
func (w *writer) gpu(t *Tick) {
	w.rec.buf = append(w.rec.buf[:0], recGPU)
	w.rec.uint(t.GPU.Used)
	w.rec.uint(t.GPU.Peak)
	last := 0
	for i := range t.Entries { // up to the end of the record
		if e := &t.Entries[i]; e.GPU != 0 {
			w.rec.uint(uint64(e.Index - last))
			w.rec.uint(e.GPU)
			last = e.Index
		}
	}
	w.put()
}

// tick writes t, whose entries must be sorted by index.
func (w *writer) tick(t *Tick) {
	if t.GPU.Known {
		w.gpu(t)
	}
	w.rec.buf = append(w.rec.buf[:0], recTick)
	w.rec.uint(uint64(max(0, t.End-w.lastEnd)))
	w.lastEnd = max(w.lastEnd, t.End)
	w.rec.uint(uint64(t.Length))
	w.rec.uint(uint64(len(t.Totals)))
	for _, v := range t.Totals {
		w.rec.uint(v)
	}
	w.rec.uint(uint64(len(t.Entries)))
	last := 0
	for i := range t.Entries {
		e := &t.Entries[i]
		values := [entryBits]uint64{e.CPU, e.Mem, e.Swap, e.Disk, e.Net}
		var present uint64
		for bit, v := range values {
			if v != 0 {
				present |= 1 << bit
			}
		}
		w.rec.uint(uint64(e.Index-last)<<entryBits | present)
		last = e.Index
		for _, v := range values {
			if v != 0 {
				w.rec.uint(v)
			}
		}
	}
	w.rec.uint(uint64(len(t.Gone)))
	for _, g := range t.Gone {
		w.rec.uint(uint64(g))
	}
	for _, x := range t.Short { // up to the end of the record
		w.rec.uint(uint64(x.Index))
		w.rec.uint(uint64(x.Length))
	}
	w.put()
}

// readSegment decodes records until the end or the first damaged one: a crash
// can leave a half-written tail, and everything before it is still good. The
// tick passed to onTick is only valid during the call.
func readSegment(r io.Reader, onDef func(int, *Def), onTick func(*Tick)) {
	br := bufio.NewReaderSize(r, 128<<10)
	var buf []byte
	var t Tick
	var gpu gpuPart
	for {
		n, err := binary.ReadUvarint(br)
		if err != nil || n > maxRecord {
			return
		}
		if uint64(cap(buf)) < n {
			buf = make([]byte, n*2)
		}
		buf = buf[:n]
		if _, err := io.ReadFull(br, buf); err != nil {
			return
		}
		if n == 0 {
			continue
		}
		d := decoder{buf: buf[1:]}
		switch buf[0] {
		case recDef:
			index, def := d.def()
			if d.bad {
				return
			}
			onDef(index, def)
		case recGPU:
			if d.gpu(&gpu); d.bad {
				return
			}
		case recTick:
			if d.tick(&t); d.bad {
				return
			}
			gpu.moveTo(&t)
			onTick(&t)
		}
	}
}

func (d *decoder) def() (int, *Def) {
	index := int(d.uint())
	x := &Def{PID: uint32(d.uint()), PPID: uint32(d.uint()), Start: int64(d.uint())}
	for _, s := range [...]*string{&x.Name, &x.Program, &x.Cmd, &x.Cwd, &x.Owner, &x.OwnerName, &x.Chain, &x.Exe} {
		*s = d.string()
	}
	if len(d.buf) > 0 { // older files do not have it
		x.StartID = d.uint()
	}
	return index, x
}

// gpuPart is what a GPU record says about the tick behind it.
type gpuPart struct {
	load GPULoad
	used []Entry // with nothing but Index and GPU
}

func (d *decoder) gpu(g *gpuPart) {
	g.load = GPULoad{Known: true, Used: d.uint(), Peak: d.uint()}
	g.used = g.used[:0]
	index := 0
	for len(d.buf) > 0 {
		index += int(d.uint())
		g.used = append(g.used, Entry{Index: index, GPU: d.uint()})
	}
}

// moveTo completes a tick. Both lists are sorted by index.
func (g *gpuPart) moveTo(t *Tick) {
	t.GPU = g.load
	i := 0
	for _, u := range g.used {
		for i < len(t.Entries) && t.Entries[i].Index < u.Index {
			i++
		}
		if i < len(t.Entries) && t.Entries[i].Index == u.Index {
			t.Entries[i].GPU = u.GPU
		}
	}
	g.load, g.used = GPULoad{}, g.used[:0]
}

// tick reads into t, whose End still holds the previous tick's.
func (d *decoder) tick(t *Tick) {
	t.End += int64(d.uint())
	t.Length = int64(d.uint())
	t.Totals, t.Entries, t.Gone, t.Short = t.Totals[:0], t.Entries[:0], t.Gone[:0], t.Short[:0]
	for k := d.uint(); k > 0 && !d.bad; k-- {
		t.Totals = append(t.Totals, d.uint())
	}
	index := 0
	for k := d.uint(); k > 0 && !d.bad; k-- {
		head := d.uint()
		index += int(head >> entryBits)
		e := Entry{Index: index}
		for bit, v := range [entryBits]*uint64{&e.CPU, &e.Mem, &e.Swap, &e.Disk, &e.Net} {
			if head&(1<<bit) != 0 {
				*v = d.uint()
			}
		}
		t.Entries = append(t.Entries, e)
	}
	for k := d.uint(); k > 0 && !d.bad; k-- {
		t.Gone = append(t.Gone, int(d.uint()))
	}
	for len(d.buf) > 0 {
		t.Short = append(t.Short, Ran{int(d.uint()), int64(d.uint())})
	}
}
