// Package session recognizes Claude Code sessions, so that everything a
// session started can be shown under its title.
package session

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"syscall"
	"time"

	"github.com/atreas/task-recorder/internal/redact"
)

// EnvVar is set in the environment of every process that a session starts.
const EnvVar = "CLAUDE_CODE_SESSION_ID"

var (
	validID = regexp.MustCompile(`^[0-9A-Za-z_-]{1,64}$`)
	resumed = regexp.MustCompile(`--(?:resume|session-id)[= \x00]([0-9a-f-]{36})`)
)

// ID returns id if it can be the ID of a session, and "" otherwise. It comes
// from the environment of any program, and is used to find a file.
func ID(id string) string {
	if !validID.MatchString(id) {
		return ""
	}
	return id
}

// FromCommand returns the session that a command line resumes, if any.
func FromCommand(cmd string) string {
	if m := resumed.FindStringSubmatch(cmd); m != nil {
		return m[1]
	}
	return ""
}

// Titles reads what sessions are called from their transcripts. A title can
// change while a session goes on, so it is read again now and then.
type Titles struct {
	homes []string
	known map[string]*lookup
}

type lookup struct {
	title string
	next  time.Time
}

// NewTitles looks for transcripts below the given home folders, which may be
// patterns.
func NewTitles(homes ...string) *Titles {
	return &Titles{homes: homes, known: map[string]*lookup{}}
}

// Look passes on the titles of running sessions that are new or have changed.
// It reads files, which can take any time.
func (t *Titles) Look(running []string, now time.Time, found func(id, title string)) {
	const again, unwritten = 5 * time.Minute, 30 * time.Second
	for id := range t.known {
		if !slices.Contains(running, id) {
			delete(t.known, id)
		}
	}
	for _, id := range running {
		k := t.known[id]
		if k == nil {
			k = &lookup{}
			t.known[id] = k
		}
		if now.Before(k.next) {
			continue
		}
		title := t.read(id)
		if title == "" { // there may not be one yet
			k.next = now.Add(unwritten)
			continue
		}
		k.next = now.Add(again)
		if title != k.title {
			k.title = title
			found(id, title)
		}
	}
}

func (t *Titles) read(id string) string {
	if ID(id) == "" {
		return ""
	}
	for _, pattern := range t.homes {
		homes, _ := filepath.Glob(pattern)
		for _, home := range homes {
			if title := readTitle(home, id); title != "" {
				return title
			}
		}
	}
	return ""
}

// readTitle never leaves the home folder: a link in there must not show other
// people's files to an agent that runs as root.
func readTitle(home, id string) string {
	const longest = 80
	root, err := os.OpenRoot(home)
	if err != nil {
		return ""
	}
	defer root.Close()
	paths, _ := fs.Glob(root.FS(), ".claude/projects/*/"+id+".jsonl")
	for _, path := range paths {
		if f, err := root.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0); err == nil { // it could be a pipe
			title := titleIn(f)
			f.Close()
			if title != "" {
				return redact.Clip(title, longest)
			}
		}
	}
	return ""
}

// titleIn looks at the last and the first megabyte of a transcript, because
// they can be huge.
func titleIn(f *os.File) string {
	const chunk = 1 << 20
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return ""
	}
	buf := make([]byte, min(chunk, info.Size()))
	for _, offset := range []int64{info.Size() - int64(len(buf)), 0} {
		n, _ := f.ReadAt(buf, offset)
		if title := lastTitle(buf[:n]); title != "" {
			return title
		}
	}
	return ""
}

var titleLine = regexp.MustCompile(`"type":"(custom-title|ai-title)"[^\n]{0,40}?"(?:customTitle|aiTitle)":"((?:[^"\\]|\\.)*)"`)

// lastTitle returns the last title that a person gave, or else the first
// automatic one.
func lastTitle(b []byte) string {
	best := ""
	for _, m := range titleLine.FindAllSubmatch(b, -1) {
		if s, err := strconv.Unquote(`"` + string(m[2]) + `"`); err == nil && (string(m[1]) == "custom-title" || best == "") {
			best = s
		}
	}
	return best
}
