package history

import (
	"bytes"
	"errors"
	"fmt"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"
)

const tickLength = 2000

func byOwner(source string, d *Def) string { return source + "|" + d.Owner }

func open(t *testing.T, dir string) *Store {
	t.Helper()
	s, err := Open(dir, func(err error) { t.Error(err) })
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// machine makes up random activity and adds up what every owner really used.
type machine struct {
	r     *rand.Rand
	live  map[uint32]*Tracked
	pid   uint32
	truth map[string]*[NumMetrics]float64
}

func newMachine() *machine {
	return &machine{r: rand.New(rand.NewPCG(1, 2)), live: map[uint32]*Tracked{}, pid: 100, truth: map[string]*[NumMetrics]float64{}}
}

func (m *machine) all(yield func(*Tracked) bool) {
	for _, p := range m.live {
		if !yield(p) {
			return
		}
	}
}

func (m *machine) memory() uint64 { return 4096 + uint64(m.r.IntN(900_000)) }

func (m *machine) step(now int64) (changed, gone []*Tracked) {
	for len(m.live) < 40 || m.r.IntN(5) == 0 {
		m.pid++
		m.live[m.pid] = &Tracked{Mem: m.memory(), Def: Def{PID: m.pid, Start: now, Name: fmt.Sprint("p", m.pid), Owner: fmt.Sprint("own", m.pid%7)}}
	}
	for pid, p := range m.live {
		if m.r.IntN(200) == 0 {
			gone = append(gone, p)
			delete(m.live, pid)
			continue
		}
		if m.r.IntN(3) == 0 {
			p.PendCPU, p.PendDisk, p.PendNet = uint64(m.r.IntN(2_000_000)), uint64(m.r.IntN(5_000_000)), uint64(m.r.IntN(900_000))
			p.PendGPU = uint64(max(0, m.r.IntN(4_000_000)-2_000_000)) // most programs do not use it
		}
		if m.r.IntN(10) == 0 {
			p.Mem = m.memory()
		}
		sum := m.truth[p.Owner]
		if sum == nil {
			sum = &[NumMetrics]float64{}
			m.truth[p.Owner] = sum
		}
		for i, x := range [...]uint64{CPU: p.PendCPU, Mem: p.Mem * tickLength, Disk: p.PendDisk, Net: p.PendNet, GPU: p.PendGPU, Count: tickLength} {
			sum[i] += float64(x)
		}
		if p.PendCPU|p.PendDisk|p.PendNet|p.PendGPU != 0 || p.Mem != p.sentMem {
			changed = append(changed, p)
		}
	}
	return changed, gone
}

func (m *machine) record(s *Store, start int64, ticks int) {
	for i := range ticks {
		now := start + int64(i+1)*tickLength
		changed, gone := m.step(now)
		s.Append(Windows, &Tick{End: now, Length: tickLength, Totals: []uint64{5_000_000, 9 << 20, 1000, 2000, 64 << 20, 32, 0}, GPU: GPULoad{Known: true, Used: 700_000}}, changed, gone, m.all)
	}
}

func (m *machine) check(t *testing.T, s *Store, from, step int64, n int, tolerance float64) {
	t.Helper()
	a := NewAggregate(from, step, n, byOwner)
	a.Read(s)
	for owner, want := range m.truth {
		g := a.Groups[Windows+"|"+owner]
		if g == nil {
			t.Fatalf("%s is missing", owner)
		}
		for _, metric := range []Metric{CPU, Mem, Disk, Net, GPU, Count} {
			sum := 0.0
			for _, x := range g.Values[metric] {
				sum += float64(x)
			}
			if off := sum/want[metric] - 1; math.Abs(off) > tolerance {
				t.Errorf("%s, metric %d, step %d: got %.0f, want %.0f (%.3f%%)", owner, metric, step, sum, want[metric], off*100)
			}
		}
	}
	var cpu, gpu, length float64
	for i := range n {
		cpu += a.Win[CPU][i]
		gpu += a.Win[GPU][i]
		if a.GPULength[i] != a.Length[Windows][i] {
			t.Errorf("step %d: the GPU is known for %.0f of %.0f ms", i, a.GPULength[i], a.Length[Windows][i])
		}
		length += a.Length[Windows][i]
	}
	if length == 0 || math.Abs(cpu/length-2500) > 1 || math.Abs(gpu/length-350) > 1 {
		t.Errorf("machine total at step %d: CPU %.2f, GPU %.2f", step, cpu/length, gpu/length)
	}
}

func TestHistoryKeepsEveryAmount(t *testing.T) {
	s := open(t, t.TempDir())
	start := (time.Now().UnixMilli()/segmentLength - 6) * segmentLength
	m := newMachine()
	m.record(s, start, 4000) // more than two hours, so segments rotate
	m.check(t, s, start, 12_000, 700, 0.0001)
	s.Close()
	full, _ := filepath.Glob(filepath.Join(s.dir, "*"+fullSuffix))
	if len(full) != 3 {
		t.Fatalf("got %d finished segments, want 3", len(full))
	}
	m.check(t, s, start, 12_000, 700, 0.0001)
	m.check(t, s, start, 240_000, 40, 0.03) // the one-minute copies average memory
	for _, f := range full {
		os.Remove(f)
	}
	m.check(t, s, start, 12_000, 700, 0.03) // falls back to them
}

func TestNothingIsMissedWhileAFileIsFinished(t *testing.T) {
	s := open(t, t.TempDir())
	newMachine().record(s, time.Now().UnixMilli()-segmentLength, 100)
	s.flush()
	listed := list(s.dir)
	s.Close()
	if len(listed) != 1 || listed[0].end != 0 {
		t.Fatalf("got %+v", listed)
	}
	in, err := NewAggregate(1, 1000, 1, byOwner).open(s.dir, &listed[0])
	if err != nil {
		t.Fatal(err)
	}
	in.Close()
}

func TestCrashTailIsRecovered(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	newMachine().record(s, time.Now().UnixMilli()-segmentLength, 300)
	s.flush()
	g := s.live[Windows]
	data, err := os.ReadFile(g.path)
	if err := errors.Join(err, g.file.Close(), os.WriteFile(g.path, data[:len(data)-37], 0o600)); err != nil { // cut mid-record
		t.Fatal(err)
	}
	files := list(open(t, dir).dir)
	if len(files) != 2 || files[0].end == 0 || files[1].end == 0 {
		t.Fatalf("not finished: %+v", files)
	}
	for _, f := range files {
		r, err := f.open()
		if err != nil {
			t.Fatal(err)
		}
		ticks, want := 0, 298
		if f.minute {
			want = 9
		}
		readSegment(r, func(int, *Def) {}, func(*Tick) { ticks++ })
		r.Close()
		if ticks < want {
			t.Errorf("%s: only %d ticks survived", filepath.Base(f.path), ticks)
		}
	}
}

// A full disk, or someone else who reads the file, can get in the way.
func TestLeftoversAreFinishedLater(t *testing.T) {
	s := open(t, t.TempDir())
	now := time.Now().UnixMilli()
	left := segmentID{"Left_over", now - 3*segmentLength}.livePath(s.dir)
	var raw bytes.Buffer
	w := newWriter(&raw)
	w.tick(&Tick{End: now - 2*segmentLength, Length: 1000})
	if err := errors.Join(w.flush(), os.WriteFile(left, raw.Bytes(), 0o600)); err != nil {
		t.Fatal(err)
	}
	newMachine().record(s, now-2*segmentLength, 2000) // the segment is rotated once
	s.Close()
	if _, err := os.Stat(left); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("it is still there: %v", err)
	}
	if files := list(s.dir); files[0].source != "Left_over" || files[0].end == 0 {
		t.Errorf("not finished: %+v", files)
	}
}

