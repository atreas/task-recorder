//go:build windows

// Package demo makes up a PC with WSL and lets the recorder watch it. It is
// for trying the program out, and for screenshots that show nobody's data.
// Everything after the measuring is real: the history, the events, the API and
// the window.
package demo

import (
	"time"

	"github.com/atreas/task-recorder/internal/recorder"
)

// Startup stands in for the real entry in the registry.
type Startup struct{ on bool }

// On says whether the switch was turned on.
func (s *Startup) On() bool { return s.on }

// Set turns the switch.
func (s *Startup) Set(on bool) error { s.on = on; return nil }

const (
	past       = 24 * time.Hour
	recent     = 90 * time.Minute // with every tick, like a real recording
	coarseStep = 10 * time.Second
	fineStep   = 2 * time.Second
	liveStep   = time.Second
)

// Run writes a day of history up to now and then goes on live until stop is
// closed.
func Run(r *recorder.Recorder, w *World, stop <-chan struct{}) {
	distro := r.Attach(distroName, w, w.start)
	tick := func(at time.Time) {
		for _, m := range w.linux(at) {
			distro.Receive(m, at)
		}
	}
	for at := w.start; at.Before(w.now); {
		tick(at)
		r.Step(at)
		if w.now.Sub(at) > recent {
			at = at.Add(coarseStep)
		} else {
			at = at.Add(fineStep)
		}
	}
	tick(time.Now()) // or it would count as stuck, if all this has taken long
	go func() {
		t := time.NewTicker(liveStep)
		defer t.Stop()
		for {
			select {
			case at := <-t.C:
				tick(at)
			case <-stop:
				return
			}
		}
	}()
	r.Run(stop)
}
