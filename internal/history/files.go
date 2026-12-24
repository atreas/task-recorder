package history

import (
	"bufio"
	"cmp"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
)

// File names are <source>_<start>_<end><suffix>, with times in Unix ms. A
// segment that is still being written has no end yet.
const (
	fullSuffix   = ".raw.gz"
	minuteSuffix = ".min.gz"
	liveSuffix   = "_live.seg"
	tempSuffix   = ".tmp"
)

// WSL allows these characters in the name of a distro. The numbers are taken
// from the end, so an underscore in the name does no harm.
var fileName = regexp.MustCompile(`^([\w.@-]+)_(\d{1,15})(?:_(\d{1,15})(\.raw\.gz|\.min\.gz)|_live\.seg)$`)

// file is one segment on disk.
type file struct {
	source     string
	start, end int64 // end is 0 while the segment is still being written
	path       string
	size       int64
	minute     bool // the copy at one-minute resolution
}

// segmentID is what the forms of one segment have in common.
type segmentID struct {
	source string
	start  int64
}

func (f *file) segment() segmentID { return segmentID{f.source, f.start} }

// latest is when the file ends, or when it has to at the latest.
func (f *file) latest() int64 { return cmp.Or(f.end, f.start+segmentLength) }

func (id segmentID) livePath(dir string) string {
	return filepath.Join(dir, fmt.Sprintf("%s_%d%s", id.source, id.start, liveSuffix))
}

func parseFile(path string) (f file, ok bool) {
	m := fileName.FindStringSubmatch(filepath.Base(path))
	if m == nil {
		return file{}, false
	}
	start, _ := strconv.ParseInt(m[2], 10, 64)
	end, _ := strconv.ParseInt(m[3], 10, 64)
	return file{source: m[1], start: start, end: end, path: path, minute: m[4] == minuteSuffix}, true
}

// list returns every segment in dir, oldest first.
func list(dir string) []file {
	entries, _ := os.ReadDir(dir)
	var files []file
	for _, e := range entries {
		f, ok := parseFile(filepath.Join(dir, e.Name()))
		if !ok {
			continue
		}
		if info, err := e.Info(); err == nil {
			f.size = info.Size()
		}
		files = append(files, f)
	}
	slices.SortStableFunc(files, func(a, b file) int { return cmp.Compare(a.start, b.start) })
	return files
}

type readCloser struct {
	io.Reader
	io.Closer
}

func (f *file) open() (io.ReadCloser, error) {
	r, err := os.Open(f.path)
	if err != nil || f.end == 0 {
		return r, err
	}
	z, err := gzip.NewReader(bufio.NewReaderSize(r, 64<<10))
	if err != nil {
		r.Close()
		return nil, err
	}
	return readCloser{z, r}, nil
}

// finish turns a live segment into its two compressed forms. The live file is
// only removed once both are complete.
func finish(path string) error {
	f, ok := parseFile(path)
	if !ok {
		return fmt.Errorf("%s is not a segment", filepath.Base(path))
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	end, _ := rollup(f.source, raw, io.Discard)
	if end == 0 { // it holds nothing
		return os.Remove(path)
	}
	base := filepath.Join(filepath.Dir(path), fmt.Sprintf("%s_%d_%d", f.source, f.start, end))
	err = compress(base+minuteSuffix, func(w io.Writer) error { _, err := rollup(f.source, raw, w); return err })
	if err != nil {
		return err
	}
	err = compress(base+fullSuffix, func(w io.Writer) error { _, err := w.Write(raw); return err })
	if err != nil {
		return err
	}
	// A reader or a virus scanner can hold on to the file for a moment. It is
	// ignored now that the full copy exists, and the next tidy tries again.
	_ = os.Remove(path)
	return nil
}

// compress writes a gzipped file under a temporary name first, so that a
// half-written one is never mistaken for a segment.
func compress(path string, fill func(io.Writer) error) error {
	temporary := path + tempSuffix
	f, err := os.OpenFile(temporary, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	z, _ := gzip.NewWriterLevel(f, 5) // the level is valid, so there is no error
	err = errors.Join(fill(z), z.Close(), f.Sync(), f.Close())
	if err == nil {
		err = os.Rename(temporary, path)
	}
	if err != nil {
		os.Remove(temporary)
	}
	return err
}
