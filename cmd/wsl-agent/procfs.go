//go:build linux

package main

import (
	"bytes"
	"syscall"
)

// reader reads small files into one buffer that it keeps. What it returns is
// only valid until the next call.
type reader struct{ buf []byte }

func (r *reader) file(path string) []byte {
	fd, err := syscall.Open(path, syscall.O_RDONLY|syscall.O_CLOEXEC, 0)
	if err != nil {
		return nil
	}
	defer syscall.Close(fd)
	n := 0
	for n < len(r.buf) {
		m, err := syscall.Read(fd, r.buf[n:])
		if err == syscall.EINTR {
			continue
		}
		if m <= 0 || err != nil {
			break
		}
		n += m
	}
	return r.buf[:n]
}

// again reads an open file of /proc from the start. The kernel writes it anew
// each time, which saves opening and closing it.
func (r *reader) again(fd int) []byte {
	for {
		n, err := syscall.Pread(fd, r.buf, 0)
		if err == syscall.EINTR {
			continue
		}
		return r.buf[:max(0, n)]
	}
}

// number reads the digits at the start of b.
func number(b []byte) (v uint64) {
	for _, c := range b {
		if c < '0' || c > '9' {
			break
		}
		v = v*10 + uint64(c-'0')
	}
	return v
}

// value finds a line like "Name:   123 kB" and returns its number.
func value(b []byte, name string) uint64 {
	i := bytes.Index(b, []byte(name))
	if i < 0 {
		return 0
	}
	return number(bytes.TrimLeft(b[i+len(name):], ": \t"))
}

func lines(b []byte) [][]byte { return bytes.Split(b, []byte{'\n'}) }
