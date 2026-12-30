package process

import "testing"

func TestNiceness(t *testing.T) {
	for _, p := range []Priority{Low, BelowNormal, Normal, AboveNormal, High} {
		nice, ok := p.Nice()
		if got := OfNice(nice); !ok || got != p {
			t.Errorf("%s has niceness %d, which is %s", p, nice, got)
		}
	}
	for nice, want := range map[int]Priority{-20: High, -9: AboveNormal, -1: AboveNormal, 1: BelowNormal, 14: BelowNormal, 15: Low} {
		if got := OfNice(nice); got != want {
			t.Errorf("niceness %d is %s, want %s", nice, got, want)
		}
	}
	if _, ok := Realtime.Nice(); ok {
		t.Error("realtime can be chosen")
	}
}
