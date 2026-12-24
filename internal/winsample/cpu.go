//go:build windows

package winsample

import (
	"cmp"
	"math"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"unsafe"

	"github.com/atreas/task-recorder/internal/winapi"
)

// Performance counters. They are addressed by their English names, which work
// in every language of Windows.
var (
	pdh           = syscall.NewLazyDLL("pdh.dll")
	pdhOpen       = pdh.NewProc("PdhOpenQueryW")
	pdhAdd        = pdh.NewProc("PdhAddEnglishCounterW")
	pdhRemove     = pdh.NewProc("PdhRemoveCounter")
	pdhCollect    = pdh.NewProc("PdhCollectQueryData")
	pdhValue      = pdh.NewProc("PdhGetFormattedCounterValue")
	pdhValueArray = pdh.NewProc("PdhGetFormattedCounterArrayW")
)

const (
	counterUtility  = `\Processor Information(_Total)\% Processor Utility`
	counterClock    = `\Processor Information(_Total)\% Processor Performance`
	counterThreads  = `\Processor Information(*)\% Processor Utility`
	formatDouble    = 0x200
	formatUncapped  = 0x8000
	pdhMoreData     = 0x800007D2
	lastValidStatus = 1 // PDH_CSTATUS_NEW_DATA
)

type query uintptr
type counter uintptr

func (q query) add(path string) (c counter) {
	if r, _, _ := pdhAdd.Call(uintptr(q), uintptr(unsafe.Pointer(winapi.UTF16(path))), 0, uintptr(unsafe.Pointer(&c))); r != 0 {
		return 0
	}
	return c
}

// value returns the latest value of a counter. ok is false until it has been
// collected twice.
func (c counter) value() (v float64, ok bool) {
	if c == 0 {
		return 0, false
	}
	var out struct {
		status uint32
		value  float64
	}
	r, _, _ := pdhValue.Call(uintptr(c), formatDouble|formatUncapped, 0, uintptr(unsafe.Pointer(&out)))
	return out.value, r == 0 && out.status <= lastValidStatus
}

// cpuMeter measures the processor as Task Manager does: not as plain busy
// time, but counting a core that runs above its base clock for more, and one
// that is slowed down for less. Windows offers that figure only for the whole
// machine, so it is turned into a factor for the processes.
type cpuMeter struct {
	query               query
	utility, clockShare counter
	perThread           counter // 0 while nobody wants to see it
	items               []byte
	baseMHz             int
	factor              float64
	lastAll, lastBusy   uint64 // µs
}

func newCPUMeter() cpuMeter {
	m := cpuMeter{factor: 1, baseMHz: baseClock()}
	if r, _, _ := pdhOpen.Call(0, 0, uintptr(unsafe.Pointer(&m.query))); r != 0 {
		m.query = 0
		return m
	}
	m.utility, m.clockShare = m.query.add(counterUtility), m.query.add(counterClock)
	pdhCollect.Call(uintptr(m.query))
	return m
}

// sample returns the CPU time used since the last call in adjusted µs.
func (m *cpuMeter) sample() uint64 {
	var idle, kernel, user uint64 // 100 ns; kernel includes idle
	systemTimes.Call(uintptr(unsafe.Pointer(&idle)), uintptr(unsafe.Pointer(&kernel)), uintptr(unsafe.Pointer(&user)))
	utility := 0.0
	if m.query != 0 {
		if r, _, _ := pdhCollect.Call(uintptr(m.query)); r == 0 {
			utility, _ = m.utility.value()
		}
	}
	all, busy := (kernel+user)/hundredNs, (kernel+user-idle)/hundredNs
	sinceAll, sinceBusy := all-min(all, m.lastAll), busy-min(busy, m.lastBusy)
	if m.lastAll != 0 && sinceAll > 0 {
		m.factor = factor(utility/100, float64(sinceBusy)/float64(sinceAll), m.factor)
	}
	m.lastAll, m.lastBusy = all, busy
	return m.adjust(sinceBusy)
}

func (m *cpuMeter) adjust(us uint64) uint64 { return uint64(float64(us) * m.factor) }

