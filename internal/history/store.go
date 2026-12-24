package history

import (
	"cmp"
	"errors"
	"iter"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"
)

const (
	segmentLength = int64(time.Hour / time.Millisecond)
	flushEvery    = 5 // ticks
	clockSlack    = int64(time.Minute / time.Millisecond)

	// MaxBytes and MaxAge limit how much history is kept.
	MaxBytes = 500 << 20
	MaxAge   = 7 * 24 * time.Hour
)

// Store writes history and keeps it within its limits.
type Store struct {
	dir      string
	maxBytes int64
	maxAge   time.Duration
	onError  func(error)

	mu      sync.Mutex
	live    map[string]*segment
	closing sync.WaitGroup
}

// segment is the file a source is being written to.
type segment struct {
	source string
	file   *os.File
	w      *writer
	start  int64
	path   string
	index  map[*Tracked]int
	last   int // the highest index so far
	ticks  int
}

// Open prepares dir and finishes what a crash or a hard stop left open.
// onError, if not nil, hears about files that cannot be written.
func Open(dir string, onError func(error)) (*Store, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	if onError == nil {
		onError = func(error) {}
	}
	s := &Store{dir: dir, live: map[string]*segment{}, maxBytes: MaxBytes, maxAge: MaxAge, onError: onError}
	unfinished, _ := filepath.Glob(filepath.Join(dir, "*_"+liveSuffix))
	for _, p := range unfinished {
		if err := finish(p); err != nil {
			onError(err)
		}
	}
	temporary, _ := filepath.Glob(filepath.Join(dir, "*"+tempSuffix))
	for _, p := range temporary {
		os.Remove(p)
	}
	s.prune()
	return s, nil
}

// Append writes one tick of a source: its totals, the processes that changed
// and the ones that are gone. all yields every running process; it is only
// used when a new segment starts, because a segment needs nothing outside
// itself.
func (s *Store) Append(source string, t *Tick, changed, gone []*Tracked, all iter.Seq[*Tracked]) {
	s.mu.Lock()
	defer s.mu.Unlock()
	g := s.live[source]
	if g != nil && (t.End-g.start >= segmentLength || t.End < g.w.lastEnd-clockSlack) {
		s.rotate(g)
		g = nil
	}
	if g == nil {
		var err error
		if g, err = s.begin(source, t.End-t.Length); err != nil {
			s.onError(err)
			return
		}
		changed = slices.Collect(all)
	}
	for _, p := range gone {
		if i, ok := g.index[p]; ok {
			t.Gone = append(t.Gone, i)
			delete(g.index, p)
		}
	}
	for _, p := range changed {
		i, known := g.index[p]
		if !known {
			if !p.worthKeeping() {
				continue
			}
			g.last++
			i = g.last
			g.index[p] = i
		}
		if !known || p.Redefine {
			g.w.define(i, &p.Def)
			p.Redefine = false
		}
		t.Entries = append(t.Entries, p.take(i))
	}
	slices.SortFunc(t.Entries, func(a, b Entry) int { return cmp.Compare(a.Index, b.Index) })
	g.w.tick(t)
	if g.ticks++; g.ticks%flushEvery == 0 {
		if err := g.w.flush(); err != nil {
			s.onError(err)
		}
	}
}

func (s *Store) begin(source string, start int64) (*segment, error) {
	path := livePath(s.dir, source, start)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, err
	}
	g := &segment{source: source, file: f, w: newWriter(f), start: start, path: path, index: map[*Tracked]int{}}
	s.live[source] = g
	return g, nil
}

// rotate closes a segment and compresses it in the background; s.mu is held.
func (s *Store) rotate(g *segment) {
	delete(s.live, g.source)
	if err := errors.Join(g.w.flush(), g.file.Close()); err != nil {
		s.onError(err)
	}
	s.closing.Go(func() {
		if err := finish(g.path); err != nil {
			s.onError(err)
		}
		s.prune()
	})
}

// flush makes everything written so far visible to readers.
func (s *Store) flush() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, g := range s.live {
		if err := g.w.flush(); err != nil {
			s.onError(err)
		}
	}
}

// Close finishes all segments and waits until they are on disk.
func (s *Store) Close() {
	s.mu.Lock()
	for _, g := range s.live {
		s.rotate(g)
	}
	s.mu.Unlock()
	s.closing.Wait()
}

// Usage returns how many bytes the history takes and when it starts, or 0 if
// it is empty.
func (s *Store) Usage() (bytes, oldest int64) {
	for _, f := range list(s.dir) {
		bytes += f.size
		if oldest == 0 {
			oldest = f.start
		}
	}
	return bytes, oldest
}

// prune deletes what is too old, and the oldest while there is too much. Files
// with every tick go before the one-minute copies.
func (s *Store) prune() {
	files := list(s.dir)
	var total int64
	finished := map[string]bool{}
	for _, f := range files {
		total += f.size
		if f.end != 0 && !f.minute {
			finished[f.hour()] = true
		}
	}
	for _, f := range files {
		// A reader can briefly keep a finished live file from being removed.
		if f.end == 0 && finished[f.hour()] {
			os.Remove(f.path)
		}
	}
	oldest := time.Now().Add(-s.maxAge).UnixMilli()
	for _, minute := range []bool{false, true} {
		for _, f := range files {
			if f.end == 0 || f.minute != minute || f.end >= oldest && total <= s.maxBytes {
				continue
			}
			if os.Remove(f.path) == nil {
				total -= f.size
			}
		}
	}
}
