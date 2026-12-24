package history

import (
	"cmp"
	"errors"
	"fmt"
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

	mu    sync.Mutex
	live  map[string]*segment
	clock clock // of the ticks

	tidying sync.Mutex // taken before mu
	pending sync.WaitGroup
}

// segment is the file a source is being written to.
type segment struct {
	segmentID
	file  *os.File
	w     *writer
	path  string
	index map[*Tracked]int
	last  int // the highest index so far
	ticks int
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
	temporary, _ := filepath.Glob(filepath.Join(dir, "*"+tempSuffix))
	for _, p := range temporary {
		os.Remove(p)
	}
	s := &Store{dir: dir, live: map[string]*segment{}, maxBytes: MaxBytes, maxAge: MaxAge, onError: onError}
	for _, f := range list(dir) {
		s.clock.believed = max(s.clock.believed, f.latest())
	}
	s.clock.believed = min(s.clock.believed, time.Now().UnixMilli()) // one may come from a wrong clock
	s.tidy()
	return s, nil
}

// Now is the time that the store goes by: that of the newest tick, unless the
// clock of the PC has jumped a short while ago.
func (s *Store) Now() time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	return time.UnixMilli(s.clock.believed)
}

// Append writes one tick of a source: its totals, the processes that changed
// and the ones that are gone. all yields every running process; it is only
// used when a new segment starts, because a segment needs nothing outside
// itself.
func (s *Store) Append(source string, t *Tick, changed, gone []*Tracked, all iter.Seq[*Tracked]) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.clock.look(t.End)
	for _, g := range s.live { // also of the other sources: a distro may never come back
		if t.End-g.start >= segmentLength || g.source == source && t.End < g.w.lastEnd-clockSlack {
			s.rotate(g)
		}
	}
	g := s.live[source]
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
	if g.ticks++; g.ticks%flushEvery == 0 && g.w.flush() != nil {
		s.rotate(g) // it cannot go on; the next tick starts a new one
	}
}

func (s *Store) begin(source string, start int64) (*segment, error) {
	id := segmentID{source, start}
	path := id.livePath(s.dir)
	if f, _ := parseFile(path); f.source != source {
		return nil, fmt.Errorf("a source cannot be called %q", source)
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, err
	}
	g := &segment{segmentID: id, file: f, w: newWriter(f), path: path, index: map[*Tracked]int{}}
	s.live[source] = g
	return g, nil
}

// rotate closes a segment and finishes it in the background; s.mu is held.
func (s *Store) rotate(g *segment) {
	delete(s.live, g.source)
	if err := errors.Join(g.w.flush(), g.file.Close()); err != nil {
		s.onError(err)
	}
	s.pending.Go(s.tidy)
}

// tidy finishes all files that nothing is written to any more, also the ones
// where that failed before, and deletes what is too old or too much.
func (s *Store) tidy() {
	s.tidying.Lock()
	defer s.tidying.Unlock()
	for _, path := range s.unfinished() {
		if err := finish(path); err != nil {
			s.onError(err)
		}
	}
	s.prune()
}

func (s *Store) unfinished() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	paths, _ := filepath.Glob(filepath.Join(s.dir, "*"+liveSuffix))
	return slices.DeleteFunc(paths, s.isLive)
}

// isLive says whether a file is being written to; s.mu is held.
func (s *Store) isLive(path string) bool {
	for _, g := range s.live {
		if g.path == path {
			return true
		}
	}
	return false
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
	s.pending.Wait()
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
// with every tick go before the one-minute copies. A file from the future was
// written while the clock was wrong, and would otherwise stay until then.
func (s *Store) prune() {
	now, maxAge := s.Now().UnixMilli(), s.maxAge.Milliseconds()
	s.mu.Lock()
	files := slices.DeleteFunc(list(s.dir), func(f file) bool { return s.isLive(f.path) })
	s.mu.Unlock()
	var total int64
	for _, f := range files {
		total += f.size
	}
	for _, minute := range []bool{false, true} {
		for _, f := range files {
			outdated := f.latest() < now-maxAge || f.start > now+maxAge
			if f.minute == minute && (outdated || total > s.maxBytes) && os.Remove(f.path) == nil {
				total -= f.size
			}
		}
	}
}
