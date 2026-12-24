//go:build windows

package recorder

import (
	"slices"
	"testing"
	"time"
)

func TestWhenAgentsVisitADistro(t *testing.T) {
	v := visits{under: map[string]bool{}, notBefore: map[string]time.Time{}}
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

	delete(v.under, "Ubuntu") // the agent has left it, so that it can stop
	v.notBefore["Ubuntu"] = now.Add(time.Minute)
	begins(both, nil)
	begins(debian, nil)
	begins(both, []string{"Ubuntu"}) // it was started again

	delete(v.under, "Ubuntu") // this time it does not stop
	v.notBefore["Ubuntu"] = now.Add(40 * time.Second)
	begins(both, nil)
	begins(both, nil)
	begins(both, []string{"Ubuntu"})
}
