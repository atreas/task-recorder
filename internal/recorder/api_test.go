//go:build windows

package recorder

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/atreas/task-recorder/internal/agentproto"
)

func TestAPIRefusesStrangers(t *testing.T) {
	const host, key = "127.0.0.1:5000", "secret"
	h := onlyWithKey(host, key, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, "ok") }))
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
		"from=1000&step=1000&steps=60":   true,
		"from=1000&step=999&steps=60":    false,
		"from=1000&step=1000&steps=5000": false,
		"from=-1&step=1000&steps=60":     false,
		"from=1000&step=1000&steps=x":    false,
		"from=1000&step=9e9&steps=60":    false,
		"":                               false,
	} {
		w := httptest.NewRecorder()
		if _, ok := acceptSpan(w, httptest.NewRequest(http.MethodGet, "/api/table?"+query, nil)); ok != want || (w.Code == http.StatusOK) != want {
			t.Errorf("%q: %v, %d", query, ok, w.Code)
		}
	}
}

func TestConnection(t *testing.T) {
	r, _ := newTest(t)
	stop, err := r.Serve()
	if err != nil {
		t.Fatal(err)
	}
	c, err := ReadConnection(r.cfg.Dir)
	if err != nil || c.PID != os.Getpid() || c.Port == 0 || len(c.Key) < 20 {
		t.Errorf("connection %+v, %v", c, err)
	}
	for key, want := range map[string]int{c.Key: http.StatusOK, "x": http.StatusForbidden} {
		q, err := http.NewRequest(http.MethodGet, fmt.Sprintf("http://127.0.0.1:%d/api/status", c.Port), nil)
		if err != nil {
			t.Fatal(err)
		}
		q.Header.Set(KeyHeader, key)
		if a, err := http.DefaultClient.Do(q); err != nil || a.StatusCode != want {
			t.Errorf("answer %v, %v", a, err)
		} else {
			a.Body.Close()
		}
	}
	stop()
	if _, err := ReadConnection(r.cfg.Dir); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the connection is still there: %v", err)
	}
}

// post sends a request past the check for the key.
func post(r *Recorder, path string, body any) *httptest.ResponseRecorder {
	b, err := json.Marshal(body)
	if err != nil {
		panic(err)
	}
	w := httptest.NewRecorder()
	r.routes().ServeHTTP(w, httptest.NewRequest(http.MethodPost, path, bytes.NewReader(b)))
	return w
}

func TestChangingSettings(t *testing.T) {
	r, _ := newTest(t)
	change := func(settings any, autostart bool, status int, says string) {
		t.Helper()
		w := post(r, "/api/settings", map[string]any{"settings": settings, "autostart": autostart})
		if w.Code != status || !strings.Contains(w.Body.String(), says) {
			t.Errorf("%d %s", w.Code, w.Body)
		}
	}
	good, bad := DefaultSettings(64), DefaultSettings(64)
	good.WarnFreeGB, bad.NetMbps = 7, 0

	change(good, true, http.StatusOK, "")
	if r.settings != good || !r.cfg.Startup.On() {
		t.Errorf("settings %+v, starts %v", r.settings, r.cfg.Startup.On())
	}
	change(bad, false, http.StatusBadRequest, "the network speed has to be between 1 and 100000 Mb/s")
	change("no object", false, http.StatusBadRequest, "bad request")
	if r.settings != good || !r.cfg.Startup.On() {
		t.Errorf("changed in spite of an error: settings %+v, starts %v", r.settings, r.cfg.Startup.On())
	}
	if err := os.Mkdir(filepath.Join(r.cfg.Dir, "settings.json.new"), 0o700); err != nil {
		t.Fatal(err)
	}
	change(DefaultSettings(64), true, http.StatusInternalServerError, "settings.json") // cannot be written
}

func TestChangingUpdates(t *testing.T) {
	r, _ := newTest(t)
	if w := post(r, "/api/settings", map[string]any{"updates": true}); w.Code != http.StatusBadRequest {
		t.Errorf("%d %s for a copy that cannot be updated", w.Code, w.Body)
	}
	r.cfg.Updates = &fakeUpdates{fakeSwitch: fakeSwitch{on: true}}
	if w := post(r, "/api/settings", map[string]any{"updates": false}); w.Code != http.StatusOK || r.cfg.Updates.On() || r.cfg.Startup.On() {
		t.Errorf("%d %s, updates %v, starts %v", w.Code, w.Body, r.cfg.Updates.On(), r.cfg.Startup.On())
	}
}

