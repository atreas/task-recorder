//go:build windows

// Package nettrace counts network traffic by process, from the events that
// the Windows kernel reports. Windows allows this to administrators only, so
// it runs in a small process of its own; see Command.
package nettrace

import (
	"errors"
	"fmt"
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

func newProperties() uintptr {
	const guidGiven, realTime = 0x20000, 0x100
	p := &properties{clock: 1, flags: guidGiven, bufferKB: 64, minBuffers: 4, maxBuffers: 16, mode: realTime, flushSeconds: 1}
	p.size, p.nameOffset = uint32(unsafe.Sizeof(*p)), uint32(unsafe.Offsetof(p.name))
	return uintptr(unsafe.Pointer(p))
}

// Trace is a running trace. There can only be one.
type Trace struct {
	mu     sync.Mutex
	bytes  map[uint32]uint64
	handle uint64
}

// ErrNotAllowed is returned to a program without administrator rights.
var ErrNotAllowed = errors.New("only administrators may see network traffic by app")

// Start begins to count. A trace that a crash left behind is replaced.
func Start() (*Trace, error) {
	const stop = 1
	name := uintptr(unsafe.Pointer(winapi.UTF16(sessionName)))
	controlTrace.Call(0, name, newProperties(), stop)
	t := &Trace{bytes: map[uint32]uint64{}}
	r, _, _ := startTrace.Call(uintptr(unsafe.Pointer(&t.handle)), name, newProperties())
	if syscall.Errno(r) == syscall.ERROR_ACCESS_DENIED {
		return nil, ErrNotAllowed
	}
	if r != 0 {
		return nil, fmt.Errorf("start trace: %w", syscall.Errno(r))
	}
	const enable, informational, ipv4AndIPv6 = 1, 4, 0x10 | 0x20
	if r, _, _ = enableTrace.Call(uintptr(t.handle), uintptr(unsafe.Pointer(&provider)), enable, informational, ipv4AndIPv6, 0, 0, 0); r != 0 {
		t.Stop()
		return nil, fmt.Errorf("enable trace: %w", syscall.Errno(r))
	}
	if err := t.listen(); err != nil {
		t.Stop()
		return nil, err
	}
	return t, nil
}

// listen receives the events on a thread of its own until the trace stops.
func (t *Trace) listen() error {
	const (
		logfileWords   = 56 // size of EVENT_TRACE_LOGFILEW and offsets in it
		offsetName     = 8
		offsetMode     = 28
		offsetCallback = 424
		realTime       = 0x100
		eventRecords   = 0x10000000
		invalid        = ^uintptr(0)
	)
	logfile := make([]uint64, logfileWords)
	base := unsafe.Pointer(&logfile[0])
	*(**uint16)(unsafe.Add(base, offsetName)) = winapi.UTF16(sessionName)
	*(*uint32)(unsafe.Add(base, offsetMode)) = realTime | eventRecords
	*(*uintptr)(unsafe.Add(base, offsetCallback)) = syscall.NewCallback(t.event)
	h, _, err := openTrace.Call(uintptr(base))
	if h == invalid {
		return fmt.Errorf("open trace: %w", err)
	}
	go func() {
		handle := uint64(h)
		processTrace.Call(uintptr(unsafe.Pointer(&handle)), 1, 0, 0)
	}()
	return nil
}

// event gets an EVENT_RECORD. The data of all events counted here starts with
// the PID, the number of bytes and the address of the other side.
func (t *Trace) event(record unsafe.Pointer) uintptr {
	const (
		offsetID     = 40
		offsetLength = 86
		offsetData   = 96
		loopback     = 127
	)
	switch *(*uint16)(unsafe.Add(record, offsetID)) {
	case 10, 11, 26, 27, 42, 43, 58, 59: // TCP and UDP, sent and received, IPv4 and IPv6
	default:
		return 0
	}
	data := *(*unsafe.Pointer)(unsafe.Add(record, offsetData))
	if *(*uint16)(unsafe.Add(record, offsetLength)) < 12 || data == nil {
		return 0
	}
	x := (*struct {
		pid, bytes uint32
		address    [4]byte
	})(data)
	if x.address[0] != loopback {
		t.mu.Lock()
		t.bytes[x.pid] += uint64(x.bytes)
		t.mu.Unlock()
	}
	return 0
}

// Take returns the bytes by PID since the last call.
func (t *Trace) Take() map[uint32]uint64 {
	t.mu.Lock()
	defer t.mu.Unlock()
	b := t.bytes
	t.bytes = make(map[uint32]uint64, len(b))
	return b
}

// Stop ends the trace.
func (t *Trace) Stop() {
	const stop = 1
	controlTrace.Call(uintptr(t.handle), 0, newProperties(), stop)
}
