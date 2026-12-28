package tray

import (
	"bytes"
	"encoding/binary"
	"testing"
)

func TestBarHeights(t *testing.T) {
	m := draw(20, Levels{.25, .5, 1.4, 0, 1}.heights(20))
	var got [5]int
	for i, x := range []int{1, 5, 9, 13, 17} {
		for y := range 20 {
			if m.NRGBAAt(x, y).A == 255 {
				got[i]++
			}
		}
	}
	if want := [5]int{5, 10, 20, 0, 20}; got != want {
		t.Errorf("bars are %v high, want %v", got, want)
	}
}

func TestALittleLoadIsVisible(t *testing.T) {
	if h := (Levels{.001}).heights(16); h[0] != 1 {
		t.Errorf("height %d", h[0])
	}
}

func TestIconResource(t *testing.T) {
	const size = 20
	b := iconResource(draw(size, Levels{1, 1, 1, 1, 1}.heights(size)))
	if want := 40 + 4*size*size + 4*size; len(b) != want {
		t.Fatalf("%d bytes, want %d", len(b), want)
	}
	if h := binary.LittleEndian.Uint32(b[8:]); h != 2*size {
		t.Errorf("height %d", h)
	}
	if px := b[40:44]; !bytes.Equal(px, []byte{0xf7, 0x80, 0x02, 0xff}) { // blue first
		t.Errorf("first pixel % x", px)
	}
}
