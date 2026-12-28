// Package process knows what a running process is and which app, project,
// container or session it belongs to.
package process

import (
	"strings"

	"github.com/atreas/task-recorder/internal/history"
)

// Usage is what a process used in the last tick: µs of CPU and GPU, and bytes.
type Usage struct{ CPU, Disk, Net, GPU uint64 }

// Proc is a running process on either side.
type Proc struct {
	history.Tracked
	Source   string // history.Windows or the name of a distro
	StartKey uint64 // the system's own start time; together with the PID it is unique
	Parent   *Proc
	Now      Usage

	Session   string // of Claude Code, taken from its environment
	Container string // short ID
	GitRoot   string // of its working directory

	WinSession       uint32 // 0 for services
	Threads, Handles uint32
	TotalCPU         uint64 // µs since it started; Windows only
	TotalIO          uint64 // bytes since it started; Windows only
	Seen             uint32 // the tick it was last seen in
}

func set(names ...string) map[string]bool {
	m := make(map[string]bool, len(names))
	for _, n := range names {
		m[n] = true
	}
	return m
}

// maxDepth limits every walk up the tree, in case a reused PID made a loop.
const maxDepth = 40

// Ancestors yields the parents of p, nearest first.
func (p *Proc) Ancestors(yield func(*Proc) bool) {
	for a, n := p.Parent, 0; a != nil && n < maxDepth; a, n = a.Parent, n+1 {
		if !yield(a) {
			return
		}
	}
}

// IsClaude says whether p is Claude Code itself.
func (p *Proc) IsClaude() bool {
	name := strings.ToLower(p.Name)
	return name == "claude" || name == "claude.exe"
}

// browsers are the names of those that MCP servers open.
var browsers = set("Chrome", "Chromium", "Google Chrome", "Microsoft Edge")

// servesClaude says whether p is an MCP server of a session: Claude Code has
// started it, perhaps through a package manager, and all of them have "mcp" in
// their commands. So can the browser that such a server opens, but that one
// is not needed for the session to go on.
func (p *Proc) servesClaude() bool {
	below := p
	for a := range p.Ancestors {
		if browsers[below.Program] || !strings.Contains(strings.ToLower(below.Cmd), "mcp") {
			return false
		}
		if a.IsClaude() {
			return true
		}
		below = a
	}
	return false
}

// inheritedSession is the session of p or of the nearest ancestor that has one.
func (p *Proc) inheritedSession() string {
	if p.Session != "" {
		return p.Session
	}
	for a := range p.Ancestors {
		if a.Session != "" {
			return a.Session
		}
	}
	return ""
}

// AdoptSession gives the Claude process above p the session that p names in
// its environment, and returns that process if this was news. Claude Code
// does not carry its own session in its environment, only its children do.
func (p *Proc) AdoptSession() *Proc {
	if p.Session == "" || p.IsClaude() {
		return nil
	}
	for a := range p.Ancestors {
		if a.IsClaude() {
			if a.Session == p.Session {
				return nil
			}
			a.Session = p.Session
			return a
		}
	}
	return nil
}

// Owner keys start with the kind of owner. Session and container names are
// looked up when they are shown, because they can change.
const (
	KindSession   = "s"
	KindContainer = "c"
	KindProject   = "p"
	KindProgram   = "n" // by its name
)

// The apps that are recognized by more than the name of one program.
const (
	OwnerVM        = "vm" // the WSL virtual machine as Windows sees it
	OwnerRecorder  = "a:recorder"
	OwnerWindows   = "a:windows"
	OwnerDefender  = "a:defender"
	OwnerWSLHost   = "a:wslhost"
	OwnerVSCode    = "a:vscode"
	OwnerDockerWin = "a:docker-win"
	OwnerLinux     = "a:linux"
	OwnerDocker    = "a:docker"
	OwnerVSServer  = "a:vscode-server"
)

func (p *Proc) own(key, name string) { p.Owner, p.OwnerName = key, name }

func (p *Proc) ownBy(kind, name string) { p.own(kind+":"+name, name) }

// Classify works out the program name, owner and chain of p. Its parent has to
// be classified first, because much of it is inherited.
func (p *Proc) Classify() {
	if p.Source == history.Windows {
		p.nameWindows()
		p.Chain = p.chain()
		p.ownWindows()
		return
	}
	p.Program = linuxProgram(p.Name, p.Cmd, p.Exe)
	p.Chain = p.chain()
	p.ownLinux()
}

// ClassifyAll classifies procs, parents first. redo also repeats the ones
// that have an owner already. It returns those that got another one.
func ClassifyAll(procs []*Proc, redo bool) (moved []*Proc) {
	done := make(map[*Proc]bool, len(procs))
	var visit func(*Proc, int)
	visit = func(p *Proc, depth int) {
		if done[p] || depth > maxDepth {
			return
		}
		done[p] = true
		if p.Parent != nil && (redo || p.Parent.Owner == "") {
			visit(p.Parent, depth+1)
		}
		owner, program := p.Owner, p.Program
		p.Classify()
		if owner != "" && (owner != p.Owner || program != p.Program) {
			p.Redefine = true
		}
		if owner != "" && owner != p.Owner {
			moved = append(moved, p)
		}
	}
	for _, p := range procs {
		visit(p, 0)
	}
	return moved
}

// chain names the programs that led to p, such as "Code › bash › make".
func (p *Proc) chain() string {
	const most = 6
	var names []string
	for a := range p.Ancestors {
		if a.Source != history.Windows && a.isInit() {
			break
		}
		name := a.Program
		if name == "" {
			name = a.Name
		}
		if len(names) == 0 || names[len(names)-1] != name {
			names = append(names, name)
		}
	}
	if len(names) > most { // the nearest ones and where it all began
		names = append(names[:most-1], names[len(names)-1])
	}
	var b strings.Builder
	for i := len(names) - 1; i >= 0; i-- {
		b.WriteString(names[i])
		if i > 0 {
			b.WriteString(" › ")
		}
	}
	return b.String()
}

// CanStop refuses the processes that would take Windows, WSL or this tool
// down with them. alone is set when p was picked by itself: stopping what a
// session started should not end the session.
func (p *Proc) CanStop(alone bool) bool {
	if !alone && (p.IsClaude() || p.servesClaude()) {
		return false
	}
	if p.Source == history.Windows {
		switch p.Owner {
		case OwnerVM, OwnerWindows, OwnerDefender, OwnerWSLHost, OwnerRecorder:
			return false
		}
		name := strings.ToLower(p.Name)
		return p.PID > 4 && !launchers[name] && !vital[name]
	}
	switch p.Owner {
	case OwnerLinux, OwnerRecorder, OwnerDocker:
		return false
	}
	return !p.isInit()
}
