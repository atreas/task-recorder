//go:build windows

package recorder

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/atreas/task-recorder/internal/agentproto"
	"github.com/atreas/task-recorder/internal/process"
	"github.com/atreas/task-recorder/internal/winsample"
)

func TestTuningWindows(t *testing.T) {
	r, pc := newTest(t)
	pc.start(20, "tool.exe", 100)
	pc.start(21, "tool.exe", 100)
	r.Step(boot)
	r.Step(boot.Add(time.Second))
	group := ownerKey("@win", &pc.procs[20].Def)
	tune := func(in tuneRequest) (x tuneAnswer) {
		t.Helper()
		in.Group = group
		w := post(r, "/api/tune", in)
		if err := json.Unmarshal(w.Body.Bytes(), &x); w.Code != http.StatusOK || err != nil {
			t.Fatalf("%d %s", w.Code, w.Body)
		}
		return x
	}
	const all = 1<<10 - 1
	if x, want := tune(tuneRequest{}), (tuneAnswer{Count: 2, Priority: process.Normal, Every: all, Any: all, Total: 10}); x != want {
		t.Errorf("at first %+v, want %+v", x, want)
	}
	if x, want := tune(tuneRequest{Priority: process.Low}), (tuneAnswer{Count: 2, Priority: process.Low, Every: all, Any: all, Total: 10}); x != want {
		t.Errorf("with a low priority %+v, want %+v", x, want)
	}
	pc.tuned[20] = process.Tuning{Priority: process.High, Threads: 0b0110}
	pc.tuned[21] = process.Tuning{Priority: process.Low, Threads: 0b0011}
	if x, want := tune(tuneRequest{}), (tuneAnswer{Count: 2, Every: 0b0010, Any: 0b0111, Total: 10}); x != want {
		t.Errorf("with a difference %+v, want %+v", x, want)
	}
	if x, want := tune(tuneRequest{Threads: 0b1000}), (tuneAnswer{Count: 2, Every: 0b1000, Any: 0b1000, Total: 10}); x != want {
		t.Errorf("on one thread %+v, want %+v", x, want)
	}
	pc.refuses = errors.New("access denied")
	if x, want := tune(tuneRequest{Priority: process.Low}), (tuneAnswer{Refused: 2}); x != want {
		t.Errorf("refused %+v, want %+v", x, want)
	}
	pc.refuses = winsample.ErrEnded
	if x, want := tune(tuneRequest{Priority: process.Low}), (tuneAnswer{}); x != want {
		t.Errorf("ended %+v, want %+v", x, want)
	}
	for _, in := range []tuneRequest{{}, {Group: group, Priority: process.Realtime}, {Group: group, Priority: "highest"}} {
		if w := post(r, "/api/tune", in); w.Code != http.StatusBadRequest {
			t.Errorf("%+v: %d %s", in, w.Code, w.Body)
		}
	}
}

func TestTuningWSL(t *testing.T) {
	r, _ := newTest(t)
	r.Step(boot)
	agent := newFakeAgent()
	d := r.Attach("Ubuntu", agent, boot)
	d.say(boot, linux(1, 0, 1, "init"), linux(20, 1, 100, "tool"))
	group := ownerKey("Ubuntu", &d.procs[20].Def)
	agent.commands = nil
	agent.answer = func(command string) {
		if strings.HasPrefix(command, agentproto.CmdTune) {
			go d.Receive(agentproto.Tuned{Request: 1, Count: 1, Nicest: 19, Rudest: 19, Every: 3, Any: 3, Threads: 4}, boot)
		}
	}
	x, err := r.tune(tuneRequest{Group: group, Priority: process.Low})
	if want := (tuneAnswer{Count: 1, Priority: process.Low, Every: 3, Any: 3, Total: 4}); err != nil || *x != want {
		t.Errorf("%+v, %v, want %+v", x, err, want)
	}
	if want := "tune 1 19 - 20:100\n"; len(agent.commands) != 1 || agent.commands[0] != want {
		t.Errorf("commands %q, want %q", agent.commands, want)
	}
	agent.full = true
	if x, err := r.tune(tuneRequest{Group: group}); err != nil || x.Refused != 1 || x.Count != 0 {
		t.Errorf("the agent did not get the command, but %+v, %v", x, err)
	}
	init := ownerKey("Ubuntu", &d.procs[1].Def)
	if x, err := r.tune(tuneRequest{Group: init}); err != nil || x.Kept != 1 || x.Count != 0 {
		t.Errorf("what WSL needs: %+v, %v", x, err)
	}
}

func TestUpdatingFromTheWindow(t *testing.T) {
	r, _ := newTest(t)
	if w := post(r, "/api/update", map[string]bool{}); w.Code != http.StatusBadRequest {
		t.Errorf("a copy without updates: %d %s", w.Code, w.Body)
	}
	updates := &fakeUpdates{waiting: "9.9.9"}
	r.cfg.Updates = updates
	if w := post(r, "/api/update", map[string]bool{}); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"newer":"9.9.9"`) || updates.installed {
		t.Errorf("%d %s, installed %v", w.Code, w.Body, updates.installed)
	}
	if w := post(r, "/api/update", map[string]bool{"install": true}); w.Code != http.StatusOK || !updates.installed {
		t.Errorf("%d %s, installed %v", w.Code, w.Body, updates.installed)
	}
	updates.err = errors.New("no connection")
	if w := post(r, "/api/update", map[string]bool{"install": true}); w.Code != http.StatusBadGateway || !strings.Contains(w.Body.String(), "no connection") {
		t.Errorf("%d %s", w.Code, w.Body)
	}
}

// Opening the window takes a second of work, after which it is quiet.
func TestOwnCostLeavesOutTheStart(t *testing.T) {
	r, pc := newTest(t)
	p := pc.start(20, "TaskRecorder.exe", 100)
	p.Start = boot.UnixMilli()
	r.Step(boot)
	at := func(s int) float64 {
		p.Now.CPU = 500_000
		r.Step(boot.Add(seconds(s)))
		return r.own.CPU
	}
	if p.Owner != process.OwnerRecorder {
		t.Fatalf("the window belongs to %q", p.Owner)
	}
	if cpu := at(1); cpu != 0 {
		t.Errorf("%v%% while it starts", cpu)
	}
	if cpu := at(11); cpu == 0 {
		t.Error("nothing afterwards")
	}
}
