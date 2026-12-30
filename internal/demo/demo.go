//go:build windows

// Package demo makes up a PC with WSL and lets the recorder watch it. It is
// for trying the program out, and for screenshots that show nobody's data.
// Everything after the measuring is real: the history, the events, the API and
// the window.
package demo

import (
	"context"
	"errors"
	"time"

	"github.com/atreas/task-recorder/internal/recorder"
)

// Switch stands in for a real one in the registry.
type Switch struct{ Value bool }

// On says whether the switch was turned on.
func (s *Switch) On() bool { return s.Value }

// Set turns the switch.
func (s *Switch) Set(on bool) error { s.Value = on; return nil }

// Updates stands in for the updater. It never finds anything.
type Updates struct{ Switch }

// Waiting is part of recorder.Updates.
func (*Updates) Waiting() string { return "" }

// Look is part of recorder.Updates.
func (*Updates) Look(context.Context) (string, error) { return "", nil }

// Install is part of recorder.Updates.
func (*Updates) Install(context.Context) error { return errors.New("the demo cannot be updated") }

const (
	past       = 24 * time.Hour
	recent     = 90 * time.Minute // with every tick, like a real recording
	coarseStep = 10 * time.Second
	fineStep   = 2 * time.Second
	liveStep   = time.Second
)

// WritePast writes a day of history up to now. Nobody should ask for it before
// that, because the window reads the past only once.
func WritePast(r *recorder.Recorder, w *World) {
	w.distro = r.Attach(distroName, w, w.start)
	for at := w.start; at.Before(w.now); {
		w.tick(at)
		r.Step(at)
		if w.now.Sub(at) > recent {
			at = at.Add(coarseStep)
		} else {
			at = at.Add(fineStep)
		}
	}
	w.tick(time.Now()) // or it would count as stuck, if all this has taken long
}

// Run goes on live after WritePast, until stop is closed.
func Run(r *recorder.Recorder, w *World, stop <-chan struct{}) {
	go func() {
		t := time.NewTicker(liveStep)
		defer t.Stop()
		for {
			select {
			case at := <-t.C:
				w.tick(at)
			case <-stop:
				return
			}
		}
	}()
	r.Run(stop)
}

// tick reports what happens inside WSL.
func (w *World) tick(at time.Time) {
	for _, m := range w.linux(at) {
		w.distro.Receive(m, at)
	}
}
