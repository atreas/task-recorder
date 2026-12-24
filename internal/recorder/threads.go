//go:build windows

package recorder

import "slices"

// threadTick is what each thread of the processor did in one sample.
type threadTick struct {
	End    int64 `json:"end"`
	Length int64 `json:"length"`
	Loads  []int `json:"loads"` // in %
}

// threadLog is the last minute of it, the oldest first. It is only there so
// that the window can show it at once, and none of it is ever written to disk.
type threadLog []threadTick

func (l *threadLog) add(t threadTick) {
	const kept = 70_000 // ms; what the window shows ends a little in the past
	if t.Loads == nil {
		return
	}
	*l = slices.DeleteFunc(*l, func(old threadTick) bool {
		return old.End <= t.End-kept || old.End >= t.End // then the clock was set back
	})
	*l = append(*l, t)
}

// newest returns a copy of the last one, or nil.
func (l threadLog) newest() *threadTick {
	if len(l) == 0 {
		return nil
	}
	t := l[len(l)-1]
	return &t
}
