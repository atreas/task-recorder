// Package gitrepo finds the Git repository that a folder is in.
package gitrepo

import (
	"os"
	"path/filepath"
	"time"
)

// Finder looks for repositories and remembers for a while what it has found.
type Finder struct {
	local func(folder string) bool
	found map[string]answer // by folder
}

type answer struct {
	root string // or "" if there is none
	at   time.Time
}

// NewFinder returns a Finder that leaves out folders that are not local:
// looking at a network drive can take any time.
func NewFinder(local func(folder string) bool) *Finder {
	return &Finder{local: local, found: map[string]answer{}}
}

// Root returns the repository that a folder is in, or "".
func (f *Finder) Root(folder string) string {
	const (
		most  = 2000
		fresh = 5 * time.Minute // a folder can become a repository
	)
	if !filepath.IsAbs(folder) {
		return ""
	}
	if a, known := f.found[folder]; known && time.Since(a.at) < fresh {
		return a.root
	}
	root := ""
	if f.local(folder) {
		root = search(folder)
	}
	if len(f.found) >= most {
		clear(f.found)
	}
	f.found[folder] = answer{root, time.Now()}
	return root
}

// search does not look at the top folder of a drive: everything is below it.
func search(folder string) string {
	for parent := filepath.Dir(folder); parent != folder; folder, parent = parent, filepath.Dir(parent) {
		if _, err := os.Lstat(filepath.Join(folder, ".git")); err == nil {
			return folder
		}
	}
	return ""
}
