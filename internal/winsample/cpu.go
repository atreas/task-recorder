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
	pdhCollect    = pdh.NewProc("PdhCollectQueryData")
	pdhValue      = pdh.NewProc("PdhGetFormattedCounterValue")
	pdhValueArray = pdh.NewProc("PdhGetFormattedCounterArrayW")
)

const (
	counterUtility  = `\Processor Information(*)\% Processor Utility` // of each thread and in total
	counterClock    = `\Processor Information(_Total)\% Processor Performance`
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
// that is slowed down for less. Windows does not offer that figure for
// processes, so the one for the whole machine is turned into a factor for them.
type cpuMeter struct {
	query               query
	utility, clockShare counter
	items               []byte // what utility says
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

// sample returns the CPU time used since the last call in adjusted µs, and the
// load of each thread in percent, or nil if that is not known.
func (m *cpuMeter) sample() (used uint64, threads []int) {
	var idle, kernel, user uint64 // 100 ns; kernel includes idle
	systemTimes.Call(uintptr(unsafe.Pointer(&idle)), uintptr(unsafe.Pointer(&kernel)), uintptr(unsafe.Pointer(&user)))
	utility := 0.0
	if m.query != 0 {
		if r, _, _ := pdhCollect.Call(uintptr(m.query)); r == 0 {
			utility, threads = m.loads()
		}
	}
	all, busy := (kernel+user)/hundredNs, (kernel+user-idle)/hundredNs
	sinceAll, sinceBusy := all-min(all, m.lastAll), busy-min(busy, m.lastBusy)
	if m.lastAll != 0 && sinceAll > 0 {
		m.factor = factor(utility/100, float64(sinceBusy)/float64(sinceAll), m.factor)
	}
	m.lastAll, m.lastBusy = all, busy
	return m.adjust(sinceBusy), threads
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

// atMost keeps CPU time within what the machine can do in ms. Busy time and the
// length of a sample come from two clocks that can be 16 ms apart, so a busy PC
// would otherwise reach 101 %.
func atMost(us uint64, ms int64, threads int) uint64 {
	return min(us, uint64(ms)*1000*uint64(threads))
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

// counterItem is PDH_FMT_COUNTERVALUE_ITEM_W with a double.
type counterItem struct {
	name   *uint16
	status uint32
	value  float64
}

// loads returns the load of the whole machine in percent, which can be over
// 100, and of each thread, which never is, as in Task Manager. They are 0 and
// nil until the counter has been collected twice.
func (m *cpuMeter) loads() (all float64, threads []int) {
	type load struct{ group, number, percent int }
	var loads []load
	for _, x := range m.readUtility() {
		if x.status > lastValidStatus {
			return 0, nil
		}
		name := winText(x.name)
		if group, number, ok := threadName(name); ok {
			loads = append(loads, load{group, number, int(math.Round(min(100, max(0, x.value))))})
		} else if name == wholeMachine {
			all = x.value
		}
	}
	slices.SortFunc(loads, func(a, b load) int { return cmp.Or(a.group-b.group, a.number-b.number) })
	for _, x := range loads {
		threads = append(threads, x.percent)
	}
	return all, threads
}

// readUtility returns one item for each instance of the counter, or nil. Their
// names lie behind them in the same buffer.
func (m *cpuMeter) readUtility() []counterItem {
	const largest = 1 << 20
	for {
		size, count := uint32(len(m.items)), uint32(0)
		var first unsafe.Pointer
		if size > 0 {
			first = unsafe.Pointer(&m.items[0])
		}
		r, _, _ := pdhValueArray.Call(uintptr(m.utility), formatDouble|formatUncapped, uintptr(unsafe.Pointer(&size)), uintptr(unsafe.Pointer(&count)), uintptr(first))
		switch {
		case r == 0 && first != nil:
			return unsafe.Slice((*counterItem)(first), count)
		case uint32(r) != pdhMoreData || size == 0 || size > largest:
			return nil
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

// wholeMachine is the instance of a counter that is about everything.
const wholeMachine = "_Total"

// threadName takes an instance name like "0,17" apart. "0,_Total" is not the
// name of a thread, and neither is wholeMachine.
func threadName(s string) (group, number int, ok bool) {
	g, n, found := strings.Cut(s, ",")
	group, err1 := strconv.Atoi(g)
	number, err2 := strconv.Atoi(n)
	return group, number, found && err1 == nil && err2 == nil
}
