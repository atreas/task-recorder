//go:build windows

package recorder

import (
	"errors"
	"log"
	"os"
	"time"

	"github.com/atreas/task-recorder/internal/redact"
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
	notBefore := map[string]time.Time{}
	running := map[string]bool{}
	ends := make(chan ended)
	timer := time.NewTimer(0)
	for {
		select {
		case <-stop:
			return
		case e := <-ends:
			delete(running, e.distro)
			notBefore[e.distro] = time.Now().Add(e.wait)
			continue
		case <-timer.C:
		}
		if r.vmIsUp() {
			distros, _ := wsl.Running() // it also fails if none is
			for _, name := range distros {
				if running[name] || time.Now().Before(notBefore[name]) {
					continue
				}
				running[name] = true
				go func() {
					wait := r.record(name)
					select {
					case ends <- ended{name, wait}:
					case <-stop:
					}
				}()
			}
		}
		if len(running) > 0 {
			timer.Reset(attached)
		} else {
			timer.Reset(alone)
		}
	}
}

func (r *Recorder) vmIsUp() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.vmUp
}

// record runs the agent in a distro until it ends, and returns how long to
// wait before the next try.
func (r *Recorder) record(name string) time.Duration {
	const (
		afterFailure = 10 * time.Second
		afterIdle    = 3 * time.Minute
		never        = 365 * 24 * time.Hour
	)
	agent, err := wsl.Connect(name)
	if err != nil {
		logError(name, err)
		if errors.Is(err, wsl.ErrNoAgent) {
			return never
		}
		return time.Minute
	}
	d := r.Attach(name, agent, time.Now())
	idle := false
	agent.Listen(func(message any) bool {
		idle = !d.Receive(message, time.Now())
		return !idle
	})
	agent.Close()
	d.Detach(time.Now())
	log.Printf("%s: the agent ended, idle: %v", name, idle)
	if idle {
		return afterIdle
	}
	return afterFailure
}

// nameContainers looks up the names of all containers. The first try waits a
// moment, because containers often start together.
func (r *Recorder) nameContainers() {
	const tries, pause = 3, time.Second
	var found map[string]string
	var err error
	for range tries {
		time.Sleep(pause)
		if found, err = r.cfg.Containers(); err == nil {
			break
		}
	}
	if err != nil {
		logError("container names", err)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.names.addContainers(found)
}

// WatchSessions reads the titles of the Claude Code sessions on the Windows
// side until stop is closed. The agents do it on the WSL side.
func (r *Recorder) WatchSessions(stop <-chan struct{}) {
	const every, again, longest = 20 * time.Second, 5 * time.Minute, 80
	home, err := os.UserHomeDir()
	if err != nil {
		return
	}
	next := map[string]time.Time{}
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	for {
		select {
		case <-stop:
			return
		case <-ticker.C:
		}
		for id := range r.windowsSessions() {
			if time.Now().Before(next[id]) {
				continue
			}
			next[id] = time.Now().Add(again)
			path := session.Transcript(id, home)
			if path == "" {
				continue
			}
			if title := redact.Clip(session.Title(path), longest); title != "" {
				r.mu.Lock()
				r.names.setSession(id, title, "", time.Now())
				r.mu.Unlock()
			}
		}
	}
}

func (r *Recorder) windowsSessions() map[string]bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	ids := map[string]bool{}
	for _, p := range r.cfg.Windows.Procs() {
		if p.Session != "" {
			ids[p.Session] = true
		}
	}
	return ids
}
