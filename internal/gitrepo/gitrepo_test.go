package gitrepo

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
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
