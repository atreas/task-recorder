//go:build windows

package recorder

import (
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/atreas/task-recorder/internal/agentproto"
	"github.com/atreas/task-recorder/internal/history"
	"github.com/atreas/task-recorder/internal/process"
)

// linux introduces a process inside WSL.
func linux(pid, ppid int, start uint64, name string) *agentproto.Process {
	return &agentproto.Process{PID: pid, PPID: ppid, Start: start, Name: name, Exe: "/usr/bin/" + name, Cmd: name}
}

func attached(t *testing.T, now time.Time) (*Distro, *fakeAgent) {
	t.Helper()
	r, _ := newTest(t)
	agent := newFakeAgent()
	return r.Attach("Ubuntu", agent, now), agent
}

// The two clocks drift apart, and messages can be late but never early.
func TestClockGap(t *testing.T) {
	var c clockGap
	for _, x := range []struct{ theirs, ours, want int64 }{
		{1000, 5050, 5050},
		{3000, 7000, 7000}, // this one came faster: the gap is 4000
		{5000, 9900, 9000}, // late by 900
		{6000, 1500, 1500}, // our clock was set back
	} {
		if got := c.correct(x.theirs, x.ours); got != x.want {
			t.Errorf("their %d at our %d is %d, want %d", x.theirs, x.ours, got, x.want)
		}
	}
	const drifted = 4700
	var got int64
	for i := range int64(len(c.last)) {
		got = c.correct(10_000+i, 10_000+i+drifted)
	}
	if want := 10_000 + int64(len(c.last)) - 1 + drifted; got != want {
		t.Errorf("after a while: %d, want %d", got, want)
	}
}

func TestNothingCountsBeforeItsFrameIsComplete(t *testing.T) {
	now := boot.Add(time.Hour)
	d, _ := attached(t, now)
	const start = 1234 // clock ticks after boot
	d.Receive(linux(1, 0, 1, "init"), now)
	d.Receive(linux(20, 1, start, "node"), now)
	d.Receive(&agentproto.Usage{PID: 20, CPU: 5, Mem: 1 << 20}, now)
	if len(d.procs) != 0 {
		t.Error("half a frame is visible")
	}
	if !d.say(now) {
		t.Error("the agent should stay")
	}
	p := d.procs[20]
	if p == nil {
		t.Fatal("the process is missing")
	}
	if want := boot.Add(start * agentproto.ClockTick).UnixMilli(); p.Start != want {
		t.Errorf("started at %d, want %d", p.Start, want)
	}
	if p.Parent != d.procs[1] || p.Owner == "" || p.Now.CPU != 5 {
		t.Errorf("process %+v", p)
	}
	if d.say(now.Add(time.Second)); p.Now.CPU != 0 || p.Mem != 1<<20 {
		t.Errorf("a process that is not mentioned has done nothing: %+v", p.Now)
	}
}

func TestReusedPID(t *testing.T) {
	now := boot.Add(time.Hour)
	d, _ := attached(t, now)
	d.say(now, linux(20, 1, 100, "node"))
	old := d.procs[20]
	d.say(now.Add(time.Second), linux(20, 1, 100, "node"), agentproto.Gone{PID: 20}, linux(20, 1, 900, "bash"))
	if p := d.procs[20]; p == old || p.Name != "bash" {
		t.Errorf("process %+v", p)
	}
	d.say(now.Add(2*time.Second), linux(20, 1, 900, "vim")) // the same one runs another program
	if p := d.procs[20]; p.Name != "vim" || p.StartKey != 900 {
		t.Errorf("process %+v", p)
	}
}

// relay is the process that WSL keeps for a program on the Windows side.
func relay(pid int, of uint32) *agentproto.Process { return linux(pid, 1, 50, relayOf(of)) }

