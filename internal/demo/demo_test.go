//go:build windows

package demo

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/atreas/task-recorder/internal/recorder"
)

// api talks to a recorder like the window does.
type api struct {
	t *testing.T
	c recorder.Connection
}

func (a api) call(method, path string, body, answer any) {
	a.t.Helper()
	b, err := json.Marshal(body)
	if err != nil {
		a.t.Fatal(err)
	}
	q, err := http.NewRequest(method, fmt.Sprintf("http://127.0.0.1:%d%s", a.c.Port, path), bytes.NewReader(b))
	if err != nil {
		a.t.Fatal(err)
	}
	q.Header.Set(recorder.KeyHeader, a.c.Key)
	r, err := http.DefaultClient.Do(q)
	if err != nil {
		a.t.Fatal(err)
	}
	defer r.Body.Close()
	text, err := io.ReadAll(r.Body)
	if err != nil || r.StatusCode != http.StatusOK {
		a.t.Fatalf("%s: %s %s %v", path, r.Status, text, err)
	}
	if err := json.Unmarshal(text, answer); err != nil {
		a.t.Fatalf("%s: %v", path, err)
	}
}

type group struct {
	Key, Name string
	Values    [6][]float64
}

type thread struct {
	End, Length int64
	Loads       []int
}

type table struct {
	Last     int64
	WSL, Win [4][]float64
	Cache    []float64
	Groups   []group
}

func (t *table) find(name string) *group {
	for i := range t.Groups {
		if t.Groups[i].Name == name {
			return &t.Groups[i]
		}
	}
	return nil
}

