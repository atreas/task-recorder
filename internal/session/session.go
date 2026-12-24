// Package session recognizes Claude Code sessions, so that everything a
// session started can be shown under its title.
package session

import (
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// EnvVar is set in the environment of every process a session starts.
const EnvVar = "CLAUDE_CODE_SESSION_ID"

const maxID = 64

var resume = regexp.MustCompile(`--(?:resume|session-id)[= ]([0-9a-f-]{36})`)

// FromCommand returns the session that a command line resumes, if any.
func FromCommand(cmd string) string {
	if m := resume.FindStringSubmatch(cmd); m != nil {
		return m[1]
	}
	return ""
}

// ValidID says whether id can be used in a file name pattern.
func ValidID(id string) bool {
	return id != "" && len(id) <= maxID && !strings.ContainsAny(id, `*?[]\/.`)
}

// Transcript returns the path of a session's transcript below one of the home
// folders, which may be patterns.
func Transcript(id string, homes ...string) string {
	if !ValidID(id) {
		return ""
	}
	for _, home := range homes {
		if m, _ := filepath.Glob(filepath.Join(home, ".claude", "projects", "*", id+".jsonl")); len(m) > 0 {
			return m[0]
		}
	}
	return ""
}

var title = regexp.MustCompile(`"type":"(custom-title|ai-title)"[^\n]{0,40}?"(?:customTitle|aiTitle)":"((?:[^"\\]|\\.)*)"`)

// Title reads the title of a session from its transcript. Transcripts can be
// huge, so only their last and first megabyte are looked at.
func Title(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return ""
	}
	const chunk = 1 << 20
	buf := make([]byte, min(chunk, info.Size()))
	for _, offset := range []int64{max(0, info.Size()-chunk), 0} {
		n, err := f.ReadAt(buf, offset)
		if err != nil && err != io.EOF {
			return ""
		}
		if t := findTitle(buf[:n]); t != "" {
			return t
		}
	}
	return ""
}

// findTitle returns the last title a person gave, or else the first automatic one.
func findTitle(b []byte) string {
	best := ""
	for _, m := range title.FindAllSubmatch(b, -1) {
		if s, err := strconv.Unquote(`"` + string(m[2]) + `"`); err == nil && (string(m[1]) == "custom-title" || best == "") {
			best = s
		}
	}
	return best
}
