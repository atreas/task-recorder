//go:build windows

package recorder

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
)

// The window gets the last minute at once, and from then on every tick.
func TestThreads(t *testing.T) {
	r, pc := newTest(t)
	lastMinute := func() (ticks []threadTick) {
		t.Helper()
		w := httptest.NewRecorder()
		r.routes().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/threads", nil))
		if err := json.Unmarshal(w.Body.Bytes(), &ticks); err != nil || ticks == nil {
			t.Fatalf("%d %s: %v", w.Code, w.Body, err)
		}
		return ticks
	}
	now := boot
	r.Step(now)
	now = now.Add(seconds(1))
	r.Step(now) // Windows does not tell
	if ticks := lastMinute(); len(ticks) != 0 {
		t.Errorf("ticks %+v", ticks)
	}

	for i := range 100 {
		pc.threads = []int{i, 100 - i}
		now = now.Add(seconds(1))
		r.Step(now)
	}
	ticks := lastMinute()
	if len(ticks) != 70 || ticks[0].End != now.Add(-seconds(69)).UnixMilli() || !slices.Equal(ticks[0].Loads, []int{30, 70}) {
		t.Errorf("%d ticks from %+v on", len(ticks), ticks[0])
	}
	newest := func() {
		t.Helper()
		x, err := r.live(t.Context(), liveRequest{threads: true})
		if err != nil {
			t.Fatal(err)
		}
		if got := x.Now.Threads; got.End != now.UnixMilli() || got.Length != 1000 || !slices.Equal(got.Loads, pc.threads) {
			t.Errorf("newest %+v", got)
		}
	}
	newest()
	if x, err := r.live(t.Context(), liveRequest{}); err != nil || x.Now.Threads != nil {
		t.Errorf("threads %+v although nobody asked, %v", x.Now.Threads, err)
	}

	now = now.Add(-seconds(30)) // the clock is set back
	r.Step(now)
	newest()
	if ticks := lastMinute(); len(ticks) != 40 || !slices.IsSortedFunc(ticks, func(a, b threadTick) int { return int(a.End - b.End) }) {
		t.Errorf("%d ticks", len(ticks))
	}
}
