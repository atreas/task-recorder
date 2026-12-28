//go:build windows

package recorder

import (
	"encoding/json"
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/atreas/task-recorder/internal/history"
)

func TestSeriesInJSON(t *testing.T) {
	for want, v := range map[string]any{
		`[3,-1,0]`: series{values{2.6, 9, .2}, []float64{1, 0, 1}},
		`null`:     values{0, .4},
		`[0,1]`:    values{0, .5},
	} {
		if b, err := json.Marshal(v); err != nil || string(b) != want {
			t.Errorf("%s, %v, want %s", b, err, want)
		}
	}
}

func TestIdentityIsSentUntilTheWindowHasIt(t *testing.T) {
	known := sent{}
	for _, x := range []struct {
		after, now int64
		name       string
		want       bool
	}{
		{0, 10, "Claude session 12345678", true},   // new
		{0, 11, "Claude session 12345678", true},   // the window has not got the answer from 10
		{11, 12, "Claude session 12345678", false}, // but the one from 11
		{12, 13, "Claude session 12345678", false},
		{13, 14, "Fix the total", true}, // its title has arrived
		{13, 15, "Fix the total", true}, // but not the answer from 14
		{15, 16, "Fix the total", false},
	} {
		rows := []*row{{Key: "a", identity: &identity{Name: x.name, particulars: &particulars{Command: "app.exe"}}}}
		known = known.introduce(rows, x.after, x.now)
		b, err := json.Marshal(rows)
		if err != nil || strings.Contains(string(b), x.name) != x.want || strings.Contains(string(b), "app.exe") != x.want {
			t.Errorf("tick %d: %s, %v", x.now, b, err)
		}
	}
	if known = known.introduce(nil, 16, 17); len(known) != 0 {
		t.Errorf("rows that are gone fill up the memory: %v", known)
	}
}

// measured is what one second of a made-up PC with 10 threads and 16 GB looks
// like, in the units of the window.
type measured struct {
	metric      history.Metric
	total       float64 // of the whole PC, says Windows
	host        float64 // of the virtual machine, says Windows
	guest       float64 // and says Linux; -1 if it says nothing
	apps, tools float64 // what the processes on both sides claim
}

// amount is the opposite of convert.
func amount(m history.Metric, x float64) float64 {
	const ms, threads = 1000, 10
	return x / convert(m, 1, ms, threads)
}

func (x measured) balance() (b *balance, rows []*row) {
	a := history.NewAggregate(0, 1000, 1, ownerKey)
	a.Length[history.Windows], a.Threads = []float64{1000}, 10
	a.Win[x.metric][0] = amount(x.metric, x.total)
	if x.metric == history.GPU {
		a.GPULength[0] = 1000
	} else if x.guest >= 0 {
		a.VMLength[0], a.VM[vmTotals[x.metric]][0] = 1000, amount(x.metric, x.guest)
	}
	b = newBalance(a, "")
	vm := newFigures(1)
	vm[x.metric][0] = x.host
	b.vm.add(&vm)
	claim := func(side string, v float64) {
		for _, share := range []float64{.75, .25} {
			app := &row{Key: side, identity: &identity{Side: side}}
			app.Values[x.metric] = values{v * share}
			b.side(app).rows = append(b.side(app).rows, app)
			b.claim(app)
		}
	}
	claim(sideWindows, x.apps)
	claim(sideWSL, x.tools)
	return b, b.settle()
}

