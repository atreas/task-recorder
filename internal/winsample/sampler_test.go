//go:build windows

package winsample

import (
	"math"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"
	"unsafe"

	"github.com/atreas/task-recorder/internal/history"
	"github.com/atreas/task-recorder/internal/session"
	"github.com/atreas/task-recorder/internal/winapi"
)

func TestFactor(t *testing.T) {
	for name, c := range map[string]struct{ utility, share, last, want float64 }{
		"above base clock":              {.587, .464, 1, 1.265},
		"never over 100 %":              {1.3, .95, 1, 1 / .95},
		"slowed down":                   {.10, .20, 1, .5},
		"no counter keeps the last one": {0, .5, 1.3, 1.3},
		"but not over 100 %":            {0, .9, 1.3, 1 / .9},
	} {
		if got := factor(c.utility, c.share, c.last); math.Abs(got-c.want) > .01 {
			t.Errorf("%s: got %.3f, want %.3f", name, got, c.want)
		}
	}
}

func TestAtMost(t *testing.T) {
	for _, x := range []struct{ us, want uint64 }{{1_500_000, 1_500_000}, {2_031_000, 2_000_000}} {
		if got := atMost(x.us, 1000, 2); got != x.want {
			t.Errorf("%d µs in a second on two threads became %d", x.us, got)
		}
	}
}

func TestThreadNames(t *testing.T) {
	for name, want := range map[string][2]int{"0,17": {0, 17}, "1,3": {1, 3}} {
		if g, n, ok := threadName(name); !ok || g != want[0] || n != want[1] {
			t.Errorf("%s: %d, %d, %v", name, g, n, ok)
		}
	}
	for _, name := range []string{"_Total", "0,_Total", ""} {
		if _, _, ok := threadName(name); ok {
			t.Errorf("%q is a total", name)
		}
	}
}

// The layouts of Windows structures are written out here, so check them.
func TestLayouts(t *testing.T) {
	var p systemProcess
	for name, c := range map[string][2]uintptr{
		"created": {unsafe.Offsetof(p.created), 32}, "name": {unsafe.Offsetof(p.name), 64}, "pid": {unsafe.Offsetof(p.pid), 80},
		"session": {unsafe.Offsetof(p.session), 100}, "read": {unsafe.Offsetof(p.read), 232},
		"memory": {unsafe.Sizeof(memoryStatusEx{}), 64}, "disk": {unsafe.Sizeof(diskPerformance{}), 88}, "counter": {unsafe.Sizeof(counterItem{}), 24},
	} {
		if c[0] != c[1] {
			t.Errorf("%s: %d, want %d", name, c[0], c[1])
		}
	}
}

func TestLength(t *testing.T) {
	s := New()
	started := time.Now()
	if x := s.Sample(time.Now()); x.Length != 0 || len(x.Fresh) == 0 || len(x.Totals) != history.WinDiskBusy+1 {
		t.Errorf("the first sample: %d ms, %d processes, totals %v", x.Length, len(x.Fresh), x.Totals)
	}
	time.Sleep(200 * time.Millisecond)
	x := s.Sample(time.Now())
	if passed := time.Since(started).Milliseconds(); x.Length < 190 || x.Length > passed+50 {
		t.Errorf("%d ms, but %d have passed", x.Length, passed)
	}
}

func TestDiskWork(t *testing.T) {
	const second, mb = 1e7, 1 << 20
	for name, c := range map[string]struct {
		before, after diskPerformance
		moved         uint64
		busy          float64
		read          int64
	}{
		"a new one":      {diskPerformance{}, diskPerformance{at: 9 * second, read: 5 * mb}, 0, 0, 0},
		"half busy":      {diskPerformance{at: second, read: 5 * mb}, diskPerformance{at: 3 * second, idle: second, read: 9 * mb, written: mb}, 5 * mb, .5, 2 << 10},
		"after a night":  {diskPerformance{at: second}, diskPerformance{at: 30_000 * second, idle: 2 * second}, 0, 0, 0},
		"counters reset": {diskPerformance{at: second, idle: second, read: 9 * mb}, diskPerformance{at: 3 * second}, 0, 0, 0},
	} {
		d := &disk{last: c.before}
		moved, busy := d.update(&c.after, 2000)
		if moved != c.moved || math.Abs(busy-c.busy) > .001 || d.Read != c.read {
			t.Errorf("%s: moved %d, busy %.3f, read %d KB/s", name, moved, busy, d.Read)
		}
	}
}

func TestLocalDrives(t *testing.T) {
	for path, want := range map[string]bool{os.Getenv("SystemRoot"): true, `\\server\share\x.exe`: false, `\Device\Mup\server\x.exe`: false, "": false} {
		if got := onLocalDrive(path); got != want {
			t.Errorf("%q: %v", path, got)
		}
	}
}

