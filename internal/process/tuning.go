package process

// Priority says who gets the processor first when there is not enough for all.
type Priority string

// The priorities have the names that Task Manager gives them.
const (
	Low         Priority = "low"
	BelowNormal Priority = "below"
	Normal      Priority = "normal"
	AboveNormal Priority = "above"
	High        Priority = "high"
	Realtime    Priority = "realtime" // is only ever read: it can freeze the PC
)

// Tuning is how the processor is shared out to a process.
type Tuning struct {
	Priority Priority // "" is unknown, or not to be changed
	Threads  uint64   // of the processor that it may run on, as bits; 0 is the same
}

// niceness is what Linux has instead: from -20 for the first in line to 19.
var niceness = map[Priority]int{Low: 19, BelowNormal: 10, Normal: 0, AboveNormal: -5, High: -10}

// Nice returns the niceness for a priority that can be chosen.
func (p Priority) Nice() (nice int, ok bool) {
	nice, ok = niceness[p]
	return nice, ok
}

// OfNice returns the priority that comes closest to a niceness.
func OfNice(nice int) Priority {
	switch {
	case nice <= niceness[High]:
		return High
	case nice < niceness[Normal]:
		return AboveNormal
	case nice == niceness[Normal]:
		return Normal
	case nice < 15:
		return BelowNormal
	}
	return Low
}

// CanTune says whether the priority and the threads of p may be changed. That
// ends nothing, so only what the system needs is left alone.
func (p *Proc) CanTune() bool { return p.CanStop(true) }
