//go:build windows

package recorder

import (
	"context"
	"slices"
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
		return x.Members.Processes
	}
	busy.Owner, small.Owner = "n:build", "n:build"
	if rows := step(0); !slices.Equal(keysOf(rows), []string{keyOf(busy)}) || !rows[0].Live || rows[0].particulars == nil || rows[0].PID != 20 {
		t.Errorf("rows %+v", keysOf(rows))
	}
	busy.Mem = 0 // it does nothing now, but it still runs
	if rows := step(r.last); !slices.Equal(keysOf(rows), []string{keyOf(busy)}) || !rows[0].Live || rows[0].identity != nil {
		t.Errorf("rows %+v", keysOf(rows))
	}
	delete(pc.procs, busy.PID)
	if rows := step(r.last); len(rows) != 0 {
		t.Errorf("rows %+v", keysOf(rows))
	}
	if len(r.seen.wantMembers) != 0 {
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