func TestNetworkTrace(t *testing.T) {
	for name, c := range map[string]struct {
		granted bool
		report  *NetworkReport
		status  int
		says    string
	}{
		"refused":           {status: http.StatusInternalServerError, says: "permission"},
		"never reports":     {granted: true, status: http.StatusInternalServerError, says: "did not start"},
		"reports a failure": {granted: true, report: &NetworkReport{Error: "no luck"}, status: http.StatusInternalServerError, says: "no luck"},
		"works":             {granted: true, report: &NetworkReport{Bytes: map[uint32]uint64{20: 5}}, status: http.StatusOK},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r, pc := newTest(t)
				r.cfg.TraceNetwork = func() bool {
					if c.report != nil {
						post(r, "/api/network", c.report)
					}
					return c.granted
				}
				stop, done := make(chan struct{}), make(chan struct{})
				go func() { r.Run(stop); close(done) }()
				w := post(r, "/api/trace", nil)
				if w.Code != c.status || !strings.Contains(w.Body.String(), c.says) {
					t.Errorf("%d %s", w.Code, w.Body)
				}
				close(stop)
				<-done
				if c.status == http.StatusOK && !maps.Equal(pc.network, c.report.Bytes) {
					t.Errorf("traffic %v", pc.network)
				}
			})
		})
	}
}

func TestStopping(t *testing.T) {
	r, pc := newTest(t)
	now := boot
	pc.start(20, "tool.exe", 100)
	r.Step(now)
	agent := newFakeAgent()
	d := r.Attach("Ubuntu", agent, now)
	d.say(now, linux(1, 0, 1, "init"), linux(20, 1, 100, "tool"), linux(21, 20, 200, "tool"), linux(30, 1, 300, "claude"))
	stop := func(in stopRequest) (x stopAnswer) {
		t.Helper()
		w := post(r, "/api/stop", in)
		if err := json.Unmarshal(w.Body.Bytes(), &x); w.Code != http.StatusOK || err != nil {
			t.Fatalf("%d %s", w.Code, w.Body)
		}
		return x
	}
	keys := func(x stopAnswer) (keys []string) {
		for _, p := range x.Processes {
			keys = append(keys, p.Key)
		}
		slices.Sort(keys)
		return keys
	}

	group := ownerKey("Ubuntu", &d.procs[20].Def)
	would := keys(stop(stopRequest{Group: group}))
	if len(would) != 2 {
		t.Fatalf("would stop %v", would)
	}
	if x := stop(stopRequest{Group: group, Really: true}); len(x.Processes) != 0 {
		t.Errorf("stopped %v without consent", x.Processes)
	}
	agent.commands = nil
	if x := stop(stopRequest{Group: group, Really: true, Agreed: would[:1]}); !slices.Equal(keys(x), would[:1]) {
		t.Errorf("stopped %v, want %v", x.Processes, would[:1])
	}
	if want := []string{agentproto.Stop(20, 100)}; !slices.Equal(agent.commands, want) {
		t.Errorf("commands %q, want %q", agent.commands, want)
	}
	agent.full = true
	if x := stop(stopRequest{Group: group, Really: true, Agreed: would}); len(x.Processes) != 0 {
		t.Errorf("the agent did not get the commands for %v", x.Processes)
	}

	claude := ownerKey("Ubuntu", &d.procs[30].Def)
	if x := stop(stopRequest{Group: claude}); x.Kept != 1 || len(x.Processes) != 0 {
		t.Errorf("Claude Code would be stopped: %+v", x)
	}

	windows := ownerKey("@win", &pc.procs[20].Def)
	would = keys(stop(stopRequest{Group: windows}))
	if stop(stopRequest{Group: windows, Really: true, Agreed: would}); !slices.Equal(pc.stopped, []uint32{20}) {
		t.Errorf("stopped %v", pc.stopped)
	}
	pc.refuses = errors.New("access denied")
	if x := stop(stopRequest{Group: windows, Really: true, Agreed: would}); len(x.Processes) != 0 {
		t.Errorf("Windows refused, but %v is said to be stopped", x.Processes)
	}
	if w := post(r, "/api/stop", stopRequest{}); w.Code != http.StatusBadRequest {
		t.Errorf("%d %s", w.Code, w.Body)
	}
}

func TestClearingEvents(t *testing.T) {
	r, _ := newTest(t)
	r.events.happened(outOfMem, 1000, 2, "Old", nil)
	r.events.happened(outOfMem, 2000, 2, "New", nil)
	if w := post(r, "/api/clear", map[string]any{"until": 1000}); w.Code != http.StatusOK {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	w := httptest.NewRecorder()
	r.routes().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/status", nil))
	var s status
	if err := json.Unmarshal(w.Body.Bytes(), &s); err != nil {
		t.Fatal(err)
	}
	if len(s.Events) != 1 || s.Events[0].Text != "New" {
		t.Errorf("events %+v", s.Events)
	}
}
