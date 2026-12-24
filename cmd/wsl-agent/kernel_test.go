//go:build linux

package main

import (
	"bufio"
	"fmt"
	"io"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"testing"
)

// kernel plays the part of Linux: it runs made-up processes, and shows them in
// a /proc of its own.
type kernel struct {
	t       *testing.T
	proc    string // the folder
	tasks   []*task
	lastPID int
	clock   uint64
	cpu, io uint64 // that all tasks together have used
}

type task struct {
	pid                    int
	parent                 *task
	adopts                 bool // orphans, like PR_SET_CHILD_SUBREAPER
	zombie                 bool
	start, cpu, io, faults uint64
	childCPU, childFaults  uint64
	name                   string
}

func newKernel(t *testing.T) *kernel {
	k := &kernel{t: t, proc: t.TempDir()}
	k.tasks = []*task{k.fork(nil, "init")}
	k.tasks[0].adopts = true
	return k
}

func (k *kernel) fork(parent *task, name string) *task {
	k.lastPID++
	k.clock++
	x := &task{pid: k.lastPID, parent: parent, start: k.clock, faults: 1, name: name}
	if parent != nil {
		k.tasks = append(k.tasks, x)
	}
	k.show(x)
	return x
}

func (k *kernel) work(x *task, cpu, io uint64) {
	x.cpu, x.io, x.faults = x.cpu+cpu, x.io+io, x.faults+1
	k.cpu, k.io = k.cpu+cpu, k.io+io
	k.show(x)
}

// exit leaves a zombie behind until reap is called. Its children go to the
// next ancestor that adopts orphans, which reaps the ones that have ended.
func (k *kernel) exit(x *task) {
	x.zombie = true
	k.show(x)
	heir := x.parent
	for !heir.adopts || heir.zombie {
		heir = heir.parent
	}
	for _, child := range append([]*task(nil), k.tasks...) {
		if child.parent == x {
			child.parent = heir
			k.show(child)
			if child.zombie {
				k.reap(child)
			}
		}
	}
}

func (k *kernel) reap(x *task) {
	p := x.parent
	p.childCPU += x.cpu + x.childCPU
	p.childFaults += x.faults + x.childFaults
	p.io += x.io
	k.show(p)
	for i := range k.tasks {
		if k.tasks[i] == x {
			k.tasks = append(k.tasks[:i], k.tasks[i+1:]...)
			break
		}
	}
	for _, file := range k.files(x) { // whoever has them open gets nothing more either
		if err := os.Truncate(file, 0); err != nil {
			k.t.Fatal(err)
		}
	}
	if err := os.RemoveAll(k.dir(x)); err != nil {
		k.t.Fatal(err)
	}
}

func (k *kernel) dir(x *task) string { return filepath.Join(k.proc, fmt.Sprint(x.pid)) }

func (k *kernel) files(x *task) []string {
	return []string{filepath.Join(k.dir(x), "stat"), filepath.Join(k.dir(x), "io")}
}

func (k *kernel) show(x *task) {
	state, parent := "S", 0
	if x.zombie {
		state = "Z"
	}
	if x.parent != nil {
		parent = x.parent.pid
	}
	for name, text := range map[string]string{
		"stat": fmt.Sprintf("%d (%s) %s %d 0 0 0 -1 0 %d %d 0 0 %d 0 %d 0 20 0 1 0 %d 0 0\n", x.pid, x.name, state, parent, x.faults, x.childFaults, x.cpu, x.childCPU, x.start),
		"io":   fmt.Sprintf("rchar: 1\nread_bytes: %d\nwrite_bytes: 0\n", x.io),
	} {
		if err := os.MkdirAll(k.dir(x), 0o700); err != nil {
			k.t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(k.dir(x), name), []byte(text), 0o600); err != nil {
			k.t.Fatal(err)
		}
	}
}

