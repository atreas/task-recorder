package process

import (
	"path"
	"strings"

	"github.com/atreas/task-recorder/internal/agentproto"
)

// dockerDistro is the distro that Docker Desktop runs in.
const dockerDistro = "docker-desktop"

var linuxPrograms = map[string]string{
	"chrome": "Chrome", "chromium": "Chrome", "chrome-headless": "Chrome", "headless_shell": "Chrome",
	"claude": "Claude Code", "cc1plus": "C++ compiler", "cc1": "C compiler", "postgres": "Postgres",
	"python": "Python", "python3": "Python", "bun": "Bun", "node": "Node", "dockerd": "Docker engine",
}

// LinuxProgram gives a readable name to a program of which nothing else is
// known than what Linux calls it.
func LinuxProgram(comm string) string { return linuxProgram(comm, "", "") }

// linuxProgram gives a readable name. Node calls its main thread
// "MainThread", so the command line has to say what it really is.
func linuxProgram(comm, cmd, exe string) string {
	name := strings.ToLower(comm)
	switch {
	case strings.HasPrefix(name, "next-server"):
		return "Next.js server"
	case name == "mainthread" || name == "node" || strings.HasPrefix(name, "node-") || path.Base(exe) == "node":
		return nodeProgram(cmd)
	}
	program := linuxPrograms[name]
	if program == "" && strings.HasPrefix(name, "python") {
		program = "Python"
	}
	switch program {
	case "":
		return comm
	case "Python", "Bun":
		return withScript(program, cmd)
	}
	return program
}

// nodeProgram names a Node process after the package or script it runs.
func nodeProgram(cmd string) string {
	if strings.Contains(cmd, ".vscode-server") {
		return "VS Code server"
	}
	for _, arg := range arguments(cmd) {
		if strings.HasPrefix(arg, "-") {
			continue
		}
		const modules = "node_modules/"
		i := strings.LastIndex(arg, modules)
		if i < 0 {
			return "Node: " + path.Base(arg)
		}
		parts := strings.Split(strings.TrimPrefix(arg[i+len(modules):], ".bin/"), "/")
		if strings.HasPrefix(parts[0], "@") && len(parts) > 1 {
			return "Node: " + parts[0] + "/" + parts[1]
		}
		return "Node: " + parts[0]
	}
	return "Node"
}

func withScript(program, cmd string) string {
	for _, arg := range arguments(cmd) {
		switch path.Ext(arg) {
		case ".py", ".ts", ".js":
			return program + ": " + path.Base(arg)
		}
	}
	return program
}

func arguments(cmd string) []string {
	f := strings.Fields(cmd)
	return f[min(1, len(f)):]
}

// isInit recognizes the first process and those of WSL itself, which are all
// the same program: they carry the input and output of a terminal, for example.
func (p *Proc) isInit() bool { return p.PID == 1 || p.Exe == "/init" }

func (p *Proc) ownLinux() {
	if s := p.inheritedSession(); s != "" {
		p.own(KindSession+":"+s, "")
		return
	}
	switch {
	case p.Container != "":
		p.own(KindContainer+":"+p.Container, "")
		return
	case p.Name == agentproto.Program:
		p.own(OwnerRecorder, "Task Recorder")
		return
	case strings.Contains(p.Cmd, ".vscode-server") && !p.IsClaude():
		p.own(OwnerVSServer, "VS Code servers")
		return
	case p.Source == dockerDistro || strings.HasPrefix(p.Name, dockerDistro):
		p.own(OwnerDocker, "Docker Desktop")
		return
	}
	if project := p.Project(); project != "" {
		p.ownBy(KindProject, project)
		return
	}
	if a := p.Parent; a != nil && a.PID != 1 && a.Owner != "" && a.Owner != OwnerLinux {
		p.own(a.Owner, a.OwnerName)
		return
	}
	if p.isInit() || strings.HasPrefix(p.Exe, "/usr/sbin/") || strings.HasPrefix(p.Exe, "/usr/lib/") {
		p.own(OwnerLinux, "Linux services")
		return
	}
	p.ownBy(KindProgram, p.Program)
}
