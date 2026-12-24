//go:build windows

package winsample

import (
	"syscall"
	"unsafe"
)

var (
	iphlpapi  = syscall.NewLazyDLL("iphlpapi.dll")
	getTable  = iphlpapi.NewProc("GetIfTable2")
	getRow    = iphlpapi.NewProc("GetIfEntry2")
	freeTable = iphlpapi.NewProc("FreeMibTable")
)

// Adapter is a network adapter and what it moved in the last sample.
type Adapter struct {
	Name  string `json:"name"`
	Speed int64  `json:"speed"` // kbit/s, like the ones below
	In    int64  `json:"in"`
	Out   int64  `json:"out"`
}

type adapter struct {
	Adapter
	index          uint32
	received, sent uint64
	started        bool
}

type adapters struct {
	all   []*adapter
	row   []uint64 // a MIB_IF_ROW2, aligned
	ticks int
}

// Offsets in MIB_IF_ROW2.
const (
	rowIndex     = 8
	rowAlias     = 28
	rowAliasSize = 257
	rowFlags     = 1152
	rowStatus    = 1156
	rowSendSpeed = 1192
	rowRecvSpeed = 1200
	rowReceived  = 1208
	rowSent      = 1280
	rowSize      = 1352

	tableRows = 8 // in MIB_IF_TABLE2, after the count

	flagHardware = 1
	flagFilter   = 2
	statusUp     = 1
	noSpeed      = 1 << 50 // anything above means unknown
)

func at[T any](p unsafe.Pointer, offset int) T { return *(*T)(unsafe.Add(p, offset)) }

// refresh looks for real adapters that are connected. Virtual ones would count
// the same bytes a second time.
func (a *adapters) refresh() {
	known := map[uint32]*adapter{}
	for _, x := range a.all {
		known[x.index] = x
	}
	var table unsafe.Pointer
	if r, _, _ := getTable.Call(uintptr(unsafe.Pointer(&table))); r != 0 || table == nil {
		return
	}
	defer freeTable.Call(uintptr(table))
	a.all = nil
	for i := range int(at[uint32](table, 0)) {
		row := unsafe.Add(table, tableRows+i*rowSize)
		if f := at[byte](row, rowFlags); f&flagHardware == 0 || f&flagFilter != 0 || at[uint32](row, rowStatus) != statusUp {
			continue
		}
		index := at[uint32](row, rowIndex)
		x := known[index]
		if x == nil {
			x = &adapter{index: index}
		}
		x.Name = syscall.UTF16ToString(unsafe.Slice((*uint16)(unsafe.Add(row, rowAlias)), rowAliasSize))
		if speed := max(at[uint64](row, rowSendSpeed), at[uint64](row, rowRecvSpeed)); speed < noSpeed {
			x.Speed = int64(speed / 1000)
		}
		a.all = append(a.all, x)
	}
}

// sample returns the bytes moved since the last call, which was length ms ago.
func (a *adapters) sample(length int64) (moved uint64) {
	const refreshEvery = 30 // samples; the list of all adapters takes a while
	if a.ticks%refreshEvery == 0 {
		a.refresh()
	}
	a.ticks++
	row := unsafe.Pointer(&a.row[0])
	for _, x := range a.all {
		clear(a.row)
		*(*uint32)(unsafe.Add(row, rowIndex)) = x.index
		if r, _, _ := getRow.Call(uintptr(row)); r != 0 {
			continue
		}
		received, sent := at[uint64](row, rowReceived), at[uint64](row, rowSent)
		if x.started {
			in, out := received-min(received, x.received), sent-min(sent, x.sent)
			moved += in + out
			x.In, x.Out = int64(in*8)/max(length, 1), int64(out*8)/max(length, 1)
		}
		x.received, x.sent, x.started = received, sent, true
	}
	return moved
}

func (a *adapters) list() []Adapter {
	list := []Adapter{}
	for _, x := range a.all {
		list = append(list, x.Adapter)
	}
	return list
}