func nobody(func(*Tracked) bool) {}

// Someone locks the file, or the disk is full for a moment.
func TestAFailedWriteOnlyCostsAFewSeconds(t *testing.T) {
	var failed []error
	s, err := Open(t.TempDir(), func(err error) { failed = append(failed, err) })
	if err != nil {
		t.Fatal(err)
	}
	const ticks, broken = 60, 20
	start := (time.Now().UnixMilli()/segmentLength - 2) * segmentLength
	for i := range ticks {
		if i == broken {
			s.live[Windows].file.Close()
		}
		s.Append(Windows, &Tick{End: start + int64(i+1)*tickLength, Length: tickLength}, nil, nil, nobody)
	}
	s.Close()
	a := NewAggregate(start, ticks*tickLength, 1, byOwner)
	a.Read(s)
	if lost := ticks - int(a.Length[Windows][0])/tickLength; lost > flushEvery {
		t.Errorf("%d ticks are missing", lost)
	}
	if len(failed) != 1 {
		t.Errorf("reported %q", failed)
	}
}

// A distro that is used once must not leave a file that is never finished, and
// so never too old.
func TestSourcesThatEndedAreFinishedToo(t *testing.T) {
	s := open(t, t.TempDir())
	defer s.Close()
	start := (time.Now().UnixMilli()/segmentLength - 3) * segmentLength
	s.Append("Ubuntu", &Tick{End: start + tickLength, Length: tickLength}, nil, nil, nobody)
	for i := range segmentLength / minute {
		s.Append(Windows, &Tick{End: start + (i+1)*minute, Length: tickLength}, nil, nil, nobody)
	}
	s.pending.Wait()
	for _, f := range list(s.dir) {
		if f.source == "Ubuntu" && f.end == 0 {
			t.Error("it is still open after an hour")
		}
	}
}

