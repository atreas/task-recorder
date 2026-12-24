//go:build windows

package nettrace

import (
	"encoding/binary"
	"net/netip"
	"os"
	"strings"
	"testing"
	"time"
	"unsafe"
)

func TestTraffic(t *testing.T) {
	const pid, bytes = 1234, 1500
	for name, c := range map[string]struct {
		id         uint16
		one, other string
		ok         bool
	}{
		"IPv4 over TCP":        {10, "192.0.2.7", "192.168.1.20", true},
		"IPv4 over UDP":        {43, "192.0.2.7", "192.168.1.20", true},
		"IPv6 over TCP":        {27, "2001:db8::7", "2001:db8::20", true},
		"127 in IPv6 is fine":  {59, "7f00::1", "2001:db8::20", true},
		"loopback":             {11, "127.0.0.1", "127.0.0.1", false},
		"IPv6 loopback":        {26, "::1", "::1", false},
		"IPv4 inside of IPv6":  {26, "::ffff:127.0.0.1", "::ffff:127.0.0.2", false},
		"to its own address":   {10, "192.168.1.20", "192.168.1.20", false},
		"a connection attempt": {12, "192.0.2.7", "192.168.1.20", false},
	} {
		data := binary.LittleEndian.AppendUint32(nil, pid)
		data = binary.LittleEndian.AppendUint32(data, bytes)
		data = append(data, netip.MustParseAddr(c.one).AsSlice()...)
		data = append(data, netip.MustParseAddr(c.other).AsSlice()...)
		gotPID, got, ok := traffic(c.id, append(data, 0, 80, 1, 187)) // the ports
		if ok != c.ok || ok && (gotPID != pid || got != bytes) {
			t.Errorf("%s: %d bytes of PID %d, %v", name, got, gotPID, ok)
		}
		if _, _, ok := traffic(c.id, data[:len(data)-1]); ok {
			t.Errorf("%s: cut off, but it counts", name)
		}
	}
}

// The layouts of Windows structures are written out here, so check them.
func TestLayouts(t *testing.T) {
	var p properties
	var l logfile
	var r record
	for name, c := range map[string][2]uintptr{
		"properties":     {unsafe.Offsetof(p.name), 120},
		"mode":           {unsafe.Offsetof(l.mode), 28},
		"callback":       {unsafe.Offsetof(l.callback), 424},
		"logfile":        {unsafe.Sizeof(l), 448},
		"length of data": {unsafe.Offsetof(r.length), 86},
		"data":           {unsafe.Offsetof(r.data), 96},
	} {
		if c[0] != c[1] {
			t.Errorf("%s: %d, want %d", name, c[0], c[1])
		}
	}
}

// A trace runs for an administrator, as in CI, and is refused to anyone else.
// It has another name than the real one, which may be running.
func TestStart(t *testing.T) {
	disk, err := os.Open(`\\.\PhysicalDrive0`) // only administrators may read it
	elevated := err == nil
	disk.Close()
	x, err := Start("TaskRecorderTest")
	if !elevated {
		if err == nil || !strings.Contains(err.Error(), "administrators") {
			t.Errorf("it was not refused: %v", err)
		}
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	x.Stop()
	select {
	case <-x.Ended():
	case <-time.After(10 * time.Second):
		t.Error("it does not end")
	}
}