// something happens to one of the processes.
func (k *kernel) something(r *rand.Rand) {
	x := k.tasks[r.IntN(len(k.tasks))]
	switch dice := r.IntN(10); {
	case x.zombie:
		k.reap(x)
	case dice < 4:
		k.work(x, r.Uint64N(50), r.Uint64N(1_000_000))
	case dice < 7 && len(k.tasks) < 40:
		child := k.fork(x, "task")
		child.adopts = r.IntN(8) == 0
		k.work(child, r.Uint64N(50), r.Uint64N(1_000_000))
	case x.pid != 1:
		k.exit(x)
		if r.IntN(3) > 0 {
			k.reap(x)
		}
	}
}

// watch takes a sample and adds up what it says. between is called before each
// process is looked at: Linux does not stand still for the agent.
func (k *kernel) watch(s *sampler, between func()) (cpu, io uint64, by map[int]uint64) {
	s.onLook = between
	s.sample()
	by = map[int]uint64{}
	for _, p := range s.running {
		cpu, io = cpu+p.pending.CPU/usPerClockTick, io+p.pending.Disk
		by[p.pid] = p.pending.CPU / usPerClockTick
		p.pending.CPU, p.pending.Disk = 0, 0
	}
	return cpu, io, by
}

func samplerFor(k *kernel) *sampler {
	s := newSampler(bufio.NewWriter(io.Discard))
	s.root = k.proc
	k.t.Cleanup(func() {
		for _, p := range s.running {
			s.forget(p)
		}
	})
	return s
}

// Random things happen here, also while the agent looks. When several processes
// end in such a moment, it cannot always tell which amount was for which of
// them. Hence the tolerance, which few seeds need.
func TestEverythingIsCountedOnce(t *testing.T) {
	const tolerance = 0.01
	for seed := range uint64(20) {
		t.Run(fmt.Sprint("seed ", seed), func(t *testing.T) {
			t.Parallel()
			r := rand.New(rand.NewPCG(seed, 0))
			k := newKernel(t)
			for range 60 {
				k.something(r)
			}
			s := samplerFor(k)
			k.watch(s, func() {})
			k.cpu, k.io = 0, 0 // what came before the agent does not count
			var cpu, disk uint64
			take := func(between func()) {
				c, d, _ := k.watch(s, between)
				cpu, disk = cpu+c, disk+d
			}
			for range 100 {
				for range r.IntN(30) {
					k.something(r)
				}
				take(func() {
					if r.IntN(4) == 0 {
						k.something(r)
					}
				})
			}
			for range recheckEvery + 2 { // until every amount has arrived
				take(func() {})
			}
			if off := float64(cpu)/float64(k.cpu) - 1; math.Abs(off) > tolerance {
				t.Errorf("counted %d ticks of %d", cpu, k.cpu)
			}
			if off := float64(disk)/float64(k.io) - 1; math.Abs(off) > tolerance {
				t.Errorf("counted %d bytes of %d", disk, k.io)
			}
		})
	}
}

// Tests in a browser often end with all of its processes being killed at once.
// The terminal's relay adopts and reaps them, and must not get their CPU time.
func TestOrphansAreNotCountedAgain(t *testing.T) {
	k := newKernel(t)
	relay := k.fork(k.tasks[0], "Relay(3)")
	relay.adopts = true
	runner := k.fork(relay, "node")
	browser := k.fork(runner, "chrome")
	pages := []*task{k.fork(browser, "chrome"), k.fork(browser, "chrome"), k.fork(browser, "chrome")}
	s := samplerFor(k)
	k.watch(s, func() {})
	for range 3 {
		for _, page := range pages {
			k.work(page, 1000, 0)
		}
		k.work(browser, 200, 0)
		k.watch(s, func() {})
	}
	k.exit(browser)
	k.reap(browser)
	for _, page := range pages {
		k.work(page, 5, 0) // the last bit, which nobody has seen yet
		k.exit(page)
		k.reap(page)
	}
	var more uint64
	for range 4 {
		cpu, _, by := k.watch(s, func() {})
		more += cpu
		if by[runner.pid] > 0 {
			t.Errorf("the runner got %d ticks", by[runner.pid])
		}
	}
	if more != 15 {
		t.Errorf("%d ticks were counted after the end, want the 15 that were new", more)
	}
}
