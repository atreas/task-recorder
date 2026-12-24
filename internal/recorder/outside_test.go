//go:build windows

package recorder

import (
	"slices"
	"testing"
	"time"
)

func TestWhenAgentsVisitADistro(t *testing.T) {
	v := newVisits()
	now := boot
	begins := func(running, want []string) {
		t.Helper()
		now = now.Add(15 * time.Second)
		if got := v.begin(running, now); !slices.Equal(got, want) {
			t.Errorf("begins with %v, want %v", got, want)
		}
	}
	both, debian := []string{"Ubuntu", "Debian"}, []string{"Debian"}
	begins(both, both)
	begins(both, nil)

	v.end("Ubuntu", now.Add(5*time.Minute)) // so that it can stop
	begins(both, nil)
	begins(nil, nil) // wsl.exe has failed
	begins(both, nil)
	begins(debian, nil)
	begins(debian, nil)
	begins(both, []string{"Ubuntu"}) // it was started again

	v.end("Ubuntu", now.Add(40*time.Second)) // this time it does not stop
	begins(both, nil)
	begins(both, nil)
	begins(both, []string{"Ubuntu"})
}
