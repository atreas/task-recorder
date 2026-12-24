//go:build windows

package recorder

import (
	"log"
	"net/http"

	"github.com/atreas/task-recorder/internal/agentproto"
	"github.com/atreas/task-recorder/internal/history"
	"github.com/atreas/task-recorder/internal/process"
)

// Stopping takes two requests. The first one lists what would be stopped, for
// the person to confirm. The second one names those processes, so that nothing
// that started in the meantime is stopped unseen.
type stopRequest struct {
	Group  string   `json:"group"`
	Mode   mode     `json:"mode"`
	Really bool     `json:"really"`
	Agreed []string `json:"agreed"` // keys of processes
}

type stopItem struct {
	Key     string `json:"key"`
	Name    string `json:"name"`
	Command string `json:"command"`
	PID     uint32 `json:"pid"`
	Memory  uint64 `json:"memory"` // MB
}

type stopAnswer struct {
	Processes []stopItem `json:"processes"`
	Kept      int        `json:"kept"` // that belong to the group but must not be stopped
}

func (r *Recorder) serveStop(w http.ResponseWriter, q *http.Request) {
	var in stopRequest
	if !accept(w, q, &in) {
		return
	}
	if in.Group == "" {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	reply(w, r.stop(in))
}

func (r *Recorder) stop(q stopRequest) stopAnswer {
	groupOf := q.Mode.key()
	agreed := map[string]bool{}
	for _, k := range q.Agreed {
		agreed[k] = true
	}
	x := stopAnswer{Processes: []stopItem{}}
	r.mu.Lock()
	defer r.mu.Unlock()
	for p := range r.running() {
		if groupOf(p.Source, &p.Def) != q.Group {
			continue
		}
		if !p.CanStop(q.Mode == byProcess) {
			x.Kept++
			continue
		}
		key := processKey(p.Source, &p.Def)
		if q.Really && (!agreed[key] || !r.end(p)) { // not agreed to, or it cannot be stopped
			continue
		}
		x.Processes = append(x.Processes, stopItem{key, p.Program, p.Cmd, p.PID, p.Mem / 1024})
	}
	return x
}

// end stops one process, or asks the agent to; r.mu is held.
func (r *Recorder) end(p *process.Proc) bool {
	if p.Source != history.Windows {
		return r.distros[p.Source].commands.Send(agentproto.Stop(p.PID, p.StartKey))
	}
	if err := r.cfg.Windows.Stop(p); err != nil {
		log.Printf("stop %s, PID %d: %v", p.Name, p.PID, err)
		return false
	}
	return true
}

func guardCommand(s Settings) string { return agentproto.Guard(s.guardLimit()) }