// While WSL is overloaded, its samples can arrive minutes late.
func TestALateSourceDoesNotDisturbTheOthers(t *testing.T) {
	s := open(t, t.TempDir())
	now := time.Now().UnixMilli()
	for i := range int64(10) {
		s.Append(Windows, &Tick{End: now + i*tickLength, Length: tickLength}, nil, nil, nobody)
		s.Append("Ubuntu", &Tick{End: now + i*tickLength - 5*minute, Length: tickLength}, nil, nil, nobody)
	}
	if files := list(s.dir); len(files) != 2 {
		t.Errorf("there are %d files, want one for each source", len(files))
	}
	s.Close()
}

func TestAWrongClockDeletesNothing(t *testing.T) {
	const hour, day = 60, 24 * 60
	type stretch struct {
		start, length int64 // in minutes, from now
		kept          bool
	}
	now := time.Now().UnixMilli()
	for name, runs := range map[string][][]stretch{ // of the recorder; the clock jumps between two stretches
		"set ahead twice":            {{{-20 * day, 3 * hour, true}, {-19 * day, 1, true}, {-11 * day, 10, true}}, {{-20*day + 4*hour, 10, true}}},
		"behind at the start":        {{{30 * day, 3 * hour, true}}, {{-20, 10, true}}},
		"a moment after a holiday":   {{{-20 * day, 3 * hour, true}}, {{-10 * day, 45, true}}},
		"an hour after a holiday":    {{{-20 * day, 3 * hour, false}}, {{-10 * day, 45, true}}, {{-9 * day, 15, true}}},
		"a long day after a holiday": {{{-20 * day, 3 * hour, false}}, {{-10 * day, 8 * hour, true}}},
	} {
		dir := t.TempDir()
		for _, run := range runs {
			s := open(t, dir)
			for _, x := range run {
				for i := range x.length {
					s.Append(Windows, &Tick{End: now + (x.start+i+1)*minute, Length: minute}, nil, nil, nobody)
				}
				s.pending.Wait()
			}
			s.Close()
		}
		for _, x := range slices.Concat(runs...) {
			var left int64
			for _, f := range list(dir) {
				if from := now + x.start*minute; f.minute && from <= f.start && f.end <= from+x.length*minute {
					left += (f.end - f.start) / minute
				}
			}
			if x.kept && left != x.length || !x.kept && left != 0 {
				t.Errorf("%s: %d of %d minutes are left", name, left, x.length)
			}
		}
	}
}

