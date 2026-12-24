//go:build windows

package recorder

import (
	"encoding/json"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/atreas/task-recorder/internal/history"
)

func nobody() (string, string) { return "", "" }

func TestEventsMergeAndEnd(t *testing.T) {
	l := newEventLog()
	now := int64(1_000_000)
	feed := func(value float64, times int) {
		for range times {
			now += 2000
			l.feed(busyCPU, now, value, func() (string, string) { return "k", "Name" })
		}
	}
	feed(99, 3)
	feed(10, 1)
	if len(l.list) != 0 {
		t.Fatal("a blip should not count")
	}
	feed(90, 5)
	feed(97, 1)
	feed(10, 5)
	feed(95, 5) // again within two minutes: the same event
	feed(10, 5)
	if len(l.list) != 1 || l.list[0].Value != 97 || l.list[0].End == 0 || l.list[0].Name != "Name" {
		t.Fatalf("events %+v", l.list)
	}
	feed(10, 100)
	feed(95, 5)
	if len(l.list) != 2 {
		t.Fatal("a later one is a new event")
	}
}

func TestStallStartsWhenWSLWentQuiet(t *testing.T) {
	l := newEventLog()
	const start, step = 1_000_000, 20_000
	for i, silent := range []float64{2, 4, 9, 12, 60, 140, 2, 2} {
		l.feed(vmStalled, start+int64(i)*step, silent, nobody)
	}
	if len(l.list) != 1 {
		t.Fatalf("events %+v", l.list)
	}
	if e := l.list[0]; e.Value != 140 || e.End == 0 || e.Start != start+3*step-12_000 {
		t.Errorf("event %+v", e)
	}
}

func TestGrowthStaysOneEvent(t *testing.T) {
	l := newEventLog()
	l.grew(1000, "wsl|s:a", "A", 6)
	l.grew(2000, "wsl|s:a", "A", 15)
	l.grew(3000, "wsl|s:a", "A", 9)
	l.grew(3000, "win|a:b", "B", 7)
	if len(l.list) != 2 || l.list[0].Value != 15 || l.list[0].Peak != 2000 || l.list[0].End != 3000 || l.list[1].Name != "B" {
		t.Errorf("events %+v", l.list)
	}
}

func TestOldEventsAreForgotten(t *testing.T) {
	l := newEventLog()
	l.list = []*Event{nil, {Start: 1}, {Start: 5000, Peak: 6000}}
	l.forget(time.UnixMilli(1000))
	if len(l.list) != 1 || l.list[0].End != 6000 {
		t.Errorf("events %+v", l.list)
	}
}

func TestSettingsStayWithinLimits(t *testing.T) {
	s := Settings{WarnFreeGB: -4, GuardGB: 900, NetMbps: 0, WarnGrowthGB: 3}.limited(Settings{NetMbps: 250})
	if s.WarnFreeGB != .5 || s.GuardGB != 16 || s.NetMbps != 250 || s.WarnGrowthGB != 3 {
		t.Errorf("settings %+v", s)
	}
	if s.guardLimit() != 0 {
		t.Error("the guard is off")
	}
	if s.Guard = true; s.guardLimit() != 16<<20 {
		t.Errorf("limit %d KB", s.guardLimit())
	}
}

// The clock of the VM drifts, and messages can be late but never early.
func TestClockGap(t *testing.T) {
	var c clockGap
	if got := c.correct(1000, 5050); got != 5050 {
		t.Errorf("first: %d", got)
	}
	if got := c.correct(3000, 7000); got != 7000 { // this one came faster
		t.Errorf("smaller gap: %d", got)
	}
	if got := c.correct(5000, 9900); got != 9002 { // late by 900 ms
		t.Errorf("late: %d", got)
	}
	if got := c.correct(6000, 3_610_000); got != 3_610_000 { // the PC slept
		t.Errorf("after sleep: %d", got)
	}
}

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

