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
	Name    string `json:"name"`  // its drive letters
	Model   string `json:"model"` // as the maker calls it
	SSD     bool   `json:"ssd"`
	Busy    int    `json:"busy"`    // 1/100 %
	Read    int64  `json:"read"`    // KB/s
	Written int64  `json:"written"` // KB/s
}

type disk struct {
	Disk
	handle syscall.Handle
	number uint32
	last   diskPerformance
	gone   bool
	inFile bool // a virtual disk, whose traffic shows up again on the disk that its file is on
}

type disks struct {
	all   []*disk
	ticks int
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

// refresh finds disks that were plugged in, drops those that were taken out,
// and looks up the drive letters.
func (d *disks) refresh() {
	const most = 32
	open := map[uint32]*disk{}
	for _, x := range d.all {
		if x.gone {
			winapi.CloseHandle(x.handle)
		} else {
			open[x.number] = x
		}
	}
	d.all = nil
	letters := driveLetters()
	for i := range uint32(most) {
		x := open[i]
		if x == nil {
			h, err := openDevice(`\\.\PhysicalDrive` + strconv.Itoa(int(i)))
			if err != nil {
				continue
			}
			x = &disk{handle: h, number: i}
			x.describe()
		}
		x.Name = strings.Join(letters[i], " ")
		d.all = append(d.all, x)
	}
}

// driveLetters maps the number of each disk to the drives on it. It leaves out
// network drives, because opening one can take any time.
func driveLetters() map[uint32][]string {
	letters := map[uint32][]string{}
	for drive, device := range drives {
		if !strings.HasPrefix(device, localVolume) {
			continue
		}
		h, err := openDevice(`\\.\` + drive)
		if err != nil {
			continue
		}
		var id struct{ kind, number, partition uint32 }
		if control(h, ioctlDeviceNumber, nil, &id) && id.kind == deviceIsDisk {
			letters[id.number] = append(letters[id.number], drive)
		}
		winapi.CloseHandle(h)
	}
	return letters
}

func (d *disk) describe() {
	const productIDOffset, busOffset, busVirtualFile, seekPenalty = 16, 28, 15, 8
	var query [12]byte
	var out [1024]byte
	query[0] = propertyDevice
	if control(d.handle, ioctlQueryProperty, query[:], &out) {
		d.inFile = binary.LittleEndian.Uint32(out[busOffset:]) == busVirtualFile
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

// sample returns the bytes that all disks moved since the last call, which was
// length ms ago, and the share of time the busiest one worked.
func (d *disks) sample(length int64) (moved uint64, busy float64) {
	const refreshEvery = 30 // samples
	if d.ticks%refreshEvery == 0 {
		d.refresh()
	}
	d.ticks++
	for _, x := range d.all {
		var now diskPerformance
		if x.gone = !control(x.handle, ioctlDiskPerformance, nil, &now); x.gone {
			continue
		}
		if bytes, share := x.update(&now, length); !x.inFile {
			moved += bytes
			busy = max(busy, share)
		}
	}
	return moved, busy
}

// update returns the bytes that the disk moved and the share of time it
// worked. Its clock goes on while the PC sleeps, unlike the one of length.
func (d *disk) update(now *diskPerformance, length int64) (moved uint64, busy float64) {
	const perMs, perSecond = 1e4, 1e7 // in 100 ns
	last := d.last
	d.last = *now
	if last.at == 0 || now.at <= last.at || now.idle < last.idle {
		return 0, 0
	}
	span := min(float64(now.at-last.at), float64(length)*perMs)
	read, written := now.read-min(now.read, last.read), now.written-min(now.written, last.written)
	busy = max(0, 1-float64(now.idle-last.idle)/span)
	d.Busy = int(math.Round(busy * 10_000))
	d.Read, d.Written = int64(float64(read)/1024*perSecond/span), int64(float64(written)/1024*perSecond/span)
	return read + written, busy
}

// list returns the disks that have a drive letter.
func (d *disks) list() []Disk {
	list := []Disk{}
	for _, x := range d.all {
		if !x.gone && x.Name != "" {
			list = append(list, x.Disk)
		}
	}
	return list
}
