package session

import (
	"maps"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// home makes a home folder with one transcript for each ID.
func home(t *testing.T, transcripts map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	folder := filepath.Join(dir, ".claude", "projects", "p")
	if err := os.MkdirAll(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	for id, text := range transcripts {
		if err := os.WriteFile(filepath.Join(folder, id+".jsonl"), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestTitles(t *testing.T) {
	dir := home(t, map[string]string{
		"auto":  `{"type":"ai-title","aiTitle":"First"}` + "\n" + `{"type":"ai-title","aiTitle":"Second"}`,
		"given": `{"type":"ai-title","aiTitle":"Auto"}` + "\n" + `{"type":"custom-title","customTitle":"By \"hand\""}`,
		"none":  `{"type":"user"}`,
	})
	titles := NewTitles(filepath.Join(filepath.Dir(dir), "*"))
	now := time.Now()
	look := func(after time.Duration, ids ...string) map[string]string {
		got := map[string]string{}
		titles.Look(ids, now.Add(after), func(id, title string) { got[id] = title })
		return got
	}
	if got, want := look(0, "auto", "given", "none", "missing", "../auto"), map[string]string{"auto": "First", "given": `By "hand"`}; !maps.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}

	path := filepath.Join(dir, ".claude", "projects", "p", "auto.jsonl")
	if err := os.WriteFile(path, []byte(`{"type":"custom-title","customTitle":"New"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := look(time.Minute, "auto", "given"); len(got) != 0 {
		t.Errorf("read again too soon: %q", got)
	}
	if got, want := look(time.Hour, "auto", "given"), map[string]string{"auto": "New"}; !maps.Equal(got, want) {
		t.Errorf("got %q, want only what has changed, %q", got, want)
	}
}

func TestTitlesStayInTheHomeFolder(t *testing.T) {
	outside := filepath.Join(home(t, map[string]string{"x": `{"type":"custom-title","customTitle":"Secret"}`}), ".claude")
	inside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(inside, ".claude")); err != nil {
		t.Skip("links cannot be made here:", err)
	}
	NewTitles(inside).Look([]string{"x"}, time.Now(), func(_, title string) { t.Errorf("read %q through a link", title) })
}

func TestIDs(t *testing.T) {
	const id = "01234567-89ab-cdef-0123-456789abcdef"
	if ID(id) != id {
		t.Error("a good ID was refused")
	}
	for _, bad := range []string{"", "*", "../../x", `a\b`, "a[b", "a.b", "a\nb"} {
		if ID(bad) != "" {
			t.Errorf("%q was accepted", bad)
		}
	}
	for _, cmd := range []string{"claude --resume=" + id + " -p", "claude\x00--session-id\x00" + id + "\x00-p"} {
		if FromCommand(cmd) != id {
			t.Errorf("the session was not found in %q", cmd)
		}
	}
}
