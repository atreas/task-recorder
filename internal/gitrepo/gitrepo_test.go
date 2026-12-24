package gitrepo

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func TestRoot(t *testing.T) {
	dir := t.TempDir()
	shop, deep, network := filepath.Join(dir, "shop"), filepath.Join(dir, "shop", "src", "api"), filepath.Join(dir, "network")
	for _, d := range []string{filepath.Join(shop, ".git"), deep, filepath.Join(network, ".git")} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	looked := 0
	f := NewFinder(func(folder string) bool {
		looked++
		return !strings.HasPrefix(folder, network)
	})
	for folder, want := range map[string]string{shop: shop, deep: shop, network: "", "relative": "", "": ""} {
		for range 2 {
			if got := f.Root(folder); got != want {
				t.Errorf("%q: got %q, want %q", folder, got, want)
			}
		}
	}
	if looked != 3 {
		t.Errorf("looked %d times, want once for each folder", looked)
	}
}

func TestANewRepositoryIsNoticed(t *testing.T) {
	folder := t.TempDir()
	synctest.Test(t, func(t *testing.T) {
		f := NewFinder(func(string) bool { return true })
		before := f.Root(folder) // the folder for temporary files may be in a repository
		if err := os.Mkdir(filepath.Join(folder, ".git"), 0o700); err != nil {
			t.Fatal(err)
		}
		if got := f.Root(folder); got != before {
			t.Errorf("it looks again each time, and found %q", got)
		}
		time.Sleep(5 * time.Minute)
		if got := f.Root(folder); got != folder {
			t.Errorf("later it still says %q", got)
		}
	})
}
