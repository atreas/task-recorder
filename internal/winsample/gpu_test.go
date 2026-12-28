//go:build windows

package winsample

import (
	"testing"
	"time"

	"github.com/atreas/task-recorder/internal/history"
	"github.com/atreas/task-recorder/internal/process"
	"github.com/atreas/task-recorder/internal/winapi"
)

func TestEngineNames(t *testing.T) {
	want := engineUser{engineID{card: 0x1_0000FFEB, part: 2, node: 14}, 1234}
	if got, ok := engineOf(winapi.UTF16("pid_1234_luid_0x00000001_0x0000FFEB_phys_2_eng_14_engtype_Copy")); !ok || got != want {
		t.Errorf("got %+v, %v", got, ok)
	}
	for _, name := range []string{"", "_Total", "pid_", "pid_12", "pid_12_luid_0x", "pid_12_luid_0x1_0x2", "pid_12_luid_0x1_0x2_phys_0", "pid_12_luid_0x1_0x2_phys_0_eng"} {
		if got, ok := engineOf(winapi.UTF16(name)); ok {
			t.Errorf("%q is %+v", name, got)
		}
	}
}

// The GPU is as busy as its busiest engine, and a process uses as much of it as
// of the engine that it uses most.
func TestAddUp(t *testing.T) {
	const second = 1_000_000
	m := gpuMeter{cards: map[luid]*card{1: {}, 2: {}}, engines: map[engineID]uint64{}, last: map[engineUser]uint64{}}
	draw, video, other := engineID{card: 1}, engineID{card: 1, node: 1}, engineID{card: 2}
	add := func(times map[engineUser]uint64) (history.GPULoad, uint64, *process.Proc) {
		m.next = map[engineUser]uint64{}
		for user, t := range times { // in µs
			m.next[user] = t * hundredNs
		}
		p := &process.Proc{}
		load, guests := m.addUp(second, map[uint32]*process.Proc{7: p})
		return load, guests, p
	}
	if load, guests, p := add(map[engineUser]uint64{{draw, 7}: 5 * second, {draw, 0}: 9 * second}); load != (history.GPULoad{}) || guests != 0 || p.Now.GPU != 0 {
		t.Errorf("the first sample is only the baseline: %+v, %d, %d", load, guests, p.Now.GPU)
	}
	load, guests, p := add(map[engineUser]uint64{
		{draw, 7}: 5*second + 100_000, {draw, 8}: 200_000, {draw, 0}: 9*second + 300_000, {video, 7}: 400_000, {other, 8}: 50_000,
	})
	if load != (history.GPULoad{Known: true, Used: 600_000}) || guests != 300_000 || p.Now.GPU != 400_000 || p.PendGPU != 400_000 {
		t.Errorf("load %+v, guests %d, process %d, to write %d", load, guests, p.Now.GPU, p.PendGPU)
	}
	if m.cards[1].Busy != 6000 || m.cards[2].Busy != 500 {
		t.Errorf("cards %+v %+v", m.cards[1], m.cards[2])
	}
	// One of two guests has ended, and the processes have done nothing.
	load, guests, p = add(map[engineUser]uint64{{draw, 7}: 5*second + 100_000, {draw, 0}: 4 * second})
	if load != (history.GPULoad{Known: true}) || guests != 0 || p.Now.GPU != 0 || m.cards[1].Busy != 0 {
		t.Errorf("an idle second: load %+v, guests %d, process %d, card %+v", load, guests, p.Now.GPU, m.cards[1])
	}
	if load, _, _ = add(map[engineUser]uint64{{draw, 7}: 50 * second}); load.Used != second {
		t.Errorf("used %d µs of a second", load.Used)
	}
}

func TestGPUOfThisPC(t *testing.T) {
	s := New()
	if x := s.Sample(time.Now()); x.GPU.Known {
		t.Error("the first sample is only the baseline")
	}
	time.Sleep(300 * time.Millisecond)
	x := s.Sample(time.Now())
	if !x.GPU.Known {
		t.Skip("there is no GPU, or no counters for it")
	}
	length := uint64(x.Length) * 1000
	if x.GPU.Used > length || x.OtherGPU > x.GPU.Used {
		t.Errorf("used %d and %d of %d µs", x.GPU.Used, x.OtherGPU, length)
	}
	for _, p := range s.Procs() {
		if p.Now.GPU > x.GPU.Used || p.PendGPU != p.Now.GPU {
			t.Errorf("%s used %d of %d µs, %d to write", p.Name, p.Now.GPU, x.GPU.Used, p.PendGPU)
		}
	}
	cards := s.Machine().GPUs
	for _, c := range cards {
		if c.Name == "" || c.Busy < 0 || c.Busy > 10_000 || c.Memory < 0 {
			t.Errorf("unlikely card: %+v", c)
		}
	}
	if len(cards) == 0 {
		t.Error("no cards")
	}
}

// Without the counters nothing is known, and that is not the same as idle.
func TestWithoutGPUCounters(t *testing.T) {
	var m gpuMeter
	for range 2 {
		if load, other := m.sample(1000, map[uint32]*process.Proc{}); load.Known || other != 0 || len(m.list()) != 0 {
			t.Errorf("load %+v, other %d", load, other)
		}
	}
}
