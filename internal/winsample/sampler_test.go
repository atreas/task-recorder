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

func TestMachine(t *testing.T) {
	s := New()
	s.Sample(1000)
	time.Sleep(300 * time.Millisecond)
	s.Sample(300)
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
	s.Sample(1000)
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

func TestLoadOfEachThread(t *testing.T) {
	s := New()
	s.Sample(1000)
	if s.Threads() != nil {
		t.Error("threads are measured although nobody asked")
	}
	s.WatchThreads(true)
	s.Sample(1000)
	busyUntil := time.Now().Add(400 * time.Millisecond)
	go func() {
		for time.Now().Before(busyUntil) {
		}
	}()
	time.Sleep(420 * time.Millisecond)
	totals, _ := s.Sample(420)
	loads := s.Threads()
	if len(loads) != runtime.NumCPU() {
		t.Fatalf("%d threads, want %d: %v", len(loads), runtime.NumCPU(), loads)
	}
	sum := 0
	for _, x := range loads {
		if x < 0 || x > 100 {
			t.Errorf("unlikely load: %v", loads)
		}
		sum += x
	}
	machine := float64(totals[history.WinCPU]) / 420_000 * 100 / float64(totals[history.WinThreads])
	if mean := float64(sum) / float64(len(loads)); mean == 0 || math.Abs(mean-machine) > 12 {
		t.Errorf("threads average %.1f %%, the machine %.1f %%", mean, machine)
	}
	s.WatchThreads(false)
	s.Sample(1000)
	if s.Threads() != nil {
		t.Error("threads are still measured")
	}
}

func BenchmarkSample(b *testing.B) {
	s := New()
	for b.Loop() {
		s.Sample(1000)
	}
}

func BenchmarkMachine(b *testing.B) {
	s := New()
	s.Sample(1000)
	for b.Loop() {
		s.Machine()
	}
}
