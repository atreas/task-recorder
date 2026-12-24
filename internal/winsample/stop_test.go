//go:build windows

package winsample

import (
	"errors"
	"testing"
	"time"

	"github.com/atreas/task-recorder/internal/winapi"
)

func TestStopEndsOnlyTheRightProcess(t *testing.T) {
	c := winapi.Hidden(t.Context(), winapi.SystemFile("ping.exe"), "-n", "60", "127.0.0.1")
	if err := c.Start(); err != nil {
		t.Skip(err)
	}
	ended := make(chan struct{})
	go func() { c.Wait(); close(ended) }()
	defer c.Process.Kill()
	s := New()
	s.Sample(time.Now())
	p := s.Procs()[uint32(c.Process.Pid)]
	if p == nil {
		t.Fatal("the process was not found")
	}
	reused := *p
	reused.StartKey++
	if err := s.Stop(&reused); !errors.Is(err, ErrEnded) {
		t.Errorf("a reused PID gave %v", err)
	}
	select {
	case <-ended:
		t.Fatal("the wrong process was stopped")
	default:
	}
	if err := s.Stop(p); err != nil {
		t.Fatal(err)
	}
	select {
	case <-ended:
	case <-time.After(5 * time.Second):
		t.Error("the process still runs")
	}
}
