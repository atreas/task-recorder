//go:build linux

package main

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/atreas/task-recorder/internal/agentproto"
	"github.com/atreas/task-recorder/internal/redact"
	"github.com/atreas/task-recorder/internal/session"
)

// container finds the ID of a container in a cgroup path.
var container = regexp.MustCompile(`(?:docker[-/]|containers?/|libpod-)([0-9a-f]{12})[0-9a-f]{20,}`)

// describe sends everything about p that rarely changes. Of its environment
// only the session ID is used, and secrets in its command line are removed.
func (s *sampler) describe(p *proc, dir string) {
	cwd, _ := os.Readlink(dir + "/cwd")
	exe, _ := os.Readlink(dir + "/exe")
	cmd := string(bytes.ReplaceAll(s.file(dir+"/cmdline"), []byte{0}, []byte{' '}))
	p.session = redact.Clip(variable(s.file(dir+"/environ"), session.EnvVar), 64)
	if p.session == "" && strings.Contains(cmd, "claude") {
		p.session = session.FromCommand(cmd)
	}
	id := ""
	if m := container.FindSubmatch(s.file(dir + "/cgroup")); m != nil {
		id = string(m[1])
	}
	agentproto.Write(s.out, &agentproto.Process{
		PID: p.pid, PPID: p.ppid, Start: p.start, Born: s.bootTime*1000 + int64(p.start)*usPerClockTick/1000,
		Name: redact.Clip(p.comm, 40), Cwd: redact.Clip(cwd, 200), GitRoot: redact.Clip(s.gitRoot(cwd), 200), Exe: redact.Clip(exe, 200),
		Session: p.session, Container: id, Cmd: redact.Clip(redact.Command(redact.Clip(cmd, 4000)), 1000),
	})
}

// variable looks a name up in an environment block.
func variable(env []byte, name string) string {
	for len(env) > 0 {
		var entry []byte
		entry, env, _ = bytes.Cut(env, []byte{0})
		if v, ok := bytes.CutPrefix(entry, []byte(name+"=")); ok {
			return string(v)
		}
	}
	return ""
}

// gitRoot returns the repository that a folder is in, or "".
func (s *sampler) gitRoot(cwd string) string {
	// Windows drives are slow and can stall, so they are never searched.
	if !strings.HasPrefix(cwd, "/") || strings.HasPrefix(cwd, "/proc") || strings.HasPrefix(cwd, "/mnt/") {
		return ""
	}
	if root, ok := s.git[cwd]; ok {
		return root
	}
	root := ""
	for d := cwd; d != "/" && d != "."; d = filepath.Dir(d) {
		if _, err := os.Lstat(d + "/.git"); err == nil {
			root = d
			break
		}
	}
	if len(s.git) > 2000 {
		clear(s.git)
	}
	s.git[cwd] = root
	return root
}

// titles holds what is known about the title of each running session.
type titles map[string]*sessionTitle

type sessionTitle struct {
	path, text string
	next       time.Time
}

// report looks at the transcript of at most one session and sends its title
// if that is new.
func (t titles) report(s *sampler) {
	running := map[string]bool{}
	for _, p := range s.procs {
		if p.session != "" {
			running[p.session] = true
			if t[p.session] == nil {
				t[p.session] = &sessionTitle{}
			}
		}
	}
	now := time.Now()
	for id, x := range t {
		if !running[id] {
			delete(t, id)
			continue
		}
		if now.Before(x.next) {
			continue
		}
		if x.path == "" {
			x.path = session.Transcript(id, "/home/*", "/root")
		}
		if x.path == "" { // it may not have been written yet
			x.next = now.Add(30 * time.Second)
			continue
		}
		x.next = now.Add(5 * time.Minute)
		if text := redact.Clip(session.Title(x.path), 80); text != "" && text != x.text {
			x.text = text
			agentproto.Write(s.out, agentproto.Title{Session: id, Text: text})
		}
		return
	}
}
