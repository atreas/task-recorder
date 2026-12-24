package history

import (
	"bufio"
	"compress/gzip"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// File names are <source>_<start>_<end><suffix>, with times in Unix ms. A
// segment that is still being written has no end yet.
const (
	fullSuffix   = ".raw.gz"
	minuteSuffix = ".min.gz"
	liveSuffix   = "live.seg"
	tempSuffix   = ".tmp"
)

// file is one segment on disk.
type file struct {
	source     string
	start, end int64 // end is 0 while the segment is still being written
	path       string
	size       int64
	minute     bool // the copy at one-minute resolution
}

// hour identifies the stretch of time that the forms of one segment share.
func (f *file) hour() string { return f.source + strconv.FormatInt(f.start, 10) }

// SourceName turns the name of a distro into one that is safe in a file name.
func SourceName(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '.' || r == '-' {
			return r
		}
		return '-'
	}, s)
}

func livePath(dir, source string, start int64) string {
	return filepath.Join(dir, fmt.Sprintf("%s_%d_%s", SourceName(source), start, liveSuffix))
}

func parseFile(path string) (f file, ok bool) {
	name := filepath.Base(path)
	f.path = path
	rest, full := strings.CutSuffix(name, fullSuffix)
	if !full {
		if rest, f.minute = strings.CutSuffix(name, minuteSuffix); !f.minute {
			rest = name
		}
	}
	parts := strings.Split(rest, "_")
	if len(parts) != 3 {
		return f, false
	}
	f.source = parts[0]
	f.start, _ = strconv.ParseInt(parts[1], 10, 64)
	if !full && !f.minute {
		return f, parts[2] == liveSuffix && f.start > 0
	}
	f.end, _ = strconv.ParseInt(parts[2], 10, 64)
	return f, f.start > 0 && f.end > 0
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
	slices.SortFunc(files, func(a, b file) int { return int(a.start - b.start) })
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
	end, _ := rollup(raw, io.Discard)
	if end == 0 { // it holds nothing
		return os.Remove(path)
	}
	base := filepath.Join(filepath.Dir(path), fmt.Sprintf("%s_%d_%d", f.source, f.start, end))
	err = compress(base+minuteSuffix, func(w io.Writer) error { _, err := rollup(raw, w); return err })
	if err != nil {
		return err
	}
	err = compress(base+fullSuffix, func(w io.Writer) error { _, err := w.Write(raw); return err })
	if err != nil {
		return err
	}
	// A reader or a virus scanner can hold on to the file for a moment. Now
	// that the full copy exists it is ignored, and prune removes it.
	_ = os.Remove(path)
	return nil
}

// compress writes a gzipped file under a temporary name first, so that a
// half-written one is never mistaken for a segment.
func compress(path string, fill func(io.Writer) error) error {
	f, err := os.OpenFile(path+tempSuffix, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	z, _ := gzip.NewWriterLevel(f, 5) // the level is valid, so there is no error
	err = fill(z)
	if e := z.Close(); err == nil {
		err = e
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	return os.Rename(path+tempSuffix, path)
}
