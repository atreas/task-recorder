//go:build windows

package recorder

import (
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/atreas/task-recorder/internal/agentproto"
	"github.com/atreas/task-recorder/internal/history"
	"github.com/atreas/task-recorder/internal/process"
)

// A Claude Code process can go on with another session. What it started before
// still names the old one, and the order in which processes arrive says
// nothing.
func TestYoungestProcessNamesTheSession(t *testing.T) {
	d, _ := attached(t, boot)
	child := func(pid int, start uint64, session string) *agentproto.Process {
		p := linux(pid, 10, start, "bash")
		p.Session, p.Cwd = session, "/home/demo/shop"
		return p
	}
	claude := linux(10, 1, 100, "claude")
	claude.Cwd, claude.GitRoot = "/home/demo/shop", "/home/demo/shop"
	d.say(boot, linux(1, 0, 1, "init"), claude, child(30, 300, "new"), child(20, 200, "old"))
	if got := d.procs[10].Session; got != "new" {
		t.Errorf("the session is %q", got)
	}
	if l := d.r.names.sessions["new"]; l == nil || l.Where != "shop" {
		t.Errorf("label %+v", l)
	}
	d.say(boot.Add(time.Second), child(40, 400, "newest"))
	if p := d.procs[10]; p.Session != "newest" || p.Owner != process.KindSession+":newest" {
		t.Errorf("the session is %q, the owner %q", p.Session, p.Owner)
	}
}

func TestLabelsLastAsLongAsTheirProcesses(t *testing.T) {
	n := newNames()
	l := n.session("a", boot)
	n.session("b", boot)
	seen := l.Seen
	n.session("a", boot.Add(time.Minute))
	if l.Seen != seen {
		t.Error("it changes all the time, and so the file is written all the time")
	}
	later := boot.Add(26 * time.Hour)
	n.stillThere(&process.Proc{Session: "a", Container: "unknown"}, later)
	n.forget(later.Add(-time.Hour))
	if len(n.sessions) != 1 || n.sessions["a"] != l {
		t.Errorf("labels %v", n.sessions)
	}
}

// What SECURITY.md promises also holds if the recorder runs for weeks.
func TestNamesAreForgottenWhileItRuns(t *testing.T) {
	r, _ := newTest(t)
	r.names.session("old", boot)
	r.names.containers["old"] = &label{Name: "shop-db", Seen: boot.UnixMilli()}
	r.events.happened(outOfMem, boot.UnixMilli(), 2, "WSL out of memory", nil)
	now := boot
	for day := range 10 {
		if len(r.names.sessions) != 1 || len(r.names.containers) != 1 || len(r.events.list) != 1 {
			t.Fatalf("forgotten on day %d", day)
		}
		now = boot.Add(time.Duration(day) * 24 * time.Hour)
		for range 130 {
			now = now.Add(time.Minute)
			r.Step(now)
		}
	}
	for give := time.Now().Add(9 * time.Second); r.store.Cutoff().Before(boot.Add(25*time.Hour)) && time.Now().Before(give); {
		time.Sleep(time.Millisecond) // the last file is finished on another goroutine
	}
	r.Step(now.Add(time.Minute))
	if len(r.names.sessions) != 0 || len(r.names.containers) != 0 || len(r.events.list) != 0 {
		t.Errorf("sessions %v, containers %v, %d events", r.names.sessions, r.names.containers, len(r.events.list))
	}
}

func TestOwnerNames(t *testing.T) {
	n := newNames()
	n.sessions["12345678-90ab"] = &label{Where: "shop"}
	n.sessions["with-title"] = &label{Name: "Fix the total"}
	n.containers["0123456789ab"] = &label{Name: "shop-db"}
	n.containers["nameless"] = &label{}
	for owner, want := range map[string][2]string{
		"s:12345678-90ab": {"Claude session 12345678", "Claude session in shop, WSL"},
		"s:with-title":    {"Fix the total", "Claude session, WSL"},
		"s:new":           {"Claude session new", "Claude session, WSL"},
		"c:0123456789ab":  {"shop-db", "Docker container"},
		"c:nameless":      {"Container nameless", "Docker container"},
		"p:shop":          {"Shop", "Project, WSL"},
		"a:vscode":        {"Shop", "WSL"},
	} {
		if name, about := n.owner("Ubuntu", &history.Def{Owner: owner, OwnerName: "Shop"}); name != want[0] || about != want[1] {
			t.Errorf("%s: %q, %q", owner, name, about)
		}
	}
	e := n.current(Event{Who: "Ubuntu|s:with-title", Name: "Claude session with-tit"})
	if e.Name != "Fix the total" {
		t.Errorf("the event still says %q", e.Name)
	}
	if e := n.current(Event{Who: "Ubuntu|p:shop", Name: "Shop"}); e.Name != "Shop" {
		t.Errorf("the event says %q", e.Name)
	}
}

func TestContainersGetTheirNames(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		answer, asked := errors.New("Docker is starting"), 0
		r, _ := newTest(t)
		r.cfg.Containers = func() (map[string]string, error) {
			asked++
			return map[string]string{"one": "shop-db"}, answer
		}
		contained := func(pid int, id string) *agentproto.Process {
			p := linux(pid, 1, uint64(pid), "postgres")
			p.Container = id
			return p
		}
		round := func() {
			r.mu.Lock()
			defer r.mu.Unlock()
			r.round(time.Now())
		}
		lookup := func() { // it has a goroutine of its own
			time.Sleep(2 * time.Second)
			synctest.Wait()
		}
		d := r.Attach("Ubuntu", newFakeAgent(), time.Now())
		d.say(time.Now(), contained(20, "one"), contained(21, "one"), contained(22, "two"))
		lookup()
		if len(r.names.containers) != 0 || asked != 1 {
			t.Errorf("labels %v after %d questions", r.names.containers, asked)
		}
		answer = nil
		round()
		lookup()
		if one, two := r.names.containers["one"], r.names.containers["two"]; one == nil || one.Name != "shop-db" || two == nil || two.Name != "" {
			t.Errorf("labels %+v, %+v", one, two)
		}
		round()
		lookup()
		if asked != 2 {
			t.Errorf("asked %d times, although all are known", asked)
		}
	})
}
