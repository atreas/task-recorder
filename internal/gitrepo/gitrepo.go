// Package gitrepo finds the Git repository that a folder is in.
package gitrepo

import (
	"os"
	"path/filepath"
)

// Finder looks for repositories and remembers what it has found.
type Finder struct {
	local func(folder string) bool
	roots map[string]string // by folder
}

// NewFinder returns a Finder that leaves out folders that are not local:
// looking at a network drive can take any time.
func NewFinder(local func(folder string) bool) *Finder {
	return &Finder{local: local, roots: map[string]string{}}
}

// Root returns the repository that a folder is in, or "".
func (f *Finder) Root(folder string) string {
	const most = 2000
	if !filepath.IsAbs(folder) {
		return ""
	}
	root, known := f.roots[folder]
	if known {
		return root
	}
	if f.local(folder) {
		root = search(folder)
	}
	if len(f.roots) >= most {
		clear(f.roots)
	}
	f.roots[folder] = root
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