func TestMachine(t *testing.T) {
	s := New()
	s.Sample(time.Now())
	time.Sleep(300 * time.Millisecond)
	s.Sample(time.Now())
	m := s.Machine()
	// The figures are added up here so that Windows need not list all
	// processes twice. This is the call that would.
	var official struct {
		size                                                                            uint32
		commit, limit, peak, total, available, cache, kernel, paged, nonpaged, pageSize uintptr
		handles, processes, threads                                                     uint32
	}
	official.size = uint32(unsafe.Sizeof(official))
	winapi.Kernel32.NewProc("K32GetPerformanceInfo").Call(uintptr(unsafe.Pointer(&official)), uintptr(official.size))
	for name, c := range map[string]struct{ got, want, slack float64 }{
		"processes": {float64(m.Processes), float64(official.processes), 20},
		"threads":   {float64(m.Threads), float64(official.threads), 400},
		"handles":   {float64(m.Handles), float64(official.handles), 5000},
		"commit":    {float64(m.Commit), float64(official.commit*official.pageSize) / (1 << 20), 1500},
		"limit":     {float64(m.CommitMax), float64(official.limit*official.pageSize) / (1 << 20), 1},
	} {
		if math.Abs(c.got-c.want) > c.slack {
			t.Errorf("%s: %.0f, but Windows says %.0f", name, c.got, c.want)
		}
	}
	if m.Up <= 0 || m.Available <= 0 {
		t.Errorf("unlikely figures: %+v", m)
	}
	system := false
	for _, d := range m.Disks {
		system = system || strings.Contains(d.Name, os.Getenv("SystemDrive"))
		if d.Busy < 0 || d.Busy > 10_000 || d.Read < 0 || d.Write < 0 {
			t.Errorf("unlikely disk: %+v", d)
		}
	}
	if !system && os.Getenv("CI") == "" { // virtual machines may hide their disks
		t.Errorf("no disk holds the system drive: %+v", m.Disks)
	}
}

func TestThisProcess(t *testing.T) {
	t.Setenv(session.EnvVar, "")
	s := New()
	s.Sample(time.Now())
	p := s.Procs()[uint32(os.Getpid())]
	if p == nil {
		t.Fatal("not found")
	}
	exe, _ := os.Executable()
	cwd, _ := os.Getwd()
	if !strings.EqualFold(p.Exe, exe) || !strings.EqualFold(p.Cwd, cwd) || !strings.Contains(p.Cmd, "-test.") || p.Parent == nil || p.Mem == 0 {
		t.Errorf("exe %q, folder %q, command %q, parent %v, memory %d", p.Exe, p.Cwd, p.Cmd, p.Parent, p.Mem)
	}
}

// spin keeps one thread busy, so that an idle PC has something to measure.
func spin(d time.Duration) {
	for end := time.Now().Add(d); time.Now().Before(end); {
	}
}

func TestLoadOfEachThread(t *testing.T) {
	s := New()
	s.Sample(time.Now())
	spin(400 * time.Millisecond)
	x := s.Sample(time.Now())
	if len(x.Threads) != runtime.NumCPU() {
		t.Fatalf("%d threads, want %d: %v", len(x.Threads), runtime.NumCPU(), x.Threads)
	}
	sum := 0
	for _, load := range x.Threads {
		if load < 0 || load > 100 {
			t.Errorf("unlikely load: %v", x.Threads)
		}
		sum += load
	}
	machine := float64(x.Totals[history.WinCPU]) / float64(x.Length) / 1000 * 100 / float64(x.Totals[history.WinThreads])
	if mean := float64(sum) / float64(len(x.Threads)); mean == 0 || math.Abs(mean-machine) > 12 {
		t.Errorf("threads average %.1f %%, the machine %.1f %%", mean, machine)
	}
}

// Without the counters the plain busy time has to do.
func TestWithoutCounters(t *testing.T) {
	var q query
	pdhOpen.Call(0, 0, uintptr(unsafe.Pointer(&q)))
	for name, m := range map[string]cpuMeter{"none can be read": {factor: 1}, "this one is missing": {factor: 1, query: q}} {
		m.sample()
		spin(100 * time.Millisecond)
		if used, threads := m.sample(); used == 0 || threads != nil || m.factor != 1 || m.clock() != 0 {
			t.Errorf("%s: %d µs, threads %v, factor %v", name, used, threads, m.factor)
		}
	}
}

func BenchmarkSample(b *testing.B) {
	s := New()
	for b.Loop() {
		s.Sample(time.Now())
	}
}

func BenchmarkRefreshDisks(b *testing.B) {
	var d disks
	for b.Loop() {
		d.refresh()
	}
}

func BenchmarkMachine(b *testing.B) {
	s := New()
	s.Sample(time.Now())
	for b.Loop() {
		s.Machine()
	}
}