func TestAgentLeavesADistroThatNobodyUses(t *testing.T) {
	now := boot
	d, agent := attached(t, now)
	stays := func(during time.Duration) bool {
		for range during / (10 * time.Second) {
			now = now.Add(10 * time.Second)
			if !d.say(now) {
				return false
			}
		}
		return true
	}
	d.say(now, linux(1, 0, 1, "init"), relay(40, 41), linux(41, 40, 51, agentproto.Program), relay(60, 61), linux(61, 60, 70, "bash"))
	if !stays(10 * time.Minute) {
		t.Fatal("it left although a shell is open")
	}
	d.say(now, agentproto.Gone{PID: 60})
	if !stays(time.Minute) {
		t.Error("it left at once")
	}
	if stays(2 * time.Minute) {
		t.Error("it keeps the distro alive")
	}
	d.Detach(now)

	// If the distro goes on without the agent, something else needs it, but
	// only until someone uses it again.
	comeBack := func(boot string) {
		d = d.r.Attach("Ubuntu", agent, now)
		d.say(now, agentproto.Boot{ID: boot}, linux(1, 0, 1, "init"), relay(40, 41), linux(41, 40, 51, agentproto.Program))
	}
	comeBack("")
	if !stays(time.Hour) {
		t.Error("it left the same distro again")
	}
	d.say(now, relay(70, 71), linux(71, 70, 900, "bash"))
	if !stays(time.Minute) {
		t.Error("it left although a shell is open again")
	}
	d.say(now, agentproto.Gone{PID: 70})
	if stays(3 * time.Minute) {
		t.Error("it keeps the distro alive after the shell was closed")
	}
	d.Detach(now)
	comeBack("another start of the virtual machine")
	if stays(3 * time.Minute) {
		t.Error("it stays in a distro that was restarted")
	}
}

// When the agent starts again, it finds the same processes, and they must not
// be listed twice.
func TestProcessesKeepTheirKey(t *testing.T) {
	now := boot.Add(time.Hour)
	d, agent := attached(t, now)
	key := func(bootID string, late time.Duration) string {
		d.Receive(agentproto.Boot{ID: bootID}, now)
		d.Receive(linux(20, 1, 1234, "node"), now)
		d.Receive(agentproto.Frame{Time: now.Sub(boot).Milliseconds()}, now.Add(late))
		return processKey("Ubuntu", &d.procs[20].Def)
	}
	first := key("a", 0)
	d.Detach(now)
	d = d.r.Attach("Ubuntu", agent, now)
	if again := key("a", 7*time.Millisecond); again != first {
		t.Errorf("it was %s, and now it is %s", first, again)
	}
	d.Detach(now)
	d = d.r.Attach("Ubuntu", agent, now)
	if other := key("b", 0); other == first {
		t.Error("the same PID after a restart of WSL is taken for the same process")
	}
}

func TestAgentStaysIfThisWSLWorksInAnotherWay(t *testing.T) {
	now := boot
	d, _ := attached(t, now)
	d.say(now, linux(1, 0, 1, "init"), linux(41, 1, 51, agentproto.Program))
	if !d.say(now.Add(time.Hour)) {
		t.Error("it left without knowing whether anyone uses the distro")
	}
}

func machine(cpu uint64) *agentproto.VM {
	return &agentproto.VM{CPU: cpu, MemTotal: 16 << 20, MemUsed: 6 << 20, Threads: 4}
}

// All distros share one virtual machine, so its numbers must count only once.
func TestOneDistroReportsForAll(t *testing.T) {
	now := boot
	ubuntu, _ := attached(t, now)
	r := ubuntu.r
	ubuntu.say(now, machine(100))
	if r.reporter() != ubuntu {
		t.Error("the only one does not report")
	}
	debian := r.Attach("Debian", newFakeAgent(), now)
	debian.say(now, machine(110))
	now = now.Add(time.Second)
	debian.say(now, machine(310))
	ubuntu.say(now, machine(300))
	if r.reporter() != ubuntu {
		t.Error("another one has taken over")
	}
	if got := ubuntu.totals; len(got) != history.NumVMTotals || got[history.VMCPU] != 200 || got[history.VMMem] != 6<<20 {
		t.Errorf("totals %v", got)
	}
	a := r.aggregate(span{now.Add(-time.Second).UnixMilli(), 1000, 1}, ownerKey, nil, false)
	if a.VM[history.VMCPU][0] != 200 || a.VMLength[0] != 1000 {
		t.Errorf("the history has %v µs in %v ms", a.VM[history.VMCPU][0], a.VMLength[0])
	}
	ubuntu.Detach(now)
	if r.reporter() != debian {
		t.Error("nobody has taken over")
	}
}

