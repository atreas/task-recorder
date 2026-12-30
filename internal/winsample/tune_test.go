//go:build windows

package winsample

import (
	"errors"
	"testing"
	"time"

	"github.com/atreas/task-recorder/internal/process"
	"github.com/atreas/task-recorder/internal/winapi"
)

func TestTune(t *testing.T) {
	c := winapi.Hidden(t.Context(), winapi.SystemFile("ping.exe"), "-n", "60", "127.0.0.1")
	if err := c.Start(); err != nil {
		t.Skip(err)
	}
	defer c.Process.Kill()
	s := New()
	s.Sample(time.Now())
	p := s.Procs()[uint32(c.Process.Pid)]
	if p == nil {
		t.Fatal("the process was not found")
	}
	before, err := s.Tune(p, process.Tuning{})
	if err != nil || before.Priority == "" || before.Threads == 0 {
		t.Fatalf("at first %+v, %v", before, err)
	}
	for _, change := range []process.Tuning{{Priority: process.Low}, {Priority: process.BelowNormal, Threads: 1}, {Threads: before.Threads}} {
		now, err := s.Tune(p, change)
		if err != nil || change.Priority != "" && now.Priority != change.Priority || change.Threads != 0 && now.Threads != change.Threads {
			t.Errorf("%+v made it %+v, %v", change, now, err)
		}
	}
	reused := *p
	reused.StartKey++
	if _, err := s.Tune(&reused, process.Tuning{Priority: process.Normal}); !errors.Is(err, ErrEnded) {
		t.Errorf("a reused PID gave %v", err)
	}
	if now, err := s.Tune(p, process.Tuning{}); err != nil || now.Priority != process.BelowNormal {
		t.Errorf("another process changed it to %+v, %v", now, err)
	}
	c.Process.Kill() // it stays open until Wait
	c.Process.Release()
	for deadline := time.Now().Add(5 * time.Second); err == nil && time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		_, err = s.Tune(p, process.Tuning{})
	}
	if !errors.Is(err, ErrEnded) {
		t.Errorf("after its end: %v", err)
	}
}