// The whole program except for the measuring and the window.
func TestRecordingFromEndToEnd(t *testing.T) {
	const writing = 10 * time.Second // as if it took that long to write the past
	dir, now := t.TempDir(), time.Now().Add(-writing)
	w := NewWorld(now)
	r, err := recorder.New(recorder.Config{Dir: dir, Windows: w, Startup: &Startup{}, Containers: Containers})
	if err != nil {
		t.Fatal(err)
	}
	stopServing, err := r.Serve()
	if err != nil {
		t.Fatal(err)
	}
	c, err := recorder.ReadConnection(dir)
	if err != nil {
		t.Fatal(err)
	}
	a := api{t, c}
	stop, done := make(chan struct{}), make(chan struct{})
	go func() { Run(r, w, stop); close(done) }()
	defer func() {
		close(stop)
		<-done
		stopServing()
		r.Close()
		if left, _ := filepath.Glob(filepath.Join(dir, "history", "*_live.seg")); len(left) > 0 {
			t.Errorf("unfinished files: %v", left)
		}
		if _, err := os.Stat(filepath.Join(dir, "connect.json")); err == nil {
			t.Error("the key is still there")
		}
	}()

	live := struct {
		Table   table
		Members struct {
			Total     int
			Processes []struct{ Live bool }
		}
		Now struct {
			Threads thread
		}
	}{}
	for tries := 0; live.Table.Last < now.UnixMilli(); tries++ { // until the past is written
		if tries > 300 {
			t.Fatal("the past took too long")
		}
		live.Table = table{}
		a.call(http.MethodGet, fmt.Sprintf("/api/live?after=%d", live.Table.Last), nil, &live)
		time.Sleep(50 * time.Millisecond)
	}

	t.Run("the past", func(t *testing.T) {
		var v table
		const steps, step, memory = 288, 300_000, 1
		from := (now.UnixMilli()/step - steps + 1) * step                  // whole steps, as the window asks for them
		for tries := 0; tries < 100 && v.find("shop-db") == nil; tries++ { // the names of containers come later
			time.Sleep(100 * time.Millisecond)
			v = table{}
			a.call(http.MethodGet, fmt.Sprintf("/api/table?from=%d&step=%d&steps=%d", from, step, steps), nil, &v)
		}
		for _, name := range []string{"Fix the checkout total", "shop-db", "Photo Studio", "Night Backup", "VS Code", "blog"} {
			if v.find(name) == nil {
				t.Errorf("%s is missing", name)
			}
		}
		for m := range 4 {
			for i, total := range v.WSL[m] {
				var sum float64
				for _, g := range v.Groups {
					if g.Values[m] != nil {
						sum += g.Values[m][i]
					}
				}
				total += v.Win[m][i]
				if m == memory {
					total += v.Cache[i]
				}
				if total >= 0 && (sum > total+60 || sum < total-60) { // each row is rounded
					t.Fatalf("metric %d, step %d: the rows add up to %.0f of %.0f", m, i, sum, total)
				}
			}
		}

		app := v.find("weather-app")
		var inside struct{ Processes []group }
		a.call(http.MethodGet, fmt.Sprintf("/api/members?from=%d&step=%d&steps=%d&group=%s", from, step, steps, url.QueryEscape(app.Key)), nil, &inside)
		if len(inside.Processes) != 2 {
			t.Fatalf("processes %+v", inside.Processes)
		}
		for m := range 4 {
			for i, want := range app.Values[m] {
				for _, p := range inside.Processes {
					if p.Values[m] != nil {
						want -= p.Values[m][i]
					}
				}
				if math.Abs(want) > 2 {
					t.Errorf("metric %d, step %d: the app has %.0f more than its processes", m, i, want)
				}
			}
		}
	})

	t.Run("events", func(t *testing.T) {
		var s struct{ Events []recorder.Event }
		a.call(http.MethodGet, "/api/status", nil, &s)
		found := map[recorder.Kind]recorder.Event{}
		for _, e := range s.Events {
			found[e.Kind] = e
			if e.Name == "" {
				t.Errorf("nobody is behind %q", e.Text)
			}
		}
		for _, k := range []recorder.Kind{"cpu", "disk", "net", "grow", "wslmem", "swap", "oom"} {
			if found[k].Text == "" {
				t.Errorf("no %q event", k)
			}
		}
		if n := len(s.Events); n > 25 {
			t.Errorf("%d events would hide the interesting ones", n)
		}
		for k, who := range map[recorder.Kind]string{"cpu": "weather-app", "oom": "Fix the checkout total"} {
			if e := found[k]; e.Name != who {
				t.Errorf("%s because of %q, not %q", e.Text, e.Name, who)
			}
		}
	})

	t.Run("now", func(t *testing.T) {
		key := "Ubuntu|s:" + sessionCheckout
		live.Table = table{}
		a.call(http.MethodGet, fmt.Sprintf("/api/live?after=0&threads=1&group=%s", key), nil, &live)
		if len(live.Now.Threads.Loads) != threads || live.Members.Total == 0 || len(live.Members.Processes) == 0 || !live.Members.Processes[0].Live {
			t.Errorf("answer %+v", live)
		}
	})

	t.Run("the last minute of each thread", func(t *testing.T) {
		var ticks []thread
		a.call(http.MethodGet, "/api/threads", nil, &ticks)
		covered := int64(0) // ms
		for i, x := range ticks {
			covered += x.Length
			if len(x.Loads) != threads || i > 0 && x.End-x.Length-ticks[i-1].End > 100 {
				t.Errorf("tick %d: %+v", i, x)
			}
		}
		if covered < 60_000 {
			t.Errorf("only %d ms are covered", covered)
		}
	})

	t.Run("stopping", func(t *testing.T) {
		type answer struct {
			Processes []struct{ Key, Name string }
			Kept      int
		}
		var list, stopped answer
		request := map[string]any{"group": "@win|p:weather-app"}
		a.call(http.MethodPost, "/api/stop", request, &list)
		if len(list.Processes) != 1 {
			t.Fatalf("would stop %+v", list)
		}
		request["really"] = true
		a.call(http.MethodPost, "/api/stop", request, &stopped)
		if len(stopped.Processes) != 0 {
			t.Errorf("stopped %+v without consent", stopped)
		}
		request["agreed"] = []string{list.Processes[0].Key}
		a.call(http.MethodPost, "/api/stop", request, &stopped)
		if len(stopped.Processes) != 1 {
			t.Errorf("stopped %+v", stopped)
		}
		request = map[string]any{"group": "Ubuntu|s:" + sessionCheckout}
		a.call(http.MethodPost, "/api/stop", request, &list)
		if list.Kept != 1 || len(list.Processes) == 0 {
			t.Errorf("the session itself should be kept: %+v", list)
		}
	})
}
