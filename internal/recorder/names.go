//go:build windows

package recorder

import (
	"strings"
	"time"

	"github.com/atreas/task-recorder/internal/history"
	"github.com/atreas/task-recorder/internal/process"
)

// sessionName is what is known about a Claude Code session. Titles change
// while a session goes on, so they are looked up when they are shown.
type sessionName struct {
	Title string `json:"title,omitempty"`
	Where string `json:"where,omitempty"` // the project
	Seen  int64  `json:"seen"`
}

type names struct {
	sessions   map[string]*sessionName
	containers map[string]string // by short ID
	asked      map[string]bool   // containers that were looked up
	asking     bool
	changed    bool
}

func newNames() names {
	return names{sessions: map[string]*sessionName{}, containers: map[string]string{}, asked: map[string]bool{}}
}

// forget drops the sessions not seen since before. It also repairs maps that
// were read from a file saying "null".
func (n *names) forget(before time.Time) {
	if n.sessions == nil {
		n.sessions = map[string]*sessionName{}
	}
	if n.containers == nil {
		n.containers = map[string]string{}
	}
	for id, s := range n.sessions {
		if s == nil || s.Seen < before.UnixMilli() {
			delete(n.sessions, id)
			n.changed = true
		}
	}
}

// setSession notes the title or the project of a session, whichever is not "".
func (n *names) setSession(id, title, where string, now time.Time) {
	s := n.sessions[id]
	if s == nil {
		s = &sessionName{}
		n.sessions[id] = s
	}
	if title != "" {
		s.Title = title
	}
	if where != "" {
		s.Where = where
	}
	s.Seen = now.UnixMilli()
	n.changed = true
}

// ask says whether to look up the names of all containers now, because this one
// is new. One lookup at a time serves everyone who asks meanwhile.
func (n *names) ask(container string) bool {
	if n.containers[container] != "" || n.asked[container] {
		return false
	}
	n.asked[container] = true
	if n.asking {
		return false
	}
	n.asking = true
	return true
}

func (n *names) addContainers(found map[string]string) {
	n.asking = false
	for id, name := range found {
		if n.containers[id] != name {
			n.containers[id] = name
			n.changed = true
		}
	}
}

func side(source string) string {
	if source == history.Windows {
		return "Windows"
	}
	return "WSL"
}

// owner returns the name of whoever d belongs to, and a line about it.
func (n *names) owner(source string, d *history.Def) (name, about string) {
	kind, id, _ := strings.Cut(d.Owner, ":")
	switch kind {
	case process.KindSession:
		const short = 8
		name, about = "Claude session "+id[:min(short, len(id))], "Claude session"
		if s := n.sessions[id]; s != nil {
			if s.Title != "" {
				name = s.Title
			}
			if s.Where != "" {
				about += " in " + s.Where
			}
		}
		return name, about + ", " + side(source)
	case process.KindContainer:
		if name := n.containers[id]; name != "" {
			return name, "Docker container"
		}
		return "Container " + id, "Docker container"
	case process.KindProject:
		return d.OwnerName, "Project, " + side(source)
	}
	return d.OwnerName, side(source)
}

// Group keys start with the source of the group.
const keySeparator = "|"

func ownerKey(source string, d *history.Def) string { return source + keySeparator + d.Owner }

// current brings the name in an event up to date: titles can arrive later.
func (n *names) current(e Event) Event {
	source, owner, _ := strings.Cut(e.Who, keySeparator)
	if strings.HasPrefix(owner, process.KindSession+":") {
		e.Name, _ = n.owner(source, &history.Def{Owner: owner})
	}
	return e
}
