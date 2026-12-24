//go:build windows

// Package nettrace counts network traffic by process, from the events that
// the Windows kernel reports. Windows allows this to administrators only, so
// the recorder starts a second copy of itself for it that does nothing else.
package nettrace

import (
	"encoding/binary"
	"errors"
	"fmt"
	"net/netip"
	"sync"
	"syscall"
	"unsafe"

	"github.com/atreas/task-recorder/internal/winapi"
)

var (
	controlTrace = winapi.Advapi32.NewProc("ControlTraceW")
	startTrace   = winapi.Advapi32.NewProc("StartTraceW")
	enableTrace  = winapi.Advapi32.NewProc("EnableTraceEx2")
	openTrace    = winapi.Advapi32.NewProc("OpenTraceW")
	processTrace = winapi.Advapi32.NewProc("ProcessTrace")
)

const sessionName = "TaskRecorderNetwork"

type guid struct {
	a    uint32
	b, c uint16
	d    [8]byte
}

// Microsoft-Windows-Kernel-Network
var provider = guid{0x7dd42a49, 0x5329, 0x4832, [8]byte{0x8d, 0xfd, 0x43, 0xd9, 0x79, 0x15, 0x3a, 0x88}}

// properties is EVENT_TRACE_PROPERTIES with room for the name behind it.
type properties struct {
	size, provider                      uint32
	historical, stamp                   uint64
	id                                  guid
	clock, flags                        uint32
	bufferKB, minBuffers, maxBuffers    uint32
	maxFile, mode, flushSeconds, enable uint32
	age                                 int32
	buffers, free, lost, written        uint32
	logLost, realTimeLost               uint32
	thread                              uintptr
	logOffset, nameOffset               uint32
	name                                [128]uint16
}

const modeRealTime = 0x100

func newProperties() *properties {
	const guidGiven = 0x20000
	p := &properties{clock: 1, flags: guidGiven, bufferKB: 64, minBuffers: 4, maxBuffers: 16, mode: modeRealTime, flushSeconds: 1}
	p.size, p.nameOffset = uint32(unsafe.Sizeof(*p)), uint32(unsafe.Offsetof(p.name))
	return p
}

// logfile is EVENT_TRACE_LOGFILEW. The parts without a name are not used.
type logfile struct {
	_        *uint16
	session  *uint16
	_        [12]byte
	mode     uint32
	_        [368]byte
	_        uintptr
	_        [3]uint32
	callback uintptr
	_        uint32
	_        uintptr
}

// record is EVENT_RECORD, also without the parts that are not used.
type record struct {
	_      [40]byte
	id     uint16
	_      [44]byte
	length uint16
	_      uintptr
	data   *byte
}

// Trace is a running trace. There can only be one.
type Trace struct {
	mu     sync.Mutex
	bytes  map[uint32]uint64
	handle uint64
	ended  chan struct{}
}

// Start begins to count. A trace that a crash left behind is replaced.
func Start() (*Trace, error) {
	stop(0)
	t := &Trace{bytes: map[uint32]uint64{}, ended: make(chan struct{})}
	r, _, _ := startTrace.Call(uintptr(unsafe.Pointer(&t.handle)), uintptr(unsafe.Pointer(winapi.UTF16(sessionName))), uintptr(unsafe.Pointer(newProperties())))
	if err := failure("start trace", r); err != nil {
		return nil, err
	}
	const enable, informational, ipv4AndIPv6 = 1, 4, 0x10 | 0x20
	r, _, _ = enableTrace.Call(uintptr(t.handle), uintptr(unsafe.Pointer(&provider)), enable, informational, ipv4AndIPv6, 0, 0, 0)
	err := failure("enable trace", r)
	if err == nil {
		err = t.listen()
	}
	if err != nil {
		t.Stop()
		return nil, err
	}
	return t, nil
}

func failure(step string, result uintptr) error {
	switch e := syscall.Errno(result); e {
	case 0:
		return nil
	case syscall.ERROR_ACCESS_DENIED:
		return errors.New("only administrators may see network traffic by app")
	default:
		return fmt.Errorf("%s: %w", step, e)
	}
}

// listen receives the events on a thread of its own until the trace stops.
func (t *Trace) listen() error {
	const eventRecords, invalid = 0x10000000, ^uintptr(0)
	h, _, err := openTrace.Call(uintptr(unsafe.Pointer(&logfile{
		session: winapi.UTF16(sessionName), mode: modeRealTime | eventRecords, callback: syscall.NewCallback(t.event),
	})))
	if h == invalid {
		return fmt.Errorf("open trace: %w", err)
	}
	go func() {
		defer close(t.ended)
		handle := uint64(h)
		processTrace.Call(uintptr(unsafe.Pointer(&handle)), 1, 0, 0)
	}()
	return nil
}

func (t *Trace) event(r *record) uintptr {
	if r.data == nil {
		return 0
	}
	if pid, n, ok := traffic(r.id, unsafe.Slice(r.data, r.length)); ok {
		t.mu.Lock()
		t.bytes[pid] += uint64(n)
		t.mu.Unlock()
	}
	return 0
}

// traffic returns which process moved how many bytes. ok is false for other
// events, and for traffic that does not leave this PC. The data starts with
// the PID, the number of bytes, and the addresses of both sides.
func traffic(id uint16, data []byte) (pid, bytes uint32, ok bool) {
	const addresses = 8
	size := 0
	switch id { // sent and received, by TCP and by UDP
	case 10, 11, 42, 43:
		size = 4 // IPv4
	case 26, 27, 58, 59:
		size = 16 // IPv6
	default:
		return 0, 0, false
	}
	if len(data) < addresses+2*size {
		return 0, 0, false
	}
	one, _ := netip.AddrFromSlice(data[addresses:][:size])
	other, _ := netip.AddrFromSlice(data[addresses+size:][:size])
	if one == other || one.Unmap().IsLoopback() {
		return 0, 0, false
	}
	return binary.LittleEndian.Uint32(data), binary.LittleEndian.Uint32(data[4:]), true
}

// Take returns the bytes by PID since the last call.
func (t *Trace) Take() map[uint32]uint64 {
	t.mu.Lock()
	defer t.mu.Unlock()
	b := t.bytes
	t.bytes = make(map[uint32]uint64, len(b))
	return b
}

// Ended is closed once no more events come, whoever stopped the trace.
func (t *Trace) Ended() <-chan struct{} { return t.ended }

// Stop ends the trace.
func (t *Trace) Stop() { stop(t.handle) }

// stop ends the trace with this handle, or the one with our name if it is 0.
func stop(handle uint64) {
	const actionStop = 1
	var name *uint16
	if handle == 0 {
		name = winapi.UTF16(sessionName)
	}
	controlTrace.Call(uintptr(handle), uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(newProperties())), actionStop)
}