func TestLastWordsOfAnAgent(t *testing.T) {
	now := boot
	d, _ := attached(t, now)
	r := d.r
	d.say(now, linux(20, 1, 100, "chrome"), &agentproto.Usage{PID: 20, Mem: 3 << 20}, machine(1))
	d.Receive(agentproto.OOM{Name: "MainThread", Mem: 3 << 20}, now)
	d.Detach(now)
	if len(r.events.list) != 1 {
		t.Fatalf("%d events", len(r.events.list))
	}
	if e := r.events.list[0]; e.Kind != outOfMem || e.Text != "WSL out of memory, stopped Node" || e.Name != "Chrome" || e.Value != 3 {
		t.Errorf("event %+v", e)
	}
	if len(r.distros) != 0 {
		t.Error("it is still there")
	}
}

func TestSettingsReachTheAgents(t *testing.T) {
	d, agent := attached(t, boot)
	if err := d.r.change(Settings{Guard: true, GuardGB: 2}); err != nil {
		t.Fatal(err)
	}
	want := []string{agentproto.Guard(0), agentproto.Every(2000), agentproto.Guard(2 << 20)}
	if !slices.Equal(agent.commands, want) {
		t.Errorf("commands %q, want %q", agent.commands, want)
	}
}

// An agent that says nothing for a long time is stuck, but not if the PC slept.
func TestSilentAgentsAreClosed(t *testing.T) {
	now := boot
	d, agent := attached(t, now)
	r := d.r
	d.say(now, machine(1))
	step := func(by time.Duration) {
		now = now.Add(by)
		r.Step(now)
	}
	step(0)
	step(time.Second)
	step(8 * time.Hour) // of which the PC was awake for a second
	if e := r.events.newest(vmStalled, func(*Event) bool { return true }); e != nil {
		t.Errorf("event %+v", e)
	}
	select {
	case <-agent.closed:
		t.Fatal("closed after sleep")
	case <-time.After(20 * time.Millisecond):
	}
	for range 6 * 60 {
		step(time.Second)
	}
	if e := r.events.newest(vmStalled, func(*Event) bool { return true }); e == nil || e.Value < 300 {
		t.Errorf("event %+v", e)
	}
	<-agent.closed
}

func TestHistoryOfADistro(t *testing.T) {
	now := boot.Add(time.Hour)
	d, _ := attached(t, now)
	r := d.r
	d.say(now, linux(1, 0, 1, "init"), linux(20, 1, 100, "node"), &agentproto.Usage{PID: 20, Mem: 1 << 20})
	for range 10 {
		now = now.Add(time.Second)
		d.say(now, &agentproto.Usage{PID: 20, Mem: 1 << 20, CPU: 500_000})
	}
	d.Detach(now)
	a := r.aggregate(span{now.Add(-10 * time.Second).UnixMilli(), 1000, 12}, processKey, nil, false)
	g := a.Groups[processKey("Ubuntu", &d.procs[20].Def)]
	if g == nil {
		t.Fatalf("groups %v", slices.Collect(maps.Keys(a.Groups)))
	}
	if cpu, mem := g.Score[history.CPU], g.Score[history.Mem]; cpu != 5e6 || mem != 10_000<<20 {
		t.Errorf("CPU %v, memory %v", cpu, mem)
	}
}

func TestVMIsLeftOutWhileItsInsideIsKnown(t *testing.T) {
	now := boot
	r, pc := newTest(t)
	pc.start(8, "vmmem", 4096)
	r.Step(now)
	count := func() (n int) {
		for p := range r.running() {
			if p.Owner == process.OwnerVM {
				n++
			}
		}
		return n
	}
	if !r.vmUp || count() != 1 {
		t.Errorf("up %v, %d processes", r.vmUp, count())
	}
	r.Attach("Ubuntu", newFakeAgent(), now)
	if count() != 0 {
		t.Error("its memory counts twice")
	}
}
