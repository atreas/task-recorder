package history

import (
	"bytes"
	"errors"
	"fmt"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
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
	truth map[string]*[4]float64 // CPU, memory * ms, disk, network
}

func newMachine() *machine {
	return &machine{r: rand.New(rand.NewPCG(1, 2)), live: map[uint32]*Tracked{}, pid: 100, truth: map[string]*[4]float64{}}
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
		}
		if m.r.IntN(10) == 0 {
			p.Mem = m.memory()
		}
		sum := m.truth[p.Owner]
		if sum == nil {
			sum = &[4]float64{}
			m.truth[p.Owner] = sum
		}
		for i, x := range []uint64{p.PendCPU, p.Mem * tickLength, p.PendDisk, p.PendNet} {
			sum[i] += float64(x)
		}
		if p.PendCPU|p.PendDisk|p.PendNet != 0 || p.Mem != p.sentMem {
			changed = append(changed, p)
		}
	}
	return changed, gone
}

func (m *machine) record(s *Store, start int64, ticks int) {
	for i := range ticks {
		now := start + int64(i+1)*tickLength
		changed, gone := m.step(now)
		s.Append(Windows, &Tick{End: now, Length: tickLength, Totals: []uint64{5_000_000, 9 << 20, 1000, 2000, 64 << 20, 32, 0}}, changed, gone, m.all)
	}
}

func (m *machine) check(t *testing.T, s *Store, from, step int64, n int, tolerance float64) {
	t.Helper()
	a := NewAggregate(from, step, n, byOwner)
	a.Read(s)
	for owner, want := range m.truth {
		g := a.Groups["win|"+owner]
		if g == nil {
			t.Fatalf("%s is missing", owner)
		}
		for metric := range NumScored {
			sum := 0.0
			for _, x := range g.Values[metric] {
				sum += float64(x)
			}
			if off := sum/want[metric] - 1; math.Abs(off) > tolerance {
				t.Errorf("%s, metric %d, step %d: got %.0f, want %.0f (%.3f%%)", owner, metric, step, sum, want[metric], off*100)
			}
		}
	}
	var cpu, length float64
	for i := range n {
		cpu += a.Win[CPU][i]
		length += a.Length[Windows][i]
	}
	if length == 0 || math.Abs(cpu/length-2500) > 1 {
		t.Errorf("machine total at step %d: %.2f", step, cpu/length)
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

// While someone else reads a finished live file it cannot be removed.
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
	s.prune()
	if _, err := os.Stat(live); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("it was not removed later: %v", err)
	}
}

func TestPruneDropsOldAndOversize(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	now := time.Now()
	add := func(age time.Duration, suffix string, size int) string {
		end := now.Add(-age).UnixMilli()
		p := filepath.Join(dir, fmt.Sprintf("win_%d_%d%s", end-1000, end, suffix))
		if err := os.WriteFile(p, make([]byte, size), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	const day = 24 * time.Hour
	old, big := add(9*day, minuteSuffix, 10), add(2*day, fullSuffix, 900)
	small, fresh := add(2*day, minuteSuffix, 100), add(time.Hour, fullSuffix, 500)
	s.maxBytes = 700
	s.prune()
	for p, want := range map[string]bool{old: false, big: false, small: true, fresh: true} {
		if _, err := os.Stat(p); (err == nil) != want {
			t.Errorf("%s: kept is %v, want %v", filepath.Base(p), err == nil, want)
		}
	}
}

// A tick longer than a step must be shared out, not leave holes.
func TestTicksSpreadOverShortSteps(t *testing.T) {
	a := NewAggregate(10_000, 1000, 6, byOwner)
	got := a.spread(nil, 9_500, 12_500)
	want := []part{{0, 1. / 3}, {1, 1. / 3}, {2, .5 / 3}}
	if !slices.EqualFunc(got, want, func(a, b part) bool { return a.step == b.step && math.Abs(a.share-b.share) < .001 }) {
		t.Errorf("got %+v, want %+v", got, want)
	}
	if p := a.spread(nil, 1000, 9000); len(p) != 0 {
		t.Errorf("outside the view: %+v", p)
	}
}

func TestBusyTimeSurvivesRollup(t *testing.T) {
	s := open(t, t.TempDir())
	start := (time.Now().UnixMilli()/minute - 30) * minute
	for i := range 90 {
		busy := uint64(2000)
		if i >= 30 {
			busy = 8000
		}
		s.Append(Windows, &Tick{End: start + int64(i+1)*tickLength, Length: tickLength, Totals: []uint64{1000, 5000, 3_000_000, 0, 64 << 20, 32, busy}}, nil, nil, newMachine().all)
	}
	check := func(form string) {
		a := NewAggregate(start, minute, 3, byOwner)
		a.Read(s)
		for i, want := range []float64{2000, 8000, 8000} {
			if got := a.Busy[i] / a.BusyLength[i]; got != want {
				t.Errorf("%s, minute %d: busy %.0f, want %.0f", form, i, got, want)
			}
			if got := a.WinPeak[Disk][i]; math.Abs(got-1_500_000) > 1000 {
				t.Errorf("%s, minute %d: disk peak %.0f", form, i, got)
			}
		}
	}
	check("live")
	s.Close()
	check("rolled up")
}

func TestFileNames(t *testing.T) {
	for name, want := range map[string]bool{
		"win_1_2.raw.gz": true, "win_1_2.min.gz": true, "win_1_live.seg": true, "My-Distro-1_1_2.raw.gz": true,
		"win_1_2.raw.gz.tmp": false, "win_x_2.raw.gz": false, "settings.json": false, "win_1_live.seg.gz": false, "a_1.raw.gz": false,
	} {
		if _, ok := parseFile(name); ok != want {
			t.Errorf("%s: got %v", name, ok)
		}
	}
	if got := SourceName(`../a b\c_d`); strings.ContainsAny(got, `/\ _`) {
		t.Errorf("unsafe name %q", got)
	}
}

// Damaged files must neither crash the reader nor make it allocate wildly.
func FuzzReadSegment(f *testing.F) {
	var good bytes.Buffer
	w := newWriter(&good)
	w.define(1, &Def{PID: 7, Name: "a", Owner: "n:a"})
	w.tick(&Tick{End: 90_000, Length: 2000, Totals: []uint64{1, 2, 3, 4, 5, 6, 7}, Entries: []Entry{{Index: 1, CPU: 5, Mem: 4096}}})
	w.tick(&Tick{End: 190_000, Length: 2000, Totals: []uint64{1, 2, 3, 4, 5, 6, 7}, Gone: []int{1}})
	if err := w.flush(); err != nil {
		f.Fatal(err)
	}
	f.Add(good.Bytes())
	f.Fuzz(func(t *testing.T, raw []byte) {
		if _, err := rollup(raw, &bytes.Buffer{}); err != nil {
			t.Fatal(err)
		}
		a := NewAggregate(0, 60_000, 10, byOwner)
		r := &segmentReader{a: a, source: Windows, to: 600_000, length: make([]float64, 10), procs: map[int]*seen{}, member: map[*Group]bool{}}
		readSegment(bytes.NewReader(raw), r.define, r.tick)
	})
}