// factor compares Task Manager's figure with the plain share of busy time. It
// never lets the machine go over 100 %, and keeps the last factor when there
// is nothing to compare.
func factor(utility, share, last float64) float64 {
	if utility <= 0 || share < 0.002 {
		return min(last, 1/max(share, 0.01))
	}
	return min(max(utility/share, 0.2), 3, 1/share)
}

// clock is the average speed of all cores in MHz, or 0.
func (m *cpuMeter) clock() int {
	percent, ok := m.clockShare.value()
	if !ok {
		return 0
	}
	return int(float64(m.baseMHz) * percent / 100)
}

// baseClock is what the maker rates the processor at, in MHz.
func baseClock() int {
	const localMachine, onlyDWORD = 0x80000002, 0x10
	var mhz, size uint32 = 0, 4
	winapi.Advapi32.NewProc("RegGetValueW").Call(localMachine, uintptr(unsafe.Pointer(winapi.UTF16(`HARDWARE\DESCRIPTION\System\CentralProcessor\0`))),
		uintptr(unsafe.Pointer(winapi.UTF16("~MHz"))), onlyDWORD, 0, uintptr(unsafe.Pointer(&mhz)), uintptr(unsafe.Pointer(&size)))
	return int(mhz)
}

func (m *cpuMeter) watchThreads(on bool) {
	switch {
	case m.query == 0 || on == (m.perThread != 0):
	case on:
		m.perThread = m.query.add(counterThreads)
	default:
		pdhRemove.Call(uintptr(m.perThread))
		m.perThread, m.items = 0, nil
	}
}

// counterItem is PDH_FMT_COUNTERVALUE_ITEM_W with a double.
type counterItem struct {
	name   *uint16
	status uint32
	value  float64
}

// threads returns the load of every logical processor in percent, never over
// 100 as in Task Manager. It is nil until two samples have been taken.
func (m *cpuMeter) threads() []int {
	if m.perThread == 0 {
		return nil
	}
	items, ok := m.readThreads()
	if !ok {
		return nil
	}
	type load struct{ group, number, percent int }
	var loads []load
	for i := range items {
		group, number, ok := threadName(winText(items[i].name))
		if !ok {
			continue // a total
		}
		if items[i].status > lastValidStatus {
			return nil
		}
		loads = append(loads, load{group, number, int(math.Round(min(100, max(0, items[i].value))))})
	}
	slices.SortFunc(loads, func(a, b load) int { return cmp.Or(a.group-b.group, a.number-b.number) })
	percent := make([]int, len(loads))
	for i, x := range loads {
		percent[i] = x.percent
	}
	return percent
}

// readThreads returns one item for each instance of the counter. Their names
// lie behind them in the same buffer.
func (m *cpuMeter) readThreads() ([]counterItem, bool) {
	const largest = 1 << 20
	for {
		size, count := uint32(len(m.items)), uint32(0)
		var first unsafe.Pointer
		if size > 0 {
			first = unsafe.Pointer(&m.items[0])
		}
		r, _, _ := pdhValueArray.Call(uintptr(m.perThread), formatDouble|formatUncapped, uintptr(unsafe.Pointer(&size)), uintptr(unsafe.Pointer(&count)), uintptr(first))
		switch {
		case r == 0 && first != nil:
			return unsafe.Slice((*counterItem)(first), count), true
		case uint32(r) != pdhMoreData || size == 0 || size > largest:
			return nil, false
		}
		m.items = make([]byte, size)
	}
}

// winText reads a string that ends with a zero.
func winText(p *uint16) string {
	n := 0
	for *(*uint16)(unsafe.Add(unsafe.Pointer(p), 2*n)) != 0 {
		n++
	}
	return syscall.UTF16ToString(unsafe.Slice(p, n))
}

// threadName takes an instance name like "0,17" apart. Totals are called
// "0,_Total" and "_Total".
func threadName(s string) (group, number int, ok bool) {
	g, n, found := strings.Cut(s, ",")
	group, err1 := strconv.Atoi(g)
	number, err2 := strconv.Atoi(n)
	return group, number, found && err1 == nil && err2 == nil
}