func TestLastHour(t *testing.T) {
	const hour, day = 60 * minute, 24 * 60 * minute
	const now = 100 * day
	type piece struct {
		source         string
		start, minutes int64 // the start is relative to now
	}
	for name, c := range map[string]struct {
		pieces []piece
		want   int64 // relative to now
	}{
		"nothing":                     {nil, -now},
		"less than an hour":           {[]piece{{"a", -2 * hour, 59}}, -now},
		"in one piece":                {[]piece{{"a", -9 * hour, 60}, {"a", -2 * hour, 60}}, -2 * hour},
		"in three pieces":             {[]piece{{"a", -9 * hour, 60}, {"a", -5 * hour, 20}, {"a", -3 * hour, 20}, {"a", -hour, 20}}, -5 * hour},
		"not by adding up sources":    {[]piece{{"a", -9 * hour, 60}, {"a", -hour, 40}, {"b", -hour, 40}}, -9 * hour},
		"not held back by old source": {[]piece{{"b", -30 * day, 60}, {"a", -2 * hour, 60}}, -2 * hour},
		"not in the future":           {[]piece{{"a", -9 * hour, 60}, {"a", day, 60}}, -9 * hour},
	} {
		var files []file
		for _, p := range c.pieces {
			f := file{source: p.source, start: now + p.start, end: now + p.start + p.minutes*minute}
			copied := f
			copied.minute = true
			files = append(files, f, copied)
		}
		if got := lastHour(files, now) - now; got != c.want {
			t.Errorf("%s: %d hours, want %d", name, got/hour, c.want/hour)
		}
	}
}

func TestLeftoverLiveFileIsNotCountedTwice(t *testing.T) {
	s := open(t, t.TempDir())
	start := (time.Now().UnixMilli()/segmentLength - 2) * segmentLength
	m := newMachine()
	m.record(s, start, 300)
	s.flush()
	live := s.live[Windows].path
	data, err := os.ReadFile(live)
	if err != nil {
		t.Fatal(err)
	}
	s.Close()
	if err := os.WriteFile(live, data, 0o600); err != nil {
		t.Fatal(err)
	}
	m.check(t, s, start, 12_000, 60, 0.0001)
	s.tidy()
	if _, err := os.Stat(live); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("it was not removed later: %v", err)
	}
}

