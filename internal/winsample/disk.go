//go:build windows

package winsample

import (
	"encoding/binary"
	"math"
	"strconv"
	"strings"
	"syscall"
	"unsafe"

	"github.com/atreas/task-recorder/internal/winapi"
)

// Disk is one physical disk and what it did in the last sample.
type Disk struct {
	Name  string `json:"name"`  // its drive letters
	Model string `json:"model"` // as the maker calls it
	SSD   bool   `json:"ssd"`
	Busy  int    `json:"busy"`  // 1/100 %
	Read  int64  `json:"read"`  // KB/s
	Write int64  `json:"write"` // KB/s
}

type disk struct {
	Disk
	handle  syscall.Handle
	number  uint32
	last    diskPerformance
	present bool
}

type disks struct {
	all       []*disk
	lastMoved uint64
	busy      float64 // of the busiest one, from 0 to 1
}

// Control codes and values of DeviceIoControl.
const (
	ioctlDiskPerformance = 0x70020
	ioctlDeviceNumber    = 0x2D1080
	ioctlQueryProperty   = 0x2D1400
	propertyDevice       = 0
	propertySeekPenalty  = 7
	deviceIsDisk         = 7
)

// diskPerformance is DISK_PERFORMANCE. Times are in 100 ns.
type diskPerformance struct {
	read, written uint64
	_             [2]uint64 // time spent reading and writing
	idle          uint64
	_             [4]uint32 // numbers of requests
	at            uint64
	_             uint32 // number of the disk
	_             [8]uint16
}

func control[T any](h syscall.Handle, code uint32, in []byte, out *T) bool {
	var n uint32
	var input unsafe.Pointer
	if len(in) > 0 {
		input = unsafe.Pointer(&in[0])
	}
	r, _, _ := deviceControl.Call(uintptr(h), uintptr(code), uintptr(input), uintptr(len(in)),
		uintptr(unsafe.Pointer(out)), unsafe.Sizeof(*out), uintptr(unsafe.Pointer(&n)), 0)
	return r != 0
}

// openDevice opens a disk or volume without any access rights. That is enough
// for its counters and description, and needs no administrator.
func openDevice(path string) (syscall.Handle, error) {
	return syscall.CreateFile(winapi.UTF16(path), 0, syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE, nil, syscall.OPEN_EXISTING, 0, 0)
}

func openDisks() (d disks) {
	const most = 32
	letters := driveLetters()
	for i := range uint32(most) {
		h, err := openDevice(`\\.\PhysicalDrive` + strconv.Itoa(int(i)))
		if err != nil {
			continue
		}
		x := &disk{handle: h, number: i}
		x.Name = strings.Join(letters[i], " ")
		x.describe()
		d.all = append(d.all, x)
	}
	return d
}

// driveLetters maps the number of each disk to the drives on it.
func driveLetters() map[uint32][]string {
	letters := map[uint32][]string{}
	for d := 'A'; d <= 'Z'; d++ {
		name := string(d) + ":"
		h, err := openDevice(`\\.\` + name)
		if err != nil {
			continue
		}
		var id struct{ kind, number, partition uint32 }
		if control(h, ioctlDeviceNumber, nil, &id) && id.kind == deviceIsDisk {
			letters[id.number] = append(letters[id.number], name)
		}
		winapi.CloseHandle(h)
	}
	return letters
}

func (d *disk) describe() {
	const productIDOffset, seekPenalty = 16, 8
	var query [12]byte
	var out [1024]byte
	query[0] = propertyDevice
	if control(d.handle, ioctlQueryProperty, query[:], &out) {
		if at := binary.LittleEndian.Uint32(out[productIDOffset:]); at > 0 && int(at) < len(out) {
			model, _, _ := strings.Cut(string(out[at:]), "\x00")
			d.Model = strings.TrimSpace(model)
		}
	}
	query[0] = propertySeekPenalty // does it have to move a head?
	if control(d.handle, ioctlQueryProperty, query[:], &out) {
		d.SSD = out[seekPenalty] == 0
	}
}

// sample returns the bytes that all disks moved since the last call, and the
// share of time the busiest one worked.
func (d *disks) sample() (moved uint64, busy float64) {
	total := uint64(0)
	for _, x := range d.all {
		var now diskPerformance
		if x.present = control(x.handle, ioctlDiskPerformance, nil, &now); !x.present {
			continue
		}
		total += now.read + now.written
		busy = max(busy, x.update(&now))
	}
	if d.lastMoved != 0 {
		moved = total - min(total, d.lastMoved)
	}
	d.lastMoved, d.busy = total, busy
	return moved, busy
}

func (d *disk) update(now *diskPerformance) (busy float64) {
	last := d.last
	d.last = *now
	if last.at == 0 || now.at <= last.at || now.idle < last.idle {
		return 0
	}
	span := float64(now.at - last.at)
	kbPerSecond := func(now, last uint64) int64 {
		return int64(float64(now-min(now, last)) / 1024 / (span / 1e7))
	}
	busy = max(0, 1-float64(now.idle-last.idle)/span)
	d.Busy = int(math.Round(busy * 10_000))
	d.Read, d.Write = kbPerSecond(now.read, last.read), kbPerSecond(now.written, last.written)
	return busy
}

// present returns the disks that have a drive letter.
func (d *disks) present() []Disk {
	list := []Disk{}
	for _, x := range d.all {
		if x.present && x.Name != "" {
			list = append(list, x.Disk)
		}
	}
	return list
}