func TestBalance(t *testing.T) {
	type rows map[string]float64
	const wsl, win = "wsl", "win" // the first of two processes, with 3/4 of the claims
	for name, c := range map[string]struct {
		measured
		want rows
	}{
		"CPU": {measured{history.CPU, 4000, 1000, 900, 1600, 800},
			rows{wsl: 600, "x|wslrest": 200, win: 1200, "x|winrest": 1400}},
		"CPU, no agent": {measured{history.CPU, 4000, 1000, -1, 1600, 0},
			rows{"x|wslblind": 1000, win: 1200, "x|winrest": 1400}},
		"CPU, Windows does not know the VM": {measured{history.CPU, 4000, 0, 900, 1600, 800},
			rows{wsl: 600, "x|wslrest": 100, win: 1200, "x|winrest": 1500}},
		"CPU, both sides claim too much": {measured{history.CPU, 4000, 1000, 1500, 6000, 2000},
			rows{wsl: 750, win: 2250}},
		"memory": {measured{history.Mem, 12000, 8000, 5000, 3000, 4000},
			rows{wsl: 3000, "x|wslrest": 1000, "x|wslcache": 3000, win: 2250, "x|winrest": 1000}},
		"memory, no agent": {measured{history.Mem, 12000, 8000, -1, 3000, 0},
			rows{"x|wslblind": 8000, win: 2250, "x|winrest": 1000}},
		"memory, Windows has swapped the VM out": {measured{history.Mem, 12000, 2000, 5000, 3000, 4000},
			rows{wsl: 1500, win: 2250, "x|winrest": 7000}},
		"disk, Linux writes to its cache": {measured{history.Disk, 1000, 0, 5000, 400, 4000},
			rows{wsl: 750}},
		"disk, apps read from the cache": {measured{history.Disk, 1000, 0, 600, 800, 400},
			rows{wsl: 300, "x|wslrest": 200, win: 300}},
		"network, not traced": {measured{history.Net, 1000, 0, 300, 0, 300},
			rows{wsl: 225, "x|winrest": 700}},
		"network inside the PC": {measured{history.Net, 100, 0, 9000, 0, 9000},
			rows{wsl: 75}},
		"GPU": {measured{history.GPU, 5000, 2000, -1, 1000, 0},
			rows{"x|wslgpu": 2000, win: 750, "x|winrest": 2000}},
	} {
		b, all := c.balance()
		got := rows{}
		var sum float64
		for _, x := range all {
			v := x.Values[c.metric][0]
			sum += v
			got[x.Key] = max(got[x.Key], math.Round(v))
		}
		for key, v := range got {
			if want := c.want[key]; math.Abs(v-want) > 1 {
				t.Errorf("%s: %s is %.0f, want %.0f", name, key, v, want)
			}
		}
		if len(got) != len(c.want) {
			t.Errorf("%s: rows %v, want %v", name, got, c.want)
		}
		sides := b.win.used[c.metric][0] + b.wsl.used[c.metric][0] + b.cached[0]
		if math.Abs(sum-c.total) > 1 || math.Abs(sides-c.total) > 1 {
			t.Errorf("%s: the rows add up to %.0f and the sides to %.0f, want %.0f", name, sum, sides, c.total)
		}
	}
}

// The engines of a GPU work side by side, so its users can have more than all
// of it. Still none of them has more than that.
func TestUsersOfTheGPUAreNotScaledDown(t *testing.T) {
	b, rows := measured{history.GPU, 5000, 1000, -1, 8000, 0}.balance()
	var got []float64
	for _, x := range rows {
		got = append(got, x.Values[history.GPU][0])
	}
	slices.Sort(got)
	if want := []float64{1000, 2000, 5000}; !slices.Equal(got, want) { // WSL, 1/4 of 8000, and 3/4 cut off at the total
		t.Errorf("rows %v, want %v", got, want)
	}
	if win, wsl := b.win.used[history.GPU][0], b.wsl.used[history.GPU][0]; win != 4000 || wsl != 1000 {
		t.Errorf("Windows %.0f, WSL %.0f", win, wsl)
	}
}

// Before version 1.2 nothing about the GPU was recorded, and some PCs have none.
func TestAnUnknownGPUIsNotAnIdleOne(t *testing.T) {
	r, pc := newTest(t)
	r.Step(boot)
	r.Step(boot.Add(seconds(1)))
	pc.gpu = history.GPULoad{Known: true, Used: 250_000}
	r.Step(boot.Add(seconds(2)))
	b, err := json.Marshal(r.view(span{boot.UnixMilli(), 1000, 2}, "").Win[history.GPU])
	if err != nil || string(b) != "[-1,2500]" {
		t.Errorf("%s, %v", b, err)
	}
}

func TestBalanceSkipsWhatWasNotRecorded(t *testing.T) {
	a := history.NewAggregate(0, 1000, 2, ownerKey)
	if rows := newBalance(a, byProcess).settle(); len(rows) != 0 {
		t.Errorf("rows %v", rows)
	}
}

// After a restart of WSL there are two virtual machines in the same view.
func TestEveryVMCounts(t *testing.T) {
	r, pc := newTest(t)
	now := boot
	r.Step(now)
	for pid := range uint32(2) {
		p := pc.start(pid+8, "vmmem", 1024)
		now = now.Add(seconds(1))
		r.Step(now)
		delete(pc.procs, p.PID)
		pc.gone = append(pc.gone, p)
	}
	v := r.view(span{now.Add(-seconds(2)).UnixMilli(), 1000, 2}, byProcess)
	if got := v.WSL[history.Mem].values; !slices.Equal(got, values{1024, 1024}) {
		t.Errorf("WSL has used %v", got)
	}
}
