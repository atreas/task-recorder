//go:build linux

package main

import (
	"bytes"
	"os"
	"regexp"
	"strings"

	"github.com/atreas/task-recorder/internal/agentproto"
	"github.com/atreas/task-recorder/internal/redact"
	"github.com/atreas/task-recorder/internal/session"
)

// container finds the ID of a container in a cgroup path.
var container = regexp.MustCompile(`(?:docker[-/]|containers?/|libpod-)([0-9a-f]{12})[0-9a-f]{20,}`)

// describe sends everything about p that rarely changes. Of its environment
// only the session ID is used, and secrets in its command line are removed.
func (s *sampler) describe(p *proc, dir string) {
	const longestName, longestPath = 40, 200
	cwd, _ := os.Readlink(dir + "/cwd")
	exe, _ := os.Readlink(dir + "/exe")
	cmd := string(s.file(dir + "/cmdline"))
	p.session = session.ID(variable(s.file(dir+"/environ"), session.EnvVar))
	if p.session == "" && strings.Contains(cmd, "claude") {
		p.session = session.FromCommand(cmd)
	}
	id, repo := "", ""
	if m := container.FindSubmatch(s.file(dir + "/cgroup")); m != nil {
		id = string(m[1])
	} else { // the folders of a container are not the ones seen from here
		repo = s.repos.Root(cwd)
	}
	agentproto.Write(s.out, &agentproto.Process{
		PID: p.pid, PPID: p.ppid, Start: p.start, Session: p.session, Container: id,
		Name: redact.Clip(p.comm, longestName), Cmd: redact.Args(cmd),
		Cwd: redact.Clip(cwd, longestPath), GitRoot: redact.Clip(repo, longestPath), Exe: redact.Clip(exe, longestPath),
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

// localFileSystems are on the virtual disk or in memory. All others can take
// any time to answer: Windows drives (9p, drvfs), network drives, FUSE.
var localFileSystems = map[string]bool{"ext4": true, "ext3": true, "ext2": true, "xfs": true, "btrfs": true, "zfs": true, "f2fs": true, "tmpfs": true, "overlay": true}

// unescape undoes what the kernel does to blanks in the names of folders.
var unescape = strings.NewReplacer(`\040`, " ", `\011`, "\t", `\012`, "\n", `\134`, `\`)

// isLocalFolder finds out from /proc/<pid>/mountinfo which file system a
// folder is on. Asking the file system itself could already take too long.
func isLocalFolder(mountinfo []byte, folder string) bool {
	longest, local := 0, false
	for _, line := range lines(mountinfo) {
		mount, system, ok := bytes.Cut(line, []byte(" - "))
		f := bytes.Fields(mount)
		if !ok || len(f) < 5 {
			continue
		}
		path := strings.TrimSuffix(unescape.Replace(string(f[4])), "/") + "/"
		if len(path) >= longest && strings.HasPrefix(folder+"/", path) { // later mounts hide earlier ones
			kind, _, _ := bytes.Cut(system, []byte{' '})
			longest, local = len(path), localFileSystems[string(kind)]
		}
	}
	return local
}

// sessions returns the Claude Code sessions that are running.
func (s *sampler) sessions() []string {
	seen := map[string]bool{}
	var ids []string
	for _, p := range s.running {
		if p.session != "" && !seen[p.session] {
			seen[p.session] = true
			ids = append(ids, p.session)
		}
	}
	return ids
}
