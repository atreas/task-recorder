// Package tray shows the load of the PC as four live bars in the notification
// area of the taskbar.
package tray

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
)

// Levels are the loads of CPU, memory, disk and network, from 0 to 1.
type Levels [4]float64

// The colors of the four, the same as in the window.
var hues = [len(Levels{})]color.NRGBA{{0x02, 0x80, 0xf7, 255}, {0xc1, 0x4a, 0xbb, 255}, {0x1b, 0xb6, 0x85, 255}, {0xf0, 0x72, 0x0a, 255}}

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

// draw paints a square icon of four bars.
func draw(size int, heights [len(Levels{})]int, empty color.NRGBA) *image.NRGBA {
	m := image.NewNRGBA(image.Rect(0, 0, size, size))
	n := len(heights)
	gap := max(1, size/16)
	width := (size - (n-1)*gap) / n
	left := (size - n*width - (n-1)*gap) / 2
	for i, h := range heights {
		x0 := left + i*(width+gap)
		for y := range size {
			c := empty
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

// AppIcon returns the program's own icon as an .ico file with the usual sizes.
func AppIcon() ([]byte, error) {
	example := Levels{.55, .8, .4, 1}
	sizes := []int{16, 20, 24, 32, 48, 64, 256}
	head := binary.LittleEndian.AppendUint16([]byte{0, 0, 1, 0}, uint16(len(sizes)))
	var body bytes.Buffer
	for _, n := range sizes {
		offset := 6 + 16*len(sizes) + body.Len()
		before := body.Len()
		if err := png.Encode(&body, draw(n, example.heights(n), color.NRGBA{})); err != nil {
			return nil, err
		}
		head = append(head, byte(n), byte(n), 0, 0, 1, 0, 32, 0) // 256 is written as 0
		head = binary.LittleEndian.AppendUint32(head, uint32(body.Len()-before))
		head = binary.LittleEndian.AppendUint32(head, uint32(offset))
	}
	return append(head, body.Bytes()...), nil
}
