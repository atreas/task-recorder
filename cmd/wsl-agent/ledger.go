//go:build linux

package main

import "slices"

// ledger tells what a process used itself from what it was handed for others.
//
// When a process has ended and is reaped, Linux adds all that it and its own
// children ever used to whoever reaps it: its parent or, if that has ended as
// well, an ancestor that adopts orphans. Most of it was already counted while
// the process ran. Only the rest belongs to the receiver: the last moment, and
// children that came and went between two samples.
//
// So when a process is gone, all that was counted for it is claimed, and what
// others receive is held against the claims first. Every sample looks at
// parents before their children. That way an amount never shows up before the
// claim to it, but it can follow in the next sample. A claim that is still
// open then is for a child that nobody waited for, and lapses.
type ledger struct {
	received uint64 // in this sample
	children claims // to what the process itself receives
	orphans  claims // to what it or any of its ancestors receives
}

// What there is a ledger for.
const (
	cpuTime     = iota // in clock ticks
	diskTraffic        // in bytes
	ledgerKinds
)

// claims are what is still open of those made in this sample, and in the one
// before.
type claims struct{ now, before uint64 }

// meet takes from what was received to meet a claim, but leaves the amount
// keep alone.
func (l *ledger) meet(claim *uint64, keep uint64) {
	met := min(l.received-min(keep, l.received), *claim)
	l.received -= met
	*claim -= met
}

// bequeath claims from its parent what was counted for p, which is gone. What
// p itself had yet to receive goes to one of its ancestors now.
func (p *proc) bequeath() {
	if p.parent == nil {
		return
	}
	for kind, used := range [ledgerKinds]uint64{cpuTime: p.cpu + p.childCPU, diskTraffic: p.disk} {
		l, heir := &p.ledgers[kind], &p.parent.ledgers[kind]
		heir.children.now += used
		heir.orphans.now += l.children.now + l.children.before + l.orphans.now + l.orphans.before
	}
}

// settle closes the sample. What a process has received and nobody has claimed
// counts as its own.
func (s *sampler) settle() {
	for kind := range ledgerKinds {
		// The older claims come first, because they are about to lapse. The new
		// ones can still be met in the next sample.
		for _, p := range s.running {
			l := &p.ledgers[kind]
			l.meet(&l.children.before, 0)
			if p.zombie { // an ancestor has adopted its children
				l.orphans.now += l.children.now
				l.orphans.before += l.children.before
				l.children = claims{}
			}
		}
		for _, p := range s.running {
			l := &p.ledgers[kind]
			for a := p; a != nil && l.orphans.before > 0; a = a.parent {
				other := &a.ledgers[kind]
				other.meet(&l.orphans.before, other.children.now)
			}
			for a := p; a != nil && l.orphans.before > 0; a = a.parent {
				a.ledgers[kind].meet(&l.orphans.before, 0)
			}
		}
		for _, p := range s.running {
			l := &p.ledgers[kind]
			l.meet(&l.children.now, 0)
		}
		for _, p := range s.running {
			l := &p.ledgers[kind]
			for a := p; a != nil && l.orphans.now > 0; a = a.parent {
				a.ledgers[kind].meet(&l.orphans.now, 0)
			}
		}
	}
	for _, p := range s.running {
		p.pending.CPU += p.ledgers[cpuTime].close() * usPerClockTick
		p.pending.Disk += p.ledgers[diskTraffic].close()
	}
}

// close returns what is left of the amount that was received.
func (l *ledger) close() uint64 {
	own := l.received
	*l = ledger{children: claims{before: l.children.now}, orphans: claims{before: l.orphans.now}}
	return own
}

// bury removes the processes that have ended, children before their parents, so
// that claims get all the way up.
func (s *sampler) bury() {
	for _, p := range slices.Backward(s.running) {
		if p.ended {
			p.bequeath()
			s.forget(p)
		}
	}
	s.running = slices.DeleteFunc(s.running, func(p *proc) bool { return p.ended })
}
