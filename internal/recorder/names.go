//go:build windows

package recorder

import (
	"cmp"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/atreas/task-recorder/internal/history"
	"github.com/atreas/task-recorder/internal/process"
)

// label is what a Claude Code session or a container is called. Both can get
// their name late, so it is looked up when it is shown.
type label struct {
	Name  string `json:"name,omitempty"`  // "" if there is none
	Where string `json:"where,omitempty"` // the project of a session
	Seen  int64  `json:"seen"`            // when it last ran, to the hour; Unix time in ms
}

// saw notes that something still runs. It does so once an hour, because every
// change means that the file is written again.
func (l *label) saw(now time.Time) {
	if ms := now.UnixMilli(); ms-l.Seen >= time.Hour.Milliseconds() || ms < l.Seen {
		l.Seen = ms
	}
}

type names struct {
	sessions   map[string]*label // by ID
	containers map[string]*label // by short ID
	asking     bool              // for the names of containers
}

func newNames() names {
	return names{sessions: map[string]*label{}, containers: map[string]*label{}}
}

// forget drops what was last seen before a time.
func (n *names) forget(before time.Time) {
	for _, labels := range []*map[string]*label{&n.sessions, &n.containers} {
		if *labels == nil { // the file said "null"
			*labels = map[string]*label{}
		}
		maps.DeleteFunc(*labels, func(_ string, l *label) bool { return l == nil || l.Seen < before.UnixMilli() })
	}
}

// session returns the label of a session that runs, and makes one if needed.
func (n *names) session(id string, now time.Time) *label {
	l := n.sessions[id]
	if l == nil {
		l = &label{}
		n.sessions[id] = l
	}
	l.saw(now)
	return l
}

// stillThere keeps the names of what p belongs to from being forgotten.
func (n *names) stillThere(p *process.Proc, now time.Time) {
	if l := n.sessions[p.Session]; l != nil {
		l.saw(now)
	}
	if l := n.containers[p.Container]; l != nil {
		l.saw(now)
	}
}

// welcome finds out whom new processes belong to. procs are all that run on
// their side, the new ones included; r.mu is held.
func (r *Recorder) welcome(fresh []*process.Proc, procs map[uint32]*process.Proc, now time.Time) {
	if len(fresh) == 0 {
		return
	}
	// A Claude Code process can change its session. Those that it started before
	// still name the old one, so the youngest has the last word.
	slices.SortFunc(fresh, func(a, b *process.Proc) int { return cmp.Compare(a.StartKey, b.StartKey) })
	adopted, contained := false, false
	for _, p := range fresh {
		claude := p.AdoptSession()
		adopted = adopted || claude != nil
		if p.IsClaude() && p.Session != "" {
			claude = p
		}
		if claude != nil {
			l := r.names.session(claude.Session, now)
			l.Where = cmp.Or(claude.Project(), l.Where)
		}
		contained = contained || p.Container != ""
	}
	if adopted { // everything below may have a new owner
		fresh = slices.Collect(maps.Values(procs))
	}
	for _, p := range process.ClassifyAll(fresh, adopted) {
		r.growth.moved(p)
	}
	if contained {
		r.nameContainers()
	}
}

// nameContainers looks up the names of running containers that have no label
// yet, one lookup at a time; r.mu is held.
func (r *Recorder) nameContainers() {
	if r.cfg.Containers == nil || r.names.asking || len(r.unnamedContainers()) == 0 {
		return
	}
	r.names.asking = true
	go func() {
		time.Sleep(time.Second) // they often start together
		r.mu.Lock()
		wanted := r.unnamedContainers()
		r.mu.Unlock()
		found, err := r.cfg.Containers()
		r.mu.Lock()
		defer r.mu.Unlock()
		r.names.asking = false
		if err != nil {
			logError("names of containers", err) // the next round tries again
			return
		}
		for _, id := range wanted {
			r.names.containers[id] = &label{Name: found[id], Seen: time.Now().UnixMilli()}
		}
		r.nameContainers() // others may have started meanwhile
	}()
}

func (r *Recorder) unnamedContainers() (ids []string) {
	for p := range r.running() {
		if id := p.Container; id != "" && r.names.containers[id] == nil && !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	return ids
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
		if l := n.sessions[id]; l != nil {
			name = cmp.Or(l.Name, name)
			if l.Where != "" {
				about += " in " + l.Where
			}
		}
		return name, about + ", " + side(source)
	case process.KindContainer:
		if l := n.containers[id]; l != nil && l.Name != "" {
			return l.Name, "Docker container"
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
