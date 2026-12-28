//go:build windows

package recorder

import (
	"slices"
	"time"
)

// Kind says what an event is about. The window has an icon for each.
type Kind string

const (
	busyCPU   Kind = "cpu"
	busyDisk  Kind = "disk"
	busyNet   Kind = "net"
	busyGPU   Kind = "gpu"
	swapping  Kind = "swap"
	vmFull    Kind = "wslmem"
	vmStalled Kind = "stall"
	grown     Kind = "grow"
	outOfMem  Kind = "oom"
	guarded   Kind = "guard"
)

// Event is something out of the ordinary that the window offers to jump to.
type Event struct {
	Kind  Kind    `json:"kind"`
	Start int64   `json:"start"`
	End   int64   `json:"end"` // 0 while it lasts
	Peak  int64   `json:"peak"`
	Value float64 `json:"value"` // at the peak
	Who   string  `json:"who"`   // key of the group that did most of it
	Name  string  `json:"name"`
	Text  string  `json:"text"`

	// The person has seen enough of it. It is kept, because if it still goes
	// on, it would come back as a new event at once.
	Cleared bool `json:"cleared,omitempty"`
}

// culprit finds the group behind something. It is only called when needed.
type culprit func() (key, name string)

const mostEvents = 400

type eventLog struct {
	list      []*Event
	detectors map[Kind]*detector
}

func newEventLog() eventLog {
	d := map[Kind]*detector{}
	for _, x := range []detector{
		{kind: busyCPU, text: "CPU busy", on: 85, off: 65, need: 7000},    // %
		{kind: busyDisk, text: "Disk busy", on: 150, off: 75, need: 9000}, // MB/s
		{kind: busyNet, text: "Network busy", need: 9000},                 // Mb/s, see setNetwork
		{kind: busyGPU, text: "GPU busy", on: 85, off: 65, need: 7000},    // %
		{kind: swapping, text: "Heavy swapping", on: 50, off: 20, need: 5000},
		{kind: vmFull, text: "WSL nearly full", on: 92, off: 85, need: 3000},
		{kind: vmStalled, text: "WSL not responding", on: 10, off: 5, need: 1500}, // seconds
	} {
		d[x.kind] = &x
	}
	return eventLog{detectors: d}
}

// finish ends the events that lasted when the recorder stopped. The list comes
// from a file, which can hold anything.
func (l *eventLog) finish() {
	l.list = slices.DeleteFunc(l.list, func(e *Event) bool { return e == nil })
	for _, e := range l.list {
		if e.End == 0 {
			e.End = max(1, e.Peak)
		}
	}
}

// forget drops the events that ended before a time.
func (l *eventLog) forget(before time.Time) {
	l.list = slices.DeleteFunc(l.list, func(e *Event) bool { return e.End != 0 && e.End < before.UnixMilli() })
}

// clear hides the events that began up to a time. Later ones are not in the list
// that the person has seen.
func (l *eventLog) clear(until int64) {
	for _, e := range l.list {
		e.Cleared = e.Cleared || e.Start <= until
	}
}

func (l *eventLog) add(e *Event) {
	l.list = append(l.list, e)
	if n := len(l.list); n > mostEvents {
		l.list = l.list[n-mostEvents:]
	}
}

// happened adds an event without a duration.
func (l *eventLog) happened(kind Kind, now int64, value float64, text string, who culprit) {
	e := &Event{Kind: kind, Start: now, End: now, Peak: now, Value: value, Text: text}
	if who != nil {
		e.Who, e.Name = who()
	}
	l.add(e)
}

// newest returns the last event of a kind that ok accepts.
func (l *eventLog) newest(kind Kind, ok func(*Event) bool) *Event {
	for i := len(l.list) - 1; i >= 0; i-- {
		if e := l.list[i]; e.Kind == kind && ok(e) {
			return e
		}
	}
	return nil
}

// grew notes a sudden growth of memory. One that goes on stays one event.
func (l *eventLog) grew(now int64, who, name string, gb float64) {
	const together = 10 * 60_000
	e := l.newest(grown, func(e *Event) bool { return e.Who == who && now-e.End < together })
	if e == nil {
		l.happened(grown, now, gb, "Memory grew to", func() (string, string) { return who, name })
		return
	}
	e.End = now
	if gb > e.Value {
		e.Value, e.Peak = gb, now
	}
}

// detector turns a value that is measured again and again into events. It
// takes a while above one limit to start one, and below a lower limit to end
// it, so that a value around the limit does not make many.
type detector struct {
	kind    Kind
	text    string
	on, off float64
	need    int64 // ms above on, or below off, before it counts

	since  int64 // when the value went above on
	spent  int64 // ms beyond the limit so far
	active *Event
}

// feed takes in a value that was measured over length ms up to now, which is
// Unix time in ms.
func (l *eventLog) feed(kind Kind, now, length int64, value float64, who culprit) {
	d := l.detectors[kind]
	if d.active == nil && !l.starts(d, now, length, value) {
		return
	}
	if e := d.active; value > e.Value {
		e.Value, e.Peak = value, now
		e.Who, e.Name = who()
	}
	if value >= d.off {
		d.spent = 0
		return
	}
	if d.spent += length; d.spent >= d.need {
		l.end(kind, now)
	}
}

// starts says whether an event has begun. One that ended just before is
// carried on, unless it was cleared.
func (l *eventLog) starts(d *detector, now, length int64, value float64) bool {
	const together = 120_000
	if value < d.on {
		d.spent = 0
		return false
	}
	if d.spent == 0 {
		d.since = now - length
	}
	if d.spent += length; d.spent < d.need {
		return false
	}
	d.spent = 0
	if e := l.newest(d.kind, func(*Event) bool { return true }); e != nil && !e.Cleared && e.End != 0 && d.since-e.End < together {
		e.End = 0
		d.active = e
		return true
	}
	start := d.since
	if d.kind == vmStalled { // the value itself says for how long
		start = now - int64(value*1000)
	}
	d.active = &Event{Kind: d.kind, Start: start, Text: d.text}
	l.add(d.active)
	return true
}

// end closes the active event of a kind, if there is one.
func (l *eventLog) end(kind Kind, now int64) {
	if d := l.detectors[kind]; d.active != nil {
		d.active.End, d.active, d.spent = now, nil, 0
	}
}

// setNetwork says what counts as a busy network.
func (l *eventLog) setNetwork(fullMbps float64) {
	d := l.detectors[busyNet]
	d.on, d.off = fullMbps*.8, fullMbps*.4
}
