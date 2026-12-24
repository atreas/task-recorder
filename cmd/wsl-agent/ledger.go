//go:build linux

package main

// When a process is reaped, Linux adds all CPU time that it and its children
// ever used to its parent. Most of that was already counted while the child
// was alive. Only the rest, from children too short-lived to be seen, belongs
// to the parent.
//
// ledger tells the two apart, in clock ticks. The reaping and the
// disappearance can show up one sample apart in either order, so new amounts
// wait one sample before they are believed.
type ledger struct {
	owed    uint64 // counted for ended children, and still to arrive
	reaped  uint64 // arrived in this sample
	waiting uint64 // arrived in the one before
}

// settle returns what belongs to the process itself.
func (l *ledger) settle() uint64 {
	for _, arrived := range []*uint64{&l.waiting, &l.reaped} {
		known := min(l.owed, *arrived)
		l.owed -= known
		*arrived -= known
	}
	own := l.waiting
	l.waiting, l.reaped = l.reaped, 0
	return own
}

// passOn returns what the parent of an ended process will receive that has
// been counted already. used is all CPU time the process and its children took.
func (l *ledger) passOn(used uint64) uint64 {
	used += l.owed
	return used - min(used, l.waiting+l.reaped)
}

// settleDisk does the same for bytes. They are passed up into the same counter
// as the parent's own, which is read at least every recheckEvery samples. A
// claim that has not arrived long after that never will: the parent told Linux
// to forget its children.
func (p *proc) settleDisk(tick uint32) {
	known := min(p.diskOwed, p.diskNew)
	p.diskOwed -= known
	p.pending.Disk += p.diskNew - known
	p.diskNew = 0
	if tick-p.diskOwedSince > 2*recheckEvery {
		p.diskOwed = 0
	}
}
