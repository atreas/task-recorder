//go:build windows

package tray

import "testing"

// A shortage of memory often gives two warnings in the same moment.
func TestNoWarningIsLost(t *testing.T) {
	x := New("Test", Actions{})
	close(x.ready) // there is no window, so the messages go nowhere
	x.Warn("first", "")
	x.Warn("second", "")
	for _, want := range []string{"first", "second", ""} {
		if w, ok := x.nextWarning(); w.title != want || ok != (want != "") {
			t.Errorf("got %q, want %q", w.title, want)
		}
	}
}
