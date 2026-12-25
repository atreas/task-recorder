//go:build windows

package recorder

import (
	"testing"
	"time"
)

func nobody() (string, string) { return "", "" }

func TestEventsMergeAndEnd(t *testing.T) {
	l := newEventLog()
	const start, length = 1_000_000, 2000
	now := int64(start)
	feed := func(value float64, times int) {
		for range times {
			now += length
			l.feed(busyCPU, now, length, value, func() (string, string) { return "k", "Name" })
		}
	}
	feed(99, 3)
	feed(10, 1)
	if len(l.list) != 0 {
		t.Fatal("a blip should not count")
	}
	began := now
	feed(90, 5)
	feed(97, 1)
	feed(10, 5)
	feed(95, 5) // again within two minutes: the same event
	feed(10, 5)
	if len(l.list) != 1 {
		t.Fatalf("events %+v", l.list)
	}
	if e := l.list[0]; e.Start != began || e.Value != 97 || e.End == 0 || e.Name != "Name" {
		t.Errorf("event %+v, want one from %d with 97", e, began)
	}
	feed(10, 100)
	feed(95, 5)
	if len(l.list) != 2 {
		t.Error("a later one is a new event")
	}
}

// A single sample is enough if it is long.
func TestSlowSamplesCount(t *testing.T) {
	l := newEventLog()
	l.feed(busyCPU, 60_000, 30_000, 99, nobody)
	if len(l.list) != 1 || l.list[0].Start != 30_000 {
		t.Errorf("events %+v", l.list)
	}
}

func TestStallStartsWhenWSLWentQuiet(t *testing.T) {
	l := newEventLog()
	const start, step = 1_000_000, 20_000
	for i, silent := range []float64{2, 4, 9, 12, 60, 140, 2, 2} {
		l.feed(vmStalled, start+int64(i)*step, step, silent, nobody)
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
	l.grew(1000, "Ubuntu|s:a", "A", 6)
	l.grew(2000, "Ubuntu|s:a", "A", 15)
	l.grew(3000, "Ubuntu|s:a", "A", 9)
	l.grew(3000, "@win|a:b", "B", 7)
	if len(l.list) != 2 {
		t.Fatalf("events %+v", l.list)
	}
	if e := l.list[0]; e.Value != 15 || e.Peak != 2000 || e.End != 3000 || l.list[1].Name != "B" {
		t.Errorf("event %+v", e)
	}
}

func TestOldEventsAreForgotten(t *testing.T) {
	l := newEventLog()
	l.list = []*Event{nil, {Start: 1}, {Start: 1, Peak: 900}, {Start: 1, Peak: 2, End: 999}, {Start: 1, Peak: 1100}, {Start: 5000, Peak: 6000}}
	l.finish()
	l.add(&Event{Start: 3}) // it lasts since then
	l.forget(time.UnixMilli(1000))
	if len(l.list) != 3 || l.list[0].End != 1100 || l.list[1].End != 6000 || l.list[2].End != 0 {
		t.Errorf("%d events", len(l.list))
	}
}

func TestOnlyTheNewestEventsStay(t *testing.T) {
	l := newEventLog()
	for i := range int64(mostEvents + 5) {
		l.happened(outOfMem, i, 0, "", nil)
	}
	if len(l.list) != mostEvents || l.list[0].Start != 5 {
		t.Errorf("%d events from %d", len(l.list), l.list[0].Start)
	}
}

// What goes on after it was cleared must not come back at once.
func TestClearedEventsStayAway(t *testing.T) {
	l := newEventLog()
	now := int64(1_000_000)
	busy := func(value float64, seconds int) {
		for range seconds {
			now += 1000
			l.feed(busyCPU, now, 1000, value, nobody)
		}
	}
	visible := func() (n int) {
		for _, e := range l.list {
			if !e.Cleared {
				n++
			}
		}
		return n
	}
	busy(99, 10)
	l.grew(now, "Ubuntu|s:a", "A", 6)
	shown := now
	l.happened(outOfMem, now+500, 2, "WSL out of memory", nil) // too late to be seen
	if l.clear(shown); visible() != 1 {
		t.Fatalf("%d events are left, want the one that nobody has seen", visible())
	}
	busy(99, 10)
	l.grew(now, "Ubuntu|s:a", "A", 7)
	if visible() != 1 {
		t.Error("they came back, although nothing new has happened")
	}
	busy(10, 10)
	busy(99, 10)
	if visible() != 2 {
		t.Error("the next time is not shown")
	}
}
