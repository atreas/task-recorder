package history

import "testing"

func TestClock(t *testing.T) {
	const (
		start = 1_000_000_000_000
		hour  = 60 * minute
		day   = 24 * hour
	)
	type look struct{ at, want int64 } // since start
	for name, looks := range map[string][]look{
		"goes on":              {{minute, minute}, {50 * minute, 50 * minute}},
		"ahead for a moment":   {{8 * day, 0}, {minute, minute}, {9 * day, minute}, {2 * minute, 2 * minute}},
		"back for a moment":    {{-8 * day, 0}, {minute, minute}},
		"ahead for good":       {{8 * day, 0}, {8*day + 59*minute, 0}, {8*day + hour, 8*day + hour}, {8*day + 61*minute, 8*day + 61*minute}},
		"back for good":        {{-8 * day, 0}, {-8*day + hour, -8*day + hour}},
		"corrected in steps":   {{9 * day, 0}, {8 * day, 0}, {8*day + hour, 8*day + hour}},
		"asleep every evening": {{10 * hour, 0}, {20 * hour, 20 * hour}},
	} {
		c := clock{believed: start}
		for i, l := range looks {
			if c.look(start + l.at); c.believed-start != l.want {
				t.Errorf("%s, look %d: %d, want %d", name, i, c.believed-start, l.want)
			}
		}
	}
}
