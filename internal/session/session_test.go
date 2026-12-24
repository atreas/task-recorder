package session

import (
	"os"
	"path/filepath"
	"testing"
)

func TestTitle(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, ".claude", "projects", "p")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ id, text, want string }{
		{"a", `{"type":"ai-title","aiTitle":"First"}` + "\n" + `{"type":"ai-title","aiTitle":"Second"}`, "First"},
		{"b", `{"type":"ai-title","aiTitle":"Auto"}` + "\n" + `{"type":"custom-title","customTitle":"By \"hand\""}`, `By "hand"`},
		{"c", `{"type":"user"}`, ""},
	} {
		if err := os.WriteFile(filepath.Join(dir, c.id+".jsonl"), []byte(c.text), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := Title(Transcript(c.id, home)); got != c.want {
			t.Errorf("%s: got %q, want %q", c.id, got, c.want)
		}
	}
}

func TestUntrustedIDs(t *testing.T) {
	for _, id := range []string{"", "*", "../../x", `a\b`, "a[b"} {
		if ValidID(id) {
			t.Errorf("%q was accepted", id)
		}
	}
	if FromCommand("claude --resume=01234567-89ab-cdef-0123-456789abcdef -p") != "01234567-89ab-cdef-0123-456789abcdef" {
		t.Error("the resumed session was not found")
	}
}
