// Package tray shows the load of the PC as five live bars in the notification
// area of the taskbar.
package tray

import (
	"encoding/binary"
	"image"
	"image/color"
)

// Levels are the loads of CPU, memory, disk, network and GPU, from 0 to 1.
type Levels [5]float64

// The colors of the five, the same as in the window.
var hues = [len(Levels{})]color.NRGBA{
	{0x02, 0x80, 0xf7, 255}, {0xc1, 0x4a, 0xbb, 255}, {0x1b, 0xb6, 0x85, 255}, {0xf0, 0x72, 0x0a, 255}, {0xe3, 0xcf, 0x2b, 255},
}

// track is the unfilled part of a bar. It shows on light and dark taskbars.
var track = color.NRGBA{0x80, 0x88, 0x90, 0x48}

// heights turns levels into full rows of an icon with size rows. Two loads
// with the same heights look the same.
func (l Levels) heights(size int) (h [len(Levels{})]int) {
	for i, v := range l {
		h[i] = int(max(0, min(1, v))*float64(size) + 0.5)
		if v > 0 {
			h[i] = max(h[i], 1)
		}
	}
	return h
}

// draw paints a square icon of five bars.
func draw(size int, heights [len(Levels{})]int) *image.NRGBA {
	m := image.NewNRGBA(image.Rect(0, 0, size, size))
	n := len(heights)
	gap := max(1, size/16)
	width := (size - (n-1)*gap) / n
	left := (size - n*width - (n-1)*gap) / 2
	for i, h := range heights {
		x0 := left + i*(width+gap)
		for y := range size {
			c := track
			if y >= size-h {
				c = hues[i]
			}
			for x := x0; x < x0+width; x++ {
				m.SetNRGBA(x, y, c)
			}
		}
	}
	return m
}

// iconResource encodes an image the way Windows keeps icons in memory: a
// bitmap header, the pixels from the bottom up, and an empty mask.
func iconResource(m *image.NRGBA) []byte {
	size := m.Rect.Dx()
	maskRow := (size + 31) / 32 * 4
	b := make([]byte, 0, 40+4*size*size+maskRow*size)
	b = binary.LittleEndian.AppendUint32(b, 40)
	b = binary.LittleEndian.AppendUint32(b, uint32(size))
	b = binary.LittleEndian.AppendUint32(b, uint32(2*size)) // pixels and mask
	b = binary.LittleEndian.AppendUint16(b, 1)
	b = binary.LittleEndian.AppendUint16(b, 32)
	b = append(b, make([]byte, 24)...)
	for y := size - 1; y >= 0; y-- {
		row := m.Pix[y*m.Stride:]
		for x := range size {
			b = append(b, row[4*x+2], row[4*x+1], row[4*x], row[4*x+3])
		}
	}
	return append(b, make([]byte, maskRow*size)...)
}
