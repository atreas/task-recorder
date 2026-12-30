//go:build windows

package recorder

import (
	"errors"
	"log"
	"net/http"
	"time"

	"github.com/atreas/task-recorder/internal/agentproto"
	"github.com/atreas/task-recorder/internal/history"
	"github.com/atreas/task-recorder/internal/process"
	"github.com/atreas/task-recorder/internal/winsample"
)

// tuneRequest asks how the processor is shared out to a group, and may change
// that first.
type tuneRequest struct {
	Group    string           `json:"group"`
	Mode     mode             `json:"mode"`
	Priority process.Priority `json:"priority"` // "" leaves it as it is
	Threads  uint64           `json:"threads"`  // the processes may run on, as bits; 0 leaves them as they are
}

type tuneAnswer struct {
	Count    int              `json:"count"`    // of processes that this is about
	Kept     int              `json:"kept"`     // that belong to the group but must not be changed
	Refused  int              `json:"refused"`  // that could not be changed
	Priority process.Priority `json:"priority"` // "" if they differ
	Every    uint64           `json:"every"`    // threads that all of them may run on, as bits
	Any      uint64           `json:"any"`      // and those that at least one may
	Total    int              `json:"total"`    // threads that there are, or 0 if there are too many for the bits
}

// add takes in one process, or several that have been put together already.
func (x *tuneAnswer) add(count int, priority process.Priority, every, any uint64) {
	if count == 0 {
		return
	}
	if x.Count == 0 {
		x.Priority, x.Every = priority, every
	}
	if x.Priority != priority {
		x.Priority = ""
	}
	x.Count += count
	x.Every &= every
	x.Any |= any
}

// have notes how many threads one side has.
func (x *tuneAnswer) have(threads int) {
	const bits = 64
	if threads <= bits {
		x.Total = max(x.Total, threads)
	}
}

func (r *Recorder) serveTune(w http.ResponseWriter, q *http.Request) {
	var in tuneRequest
	if !accept(w, q, &in) {
		return
	}
	if _, ok := in.Priority.Nice(); in.Group == "" || !ok && in.Priority != "" {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	x, err := r.tune(in)
	if err != nil {
		http.Error(w, err.Error(), http.StatusGatewayTimeout)
		return
	}
	reply(w, x)
}

func (r *Recorder) tune(q tuneRequest) (*tuneAnswer, error) {
	const patience = 5 * time.Second
	x := &tuneAnswer{}
	answers, asked := r.askToTune(q, x)
	timeUp := time.After(patience)
	for range asked {
		select {
		case a := <-answers:
			priority := process.OfNice(a.Nicest)
			if priority != process.OfNice(a.Rudest) {
				priority = ""
			}
			x.add(a.Count, priority, a.Every, a.Any)
			x.Refused += a.Refused
			x.have(a.Threads)
		case <-timeUp:
			return nil, errors.New("WSL does not answer")
		}
	}
	return x, nil
}

// askToTune does the Windows side, and asks the agents to do theirs.
func (r *Recorder) askToTune(q tuneRequest, x *tuneAnswer) (answers <-chan agentproto.Tuned, asked int) {
	groupOf := q.Mode.key()
	inside := map[string][]agentproto.Target{}
	r.mu.Lock()
	defer r.mu.Unlock()
	for p := range r.running() {
		if groupOf(p.Source, &p.Def) != q.Group {
			continue
		}
		if !p.CanTune() {
			x.Kept++
			continue
		}
		if p.Source != history.Windows {
			inside[p.Source] = append(inside[p.Source], agentproto.Target{PID: p.PID, Start: p.StartKey})
			continue
		}
		now, err := r.cfg.Windows.Tune(p, process.Tuning{Priority: q.Priority, Threads: q.Threads})
		if errors.Is(err, winsample.ErrEnded) {
			continue // since the last sample
		}
		if err != nil {
			log.Printf("tune %s, PID %d: %v", p.Name, p.PID, err)
			x.Refused++
			continue
		}
		x.add(1, now.Priority, now.Threads, now.Threads)
		if r.windows != nil {
			x.have(int(r.windows.Totals[history.WinThreads]))
		}
	}
	var nice *int
	if n, ok := q.Priority.Nice(); ok {
		nice = &n
	}
	all := make(chan agentproto.Tuned, len(inside)) // nobody has to wait for the reader
	for distro, targets := range inside {
		if r.distros[distro].commands.Send(agentproto.Tune(r.tunings.expect(all), nice, q.Threads, targets)) {
			asked++
		} else {
			x.Refused += len(targets)
		}
	}
	return all, asked
}

// tunings are the requests to agents that have no answer yet; r.mu is held.
type tunings struct {
	last    uint64
	waiting map[uint64]chan<- agentproto.Tuned
}

// expect returns the number for a request whose answer goes to c.
func (t *tunings) expect(c chan<- agentproto.Tuned) (request uint64) {
	const most = 100 // of agents that have ended without an answer
	if len(t.waiting) >= most {
		clear(t.waiting)
	}
	t.last++
	t.waiting[t.last] = c
	return t.last
}

func (t *tunings) answer(a agentproto.Tuned) {
	if c := t.waiting[a.Request]; c != nil {
		delete(t.waiting, a.Request)
		c <- a
	}
}
