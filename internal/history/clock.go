package history

import "time"

// clock tells the time by which something is too old to keep. The clock of a
// PC can be wrong by days for a while, and that must not cost the history. So
// a jump is only believed once it has held for an hour.
type clock struct {
	believed int64 // Unix time in ms, or 0 at the very beginning
	jumped   int64 // when the clock of the PC has left it behind, or 0
}

// look takes in the time of a tick.
func (c *clock) look(now int64) {
	const patience = int64(time.Hour / time.Millisecond)
	off, held := max(now, c.believed)-min(now, c.believed), now-c.jumped
	switch {
	case c.believed == 0, off < patience, c.jumped != 0 && held >= patience:
		c.believed, c.jumped = now, 0
	case c.jumped == 0 || held < 0:
		c.jumped = now
	}
}
