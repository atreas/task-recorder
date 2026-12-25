//go:build windows

package recorder

import (
	"context"
	"math"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/atreas/task-recorder/internal/history"
	"github.com/atreas/task-recorder/internal/process"
)

func keysOf(rows []*row) (keys []string) {
	for _, x := range rows {
		keys = append(keys, x.Key)
	}
	return keys
}

// A window that opens wakes the recorder up, and then gets every tick once.
func TestLiveIsQuickFromTheStart(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, _ := newTest(t)
		stop, done := make(chan struct{}), make(chan struct{})
		go func() { r.Run(stop); close(done) }()
		time.Sleep(time.Hour + calm/4)
		opened := time.Now()
		var after int64
		for range 5 {
			x, err := r.live(t.Context(), liveRequest{after: after})
			if err != nil {
				t.Fatal(err)
			}
			if x.Table.Last <= after || len(x.Table.Win[history.CPU].values) != 1 {
				t.Errorf("tick %d came after %d", x.Table.Last, after)
			}
			after = x.Table.Last
		}
		if took := time.Since(opened); took > 4*lively {
			t.Errorf("five ticks took %v", took)
		}
		time.Sleep(attention + 2*calm)
		r.mu.Lock()
		if r.fast {
			t.Error("it goes on in a hurry, although no window is open")
		}
		r.mu.Unlock()
		close(stop)
		<-done
	})
}

func TestLiveGivesUp(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, pc := newTest(t)
		pc.silent = true
		if x, err := r.live(t.Context(), liveRequest{}); err == nil {
			t.Errorf("answer %+v without any sample", x)
		}
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if _, err := r.live(ctx, liveRequest{}); err != context.Canceled {
			t.Errorf("error %v", err)
		}
	})
}

// If the clock is set back, the next tick is older than the one before.
func TestLiveGoesOnWhenTheClockIsSetBack(t *testing.T) {
	r, _ := newTest(t)
	r.Step(boot)
	r.Step(boot.Add(seconds(1)))
	r.Step(boot.Add(-time.Hour))
	x, err := r.live(t.Context(), liveRequest{after: boot.Add(seconds(1)).UnixMilli()})
	if err != nil || x.Table.Last != boot.Add(-time.Hour).UnixMilli() {
		t.Errorf("answer %+v, %v", x, err)
	}
}

func TestProcessesKeepTheirRow(t *testing.T) {
	r, pc := newTest(t)
	busy, small := pc.start(20, "build.exe", 300), pc.start(24, "small.exe", 5)
	now := boot
	r.Step(now)
	keyOf := func(p *process.Proc) string { return processKey(p.Source, &p.Def) }
	step := func(after int64) (rows []*row) {
		t.Helper()
		now = now.Add(seconds(1))
		r.Step(now)
		x, err := r.live(t.Context(), liveRequest{after: after, group: "@win|" + busy.Owner})
		if err != nil {
			t.Fatal(err)
		}
		if x.Members.Total != len(pc.procs) {
			t.Errorf("%d processes, want %d", x.Members.Total, len(pc.procs))
		}
		rows = x.Members.Processes // in no particular order
		slices.SortFunc(rows, func(a, b *row) int { return strings.Compare(a.Key, b.Key) })
		return rows
	}
	busy.Owner, small.Owner = "n:build", "n:build"
	if rows := step(0); !slices.Equal(keysOf(rows), []string{keyOf(busy), keyOf(small)}) || !rows[0].Live || rows[0].particulars == nil || rows[0].PID != 20 {
		t.Errorf("rows %+v", keysOf(rows))
	}
	busy.Mem = 0 // it does nothing now, but it still runs
	if rows := step(r.last); !slices.Equal(keysOf(rows), []string{keyOf(busy), keyOf(small)}) || !rows[0].Live || rows[0].identity != nil {
		t.Errorf("rows %+v", keysOf(rows))
	}
	delete(pc.procs, busy.PID)
	if rows := step(r.last); !slices.Equal(keysOf(rows), []string{keyOf(small)}) {
		t.Errorf("rows %+v", keysOf(rows))
	}
	if len(r.seen.wantMembers) != 1 {
		t.Errorf("it remembers processes that have ended: %v", r.seen.wantMembers)
	}
}

func TestMembersFromTheHistory(t *testing.T) {
	r, pc := newTest(t)
	first, second := pc.start(20, "a.exe", 300), pc.start(24, "b.exe", 200)
	other := pc.start(28, "c.exe", 900)
	now := boot
	r.Step(now)
	first.Owner, second.Owner, other.Owner = "n:x", "n:x", "n:y"
	for _, p := range pc.procs {
		p.Redefine = true
	}
	now = now.Add(seconds(1))
	r.Step(now)
	delete(pc.procs, second.PID)
	x := r.members(span{now.Add(-seconds(1)).UnixMilli(), 1000, 1}, "", "@win|n:x")
	if x.Total != 2 || len(x.Processes) != 2 {
		t.Fatalf("answer %+v", x)
	}
	for _, p := range x.Processes {
		if p.Live != (p.PID == first.PID) || p.Values[history.Mem][0] < 200 {
			t.Errorf("PID %d: live %v, memory %v", p.PID, p.Live, p.Values[history.Mem])
		}
	}
}

