//go:build windows

package recorder

import (
	"errors"
	"log"
	"maps"
	"os"
	"slices"
	"time"

	"github.com/atreas/task-recorder/internal/session"
	"github.com/atreas/task-recorder/internal/wsl"
)

// WatchWSL keeps an agent in every running distro until stop is closed. It
// never starts WSL: it only looks while the virtual machine is up anyway.
func (r *Recorder) WatchWSL(stop <-chan struct{}) {
	const (
		alone    = 15 * time.Second // between looks while no agent runs
		attached = time.Minute
	)
	type ended struct {
		distro string
		wait   time.Duration
	}
	v := visits{under: map[string]bool{}, notBefore: map[string]time.Time{}}
	ends := make(chan ended)
	timer := time.NewTimer(0)
	for {
		select {
		case <-stop:
			return
		case e := <-ends:
			delete(v.under, e.distro)
			v.notBefore[e.distro] = time.Now().Add(e.wait)
			timer.Reset(min(e.wait, alone))
			continue
		case <-timer.C:
		}
		running, err := r.runningDistros()
		if err != nil {
			logError("list of distros", err)
			timer.Reset(attached)
			continue
		}
		for _, name := range v.begin(running, time.Now()) {
			go func() {
				wait := r.record(name)
				select {
				case ends <- ended{name, wait}:
				case <-stop:
				}
			}()
		}
		if len(v.under) > 0 {
			timer.Reset(attached)
		} else {
			timer.Reset(alone)
		}
	}
}

// visits are the stays of an agent in a distro.
type visits struct {
	under     map[string]bool      // the ones that go on, by distro
	notBefore map[string]time.Time // when the next one may begin
}

// begin returns the distros that an agent should go to now.
func (v *visits) begin(running []string, now time.Time) (names []string) {
	// The wait is over for those that have stopped: if they run again, it is
	// because someone wants to use them.
	maps.DeleteFunc(v.notBefore, func(name string, _ time.Time) bool { return !slices.Contains(running, name) })
	for _, name := range running {
		if !v.under[name] && !now.Before(v.notBefore[name]) {
			v.under[name] = true
			names = append(names, name)
		}
	}
	return names
}

func (r *Recorder) runningDistros() ([]string, error) {
	r.mu.Lock()
	up := r.vmUp
	r.mu.Unlock()
	if !up {
		return nil, nil
	}
	return wsl.Running()
}

// record runs the agent in a distro until it ends, and returns how long to
// wait before the next try.
func (r *Recorder) record(name string) time.Duration {
	const (
		afterFailure = 10 * time.Second
		afterIdle    = 3 * time.Minute // enough for WSL to shut the distro down
		afterRefusal = time.Minute
		never        = 365 * 24 * time.Hour
	)
	agent, err := wsl.Connect(name)
	if err != nil {
		logError(name, err)
		if errors.Is(err, wsl.ErrNoAgent) {
			return never
		}
		return afterRefusal
	}
	log.Printf("%s: connected", name)
	d := r.Attach(name, agent, time.Now())
	idle := false
	agent.Listen(func(message any) bool {
		idle = !d.Receive(message, time.Now())
		return !idle
	})
	err = agent.Close()
	d.Detach(time.Now())
	if idle {
		log.Printf("%s: left, because nobody uses it", name)
		return afterIdle
	}
	log.Printf("%s: the agent has ended: %v", name, err)
	return afterFailure
}

// WatchSessions reads the titles of the Claude Code sessions on the Windows
// side until stop is closed. The agents do it on the WSL side.
func (r *Recorder) WatchSessions(stop <-chan struct{}) {
	const every = 20 * time.Second
	home, err := os.UserHomeDir()
	if err != nil {
		logError("titles of sessions", err)
		return
	}
	titles := session.NewTitles(home)
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	for {
		select {
		case <-stop:
			return
		case <-ticker.C:
		}
		titles.Look(r.windowsSessions(), time.Now(), func(id, title string) {
			r.mu.Lock()
			defer r.mu.Unlock()
			r.names.session(id, time.Now()).Name = title
		})
	}
}

func (r *Recorder) windowsSessions() (ids []string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, p := range r.cfg.Windows.Procs() {
		if p.Session != "" && !slices.Contains(ids, p.Session) {
			ids = append(ids, p.Session)
		}
	}
	return ids
}