func TestPruneDropsOldAndOversize(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	add := func(age time.Duration, suffix string, size int) string {
		end := now.Add(-age).UnixMilli()
		p := filepath.Join(dir, fmt.Sprintf("%s_%d_%d%s", Windows, end-segmentLength, end, suffix))
		if err := os.WriteFile(p, make([]byte, size), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	const day = 24 * time.Hour
	old, big := add(10*day, minuteSuffix, 10), add(2*day, fullSuffix, 900)
	small, fresh := add(2*day, minuteSuffix, 100), add(time.Hour, fullSuffix, 500)
	s := open(t, dir)
	s.maxBytes = 700
	s.prune()
	for p, want := range map[string]bool{old: false, big: false, small: true, fresh: true} {
		if _, err := os.Stat(p); (err == nil) != want {
			t.Errorf("%s: kept is %v, want %v", filepath.Base(p), err == nil, want)
		}
	}
}

// A tick longer than a step must be shared out, not leave holes.
func TestLongTicksAreSharedOut(t *testing.T) {
	near := func(a, b part) bool { return a.step == b.step && math.Abs(a.share-b.share) < .001 }
	for name, c := range map[string]struct {
		step, end, length int64
		want              []part
	}{
		"longer than a step":  {1000, 12_500, 3000, []part{{0, 1. / 3}, {1, 1. / 3}, {2, .5 / 3}}},
		"a minute":            {15_000, 70_000, 60_000, []part{{0, .25}, {1, .25}, {2, .25}, {3, .25}}},
		"short":               {60_000, 12_500, 3000, []part{{0, 1}}},
		"ends with the step":  {5000, 15_000, 2000, []part{{0, 1}}},
		"before the start":    {1000, 9000, 8000, nil},
		"short, before it":    {60_000, 9000, 2000, nil},
		"after the last step": {1000, 90_000, 2000, nil},
	} {
		a := NewAggregate(10_000, c.step, 6, byOwner)
		if got := a.split(nil, &Tick{End: c.end, Length: c.length}); !slices.EqualFunc(got, c.want, near) {
			t.Errorf("%s: got %+v, want %+v", name, got, c.want)
		}
	}
}

func TestTotalsSurviveRollup(t *testing.T) {
	const distro = "Ubuntu"
	s := open(t, t.TempDir())
	start := (time.Now().UnixMilli()/minute - 30) * minute
	for i := range 90 {
		busy, swap := uint64(2000), uint64(100)
		if i >= 30 {
			busy, swap = 8000, 300
		}
		end := start + int64(i+1)*tickLength
		gpu := GPULoad{Known: i < 60, Used: 100 * busy} // no more counters after two minutes
		s.Append(Windows, &Tick{End: end, Length: tickLength, Totals: []uint64{1000, 5000, 3_000_000, 0, 64 << 20, 32, busy}, GPU: gpu}, nil, nil, nobody)
		vm := &Tick{End: end, Length: tickLength}
		if i%2 == 0 { // for the other half another distro reports
			vm.Totals = []uint64{7000, 4096, 0, 0, 8192, 32, swap, 1024, 0}
		}
		s.Append(distro, vm, nil, nil, nobody)
	}
	check := func(form string) {
		a := NewAggregate(start, minute, 3, byOwner)
		a.Read(s)
		for i := range 3 {
			busy, swap := 8000., 300.
			if i == 0 {
				busy, swap = 2000, 100
			}
			gpu, known := busy*100/2, float64(minute) // µs/s
			if i == 2 {
				gpu, known = 0, 0
			}
			for what, c := range map[string][2]float64{
				"disk busy":     {a.Busy[i] / a.Length[Windows][i], busy},
				"disk peak":     {a.WinPeak[Disk][i], 1_500_000},
				"GPU":           {a.Win[GPU][i] / 60, gpu},
				"GPU peak":      {a.WinPeak[GPU][i], gpu},
				"GPU is known":  {a.GPULength[i], known},
				"memory":        {a.Win[Mem][i] / a.Length[Windows][i], 5000},
				"WSL CPU":       {a.VM[VMCPU][i], 15 * 7000},
				"WSL swap":      {a.VM[VMSwap][i] / a.VMLength[i], swap},
				"WSL installed": {a.VM[VMMemTotal][i] / a.VMLength[i], 8192},
			} {
				if c[0] != c[1] {
					t.Errorf("%s, minute %d, %s: %.0f, want %.0f", form, i, what, c[0], c[1])
				}
			}
		}
	}
	check("live")
	s.Close()
	check("rolled up")
}

func TestRecordsRoundTrip(t *testing.T) {
	def := &Def{PID: 7, PPID: 1, Start: 1_700_000_000_000, StartID: 1<<63 | 99, Name: "node", Program: "Node: vite", Cmd: "node vite.js — dev", Cwd: "/home/demo",
		Owner: "p:shop", OwnerName: "shop", Chain: "bash › npm", Exe: "/usr/bin/node"}
	tick := &Tick{End: 1_700_000_060_000, Length: 60_000, Totals: []uint64{1, 0, 1 << 50}, GPU: GPULoad{Known: true, Used: 9, Peak: 8},
		Entries: []Entry{{Index: 1, CPU: 5}, {Index: 4, CPU: 1, GPU: 3}, {Index: 900, Mem: 4096, Net: 1, GPU: 1 << 40}},
		Gone:    []int{3}, Short: []Ran{{Index: 1, Length: 1500}, {Index: 900}}}
	var file bytes.Buffer
	w := newWriter(&file)
	w.define(5, def)
	w.tick(tick)
	w.rec.buf = append(w.rec.buf[:0], 'Z') // a kind that this version does not know
	w.put()
	w.tick(&Tick{End: tick.End + 1, Entries: []Entry{{Index: 4, CPU: 1}}}) // the GPU was not measured
	if err := w.flush(); err != nil {
		t.Fatal(err)
	}
	ticks := 0
	readSegment(&file, func(i int, got *Def) {
		if i != 5 || *got != *def {
			t.Errorf("number %d: %+v", i, got)
		}
	}, func(got *Tick) {
		if ticks++; ticks == 1 && !reflect.DeepEqual(got, tick) {
			t.Errorf("%+v\nwant %+v", got, tick)
		}
		if ticks == 2 && (got.GPU != GPULoad{} || got.Entries[0].GPU != 0) {
			t.Errorf("this tick has the GPU of the one before: %+v", got)
		}
	})
	if ticks != 2 {
		t.Errorf("%d ticks, want 2", ticks)
	}

	// Files from before StartID and Short existed end earlier.
	w.define(5, &Def{PID: 7, Exe: "x"})
	old := decoder{buf: w.rec.buf[1 : len(w.rec.buf)-1]}
	if _, got := old.def(); old.bad || got.PID != 7 || got.Exe != "x" {
		t.Errorf("an old definition: %+v, bad %v", got, old.bad)
	}
}

// A version that knows nothing about the GPU finds everything else where it has
// always been: that part is in a record of its own.
func TestOlderVersionsCanReadTheRest(t *testing.T) {
	records := func(gpu GPULoad, used uint64) []byte {
		var file bytes.Buffer
		w := newWriter(&file)
		w.tick(&Tick{End: 5000, Length: 2000, Totals: []uint64{1, 2}, GPU: gpu, Entries: []Entry{{Index: 3, CPU: 5, GPU: used}}})
		if err := w.flush(); err != nil {
			t.Fatal(err)
		}
		return file.Bytes()
	}
	with, without := records(GPULoad{Known: true, Used: 7}, 6), records(GPULoad{}, 0)
	size := int(with[0])
	if with[1] != recGPU || !bytes.Equal(with[1+size:], without) {
		t.Errorf("% x\nshould be a GPU record, and then % x", with, without)
	}
}

func TestFileNames(t *testing.T) {
	for name, want := range map[string]string{
		"@win_1_2.raw.gz": Windows, "@win_1_2.min.gz": Windows, "@win_1_live.seg": Windows, "My_Distro-1.0_1_2.raw.gz": "My_Distro-1.0", "a_1_2_3.raw.gz": "a_1",
		"@win_1_2.raw.gz.tmp": "", "@win_x_2.raw.gz": "", "settings.json": "", "@win_1_live.seg.gz": "", "a_1.raw.gz": "", "a b_1_2.raw.gz": "", "a_1_2": "",
	} {
		if f, _ := parseFile(name); f.source != want {
			t.Errorf("%s: got %q", name, f.source)
		}
	}
	s, err := Open(t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.begin(`..\evil`, 1); err == nil {
		t.Error("a file outside of the folder")
	}
}

// Damaged files must neither crash the reader nor make it allocate wildly.
func FuzzReadSegment(f *testing.F) {
	var good bytes.Buffer
	w := newWriter(&good)
	w.define(1, &Def{PID: 7, Name: "a", Owner: "n:a"})
	w.tick(&Tick{End: 90_000, Length: 2000, Totals: []uint64{1, 2, 3, 4, 5, 6, 7}, GPU: GPULoad{Known: true, Used: 5}, Entries: []Entry{{Index: 1, CPU: 5, Mem: 4096, GPU: 5}}})
	w.tick(&Tick{End: 190_000, Length: 2000, Totals: []uint64{1, 2, 3, 4, 5, 6, 7}, Gone: []int{1}})
	if err := w.flush(); err != nil {
		f.Fatal(err)
	}
	f.Add(good.Bytes())
	f.Fuzz(func(t *testing.T, raw []byte) {
		for _, source := range []string{Windows, "Ubuntu"} {
			if _, err := rollup(source, raw, &bytes.Buffer{}); err != nil {
				t.Fatal(err)
			}
		}
		a := NewAggregate(0, 60_000, 10, byOwner)
		r := &segmentReader{a: a, source: Windows, to: 600_000, length: make([]float64, 10), procs: map[int]*seen{}, member: map[*Group]bool{}}
		readSegment(bytes.NewReader(raw), r.define, r.tick)
	})
}