func TestNoProcessDoesMoreThanThePC(t *testing.T) {
	r, pc := newTest(t)
	p := pc.start(20, "copy.exe", 100)
	r.Step(boot)
	p.Now.Disk = 50e6 // from the cache; the disks moved 1 MB
	r.Step(boot.Add(seconds(1)))
	x, err := r.live(t.Context(), liveRequest{group: "@win|" + p.Owner})
	if err != nil {
		t.Fatal(err)
	}
	if got := x.Members.Processes[0].Values[history.Disk][0]; got > 1000 {
		t.Errorf("%.0f KB/s", got)
	}
}

// An app shows the same numbers as its processes, wherever they are listed. All
// of them are scaled down here, because what they read came from the cache.
func TestAppsAndTheirProcessesAgree(t *testing.T) {
	const (
		small = 70 // more than get a row
		each  = 1e6
		large = 20e6
		moved = 1e6 / 1024 // KB/s, by the disks
	)
	r, pc := newTest(t)
	for i := range uint32(small) {
		pc.start(100+i, "small.exe", 5)
	}
	first, second := pc.start(20, "copy.exe", 100), pc.start(24, "copy.exe", 100)
	r.Step(boot)
	for _, p := range pc.procs {
		p.Owner, p.Redefine, p.Now.Disk = "n:small", true, each
		if p == first || p == second {
			p.Owner, p.Now.Disk = "n:copy", large
		}
		p.PendDisk = p.Now.Disk
	}
	now := boot.Add(seconds(1))
	r.Step(now)

	disk := func(rows []*row, key string) (sum float64) {
		for _, x := range rows {
			if key == "" || x.Key == key {
				sum += x.Values[history.Disk][0]
			}
		}
		return sum
	}
	const app = "@win|n:copy"
	process := processKey(first.Source, &first.Def)
	past := span{boot.UnixMilli(), 1000, 1}
	want := moved * large / (small*each + 2*large)
	for _, c := range []struct {
		mode  mode
		group string
		want  float64
	}{{"", app, 2 * want}, {byProcess, process, want}} {
		live, err := r.live(t.Context(), liveRequest{mode: c.mode, group: c.group})
		if err != nil {
			t.Fatal(err)
		}
		for name, got := range map[string]float64{
			"in the list":            disk(r.view(past, c.mode).Groups, c.group),
			"by its processes":       disk(r.members(past, c.mode, c.group).Processes, ""),
			"in the list, live":      disk(live.Table.Groups, c.group),
			"by its processes, live": disk(live.Members.Processes, ""),
			"everything in the list": disk(r.view(past, c.mode).Groups, "") * c.want / moved,
			"everything, live":       disk(live.Table.Groups, "") * c.want / moved,
		} {
			if math.Abs(got-c.want) > 1 {
				t.Errorf("%s %s: %.0f KB/s, want %.0f", c.group, name, got, c.want)
			}
		}
	}
}

func TestDescribe(t *testing.T) {
	r, pc := newTest(t)
	parent := pc.start(20, "shell.exe", 10)
	p := pc.start(24, "tool.exe", 10)
	p.Parent, p.TotalCPU, p.TotalIO, p.Threads = parent, 7e6, 3<<20, 5
	child := pc.start(28, "sub.exe", 10)
	child.Parent = p
	r.Step(boot)
	x := r.describe(processKey(p.Source, &p.Def))
	if x == nil || x.CPU != 7 || x.Moved != 3 || x.Threads != 5 || x.Children != 1 || x.Parent != parent.Program+" (PID 20)" {
		t.Errorf("%+v", x)
	}
	if x := r.describe("@win|9|9"); x != nil {
		t.Errorf("a process that is not there: %+v", x)
	}
}

// A small process that starts while its app is being looked at gets a row too.
func TestNewProcessesAppearInTheirApp(t *testing.T) {
	r, pc := newTest(t)
	pc.start(20, "a.exe", 90)
	r.Step(boot)
	pc.procs[20].Owner, pc.procs[20].Redefine = "n:a", true
	r.Step(boot.Add(seconds(1)))
	const app = "@win|n:a"
	r.members(span{boot.UnixMilli(), 1000, 1}, "", app)

	pc.start(24, "a.exe", 90).Owner = "n:a"
	r.Step(boot.Add(seconds(2)))
	live, err := r.live(t.Context(), liveRequest{group: app})
	if err != nil {
		t.Fatal(err)
	}
	if n := len(live.Members.Processes); n != 2 || live.Members.Total != 2 {
		t.Errorf("%d of %d processes have a row", n, live.Members.Total)
	}
}