func TestIdentityIsSentOnce(t *testing.T) {
	known := map[string]bool{}
	for i, want := range []bool{true, false} {
		x := &row{Key: "a", identity: &identity{Name: "App"}}
		introduce(known, x)
		b, err := json.Marshal(x)
		if err != nil || strings.Contains(string(b), "App") != want {
			t.Errorf("time %d: %s, %v", i, b, err)
		}
	}
}

// balanced sets up one step of a second in which the PC used 4 of 10 threads,
// and WSL one of them according to Windows.
func balanced(vmCPU, app, tool float64) *balance {
	a := history.NewAggregate(0, 1000, 1, ownerKey)
	a.Length[history.Windows] = []float64{1000}
	a.Threads = 10
	a.Win[history.CPU][0] = 4e6
	if vmCPU > 0 {
		a.VMLength[0], a.VM[history.VMCPU][0] = 1000, vmCPU
	}
	b := newBalance(a, "")
	vm := newFigures(1)
	vm[history.CPU][0] = 1000 // 10 %
	b.vm = &vm
	for side, v := range map[string]float64{sideWindows: app, sideWSL: tool} {
		if v > 0 {
			x := &row{Key: side + "|n:x", identity: &identity{Side: side}, Values: newFigures(1)}
			x.Values[history.CPU][0] = v
			b.add(x)
		}
	}
	b.settle()
	return b
}

func TestBalanceAddsUp(t *testing.T) {
	const total = 4000 // 40 %
	for name, c := range map[string]struct{ vmCPU, app, tool float64 }{
		"plain":             {1.2e6, 1500, 700},
		"WSL claims more":   {1.2e6, 1500, 2600},
		"no agent":          {0, 1500, 0},
		"VM claims all":     {9e6, 0, 100},
		"nothing accounted": {1e6, 0, 0},
	} {
		b := balanced(c.vmCPU, c.app, c.tool)
		var sum float64
		for _, x := range b.rows {
			sum += x.Values.at(history.CPU, 0)
		}
		if math.Abs(sum-total) > 1 || math.Abs(b.win[history.CPU][0]+b.wsl[history.CPU][0]-total) > 1 {
			t.Errorf("%s: the rows add up to %.0f and the sides to %.0f, want %d", name, sum, b.win[history.CPU][0]+b.wsl[history.CPU][0], total)
		}
	}
}

func TestAPIRefusesStrangers(t *testing.T) {
	const host, key = "127.0.0.1:5000", "secret"
	h := guard(host, key, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, "ok") }))
	for name, c := range map[string]struct {
		host, key string
		status    int
	}{
		"our window":       {host, key, http.StatusOK},
		"no key":           {host, "", http.StatusForbidden},
		"wrong key":        {host, "Secret", http.StatusForbidden},
		"another hostname": {"evil.example:5000", key, http.StatusForbidden},
	} {
		q := httptest.NewRequest(http.MethodGet, "http://"+c.host+"/api/status", nil)
		if c.key != "" {
			q.Header.Set(KeyHeader, c.key)
		}
		w := httptest.NewRecorder()
		if h.ServeHTTP(w, q); w.Code != c.status {
			t.Errorf("%s: %d, want %d", name, w.Code, c.status)
		}
	}
}

func TestSpanLimits(t *testing.T) {
	for query, want := range map[string]bool{
		"from=1000&step=1000&n=60":   true,
		"from=1000&step=999&n=60":    false,
		"from=1000&step=1000&n=5000": false,
		"from=-1&step=1000&n=60":     false,
		"from=1000&step=1000&n=x":    false,
		"from=1000&step=9e9&n=60":    false,
		"":                           false,
	} {
		if _, ok := parseSpan(httptest.NewRequest(http.MethodGet, "/api/view?"+query, nil)); ok != want {
			t.Errorf("%q: %v", query, ok)
		}
	}
}
