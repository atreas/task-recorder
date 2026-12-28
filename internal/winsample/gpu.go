//go:build windows

package winsample

import (
	"cmp"
	"encoding/binary"
	"slices"
	"syscall"
	"unsafe"

	"github.com/atreas/task-recorder/internal/history"
	"github.com/atreas/task-recorder/internal/process"
	"github.com/atreas/task-recorder/internal/winapi"
)

const (
	counterGPUTime   = `\GPU Engine(*)\Running Time` // of each engine for each process, in 100 ns
	counterGPUMemory = `\GPU Adapter Memory(*)\Dedicated Usage`
)

// GPU is one graphics card and what it did in the last sample.
type GPU struct {
	Name      string `json:"name"`
	Busy      int    `json:"busy"`      // 1/100 %, of the busiest engine
	Memory    int64  `json:"memory"`    // MB of its own memory that are in use
	Installed int64  `json:"installed"` // MB, or 0 if that is not known
}

// gpuMeter measures the GPU as Task Manager does. A GPU has engines that work
// side by side: for 3D, for copying, for decoding video. A process uses as much
// of the GPU as of the engine that it uses most, and the GPU is as busy as its
// busiest engine.
type gpuMeter struct {
	query      query
	time       counter
	items      []byte
	started    bool
	cards      map[luid]*card
	engines    map[engineID]uint64   // how long each has worked in this sample
	last, next map[engineUser]uint64 // how long an engine has ever worked for a process

	memoryQuery query // is only asked while somebody looks
	memory      counter
	memoryItems []byte
}

// luid is what Windows calls a card until the next start.
type luid uint64

type card struct {
	GPU
	software bool // the processor does the drawing, and Windows calls that a GPU
}

type engineID struct {
	card luid
	part uint32 // several cards can be linked to one
	node uint32
}

type engineUser struct {
	engineID
	pid uint32 // 0 for each program in a virtual machine, such as that of WSL
}

func newGPUMeter() gpuMeter {
	m := gpuMeter{query: openQuery(), memoryQuery: openQuery(), cards: map[luid]*card{}, engines: map[engineID]uint64{},
		last: map[engineUser]uint64{}, next: map[engineUser]uint64{}}
	if m.query != 0 {
		m.time = m.query.add(counterGPUTime)
	}
	if m.memoryQuery != 0 {
		m.memory = m.memoryQuery.add(counterGPUMemory)
	}
	return m
}

// sample adds to procs what each of them used of the GPU in the last ms. It
// returns the load of the GPU, and how many µs of that virtual machines used.
func (m *gpuMeter) sample(ms int64, procs map[uint32]*process.Proc) (load history.GPULoad, guests uint64) {
	items := m.time.raw(m.query, &m.items)
	if items == nil {
		return load, 0
	}
	clear(m.next)
	for i := range items {
		x := &items[i]
		if x.value == 0 || x.status > lastValidStatus { // most have never used the engine
			continue
		}
		if user, ok := engineOf(x.name); ok && !m.card(user.card).software {
			m.next[user] += x.value // all programs in virtual machines have the same name
		}
	}
	return m.addUp(uint64(ms)*1000, procs)
}

// addUp compares the times in next with those of the sample before. The rest is
// in µs, like length.
func (m *gpuMeter) addUp(length uint64, procs map[uint32]*process.Proc) (load history.GPULoad, guests uint64) {
	clear(m.engines)
	for user, now := range m.next {
		used := uint64(0)
		if m.started { // what came before the recorder does not count
			// The sum of the guests falls when one of them ends.
			used = min((now-min(now, m.last[user]))/hundredNs, length)
		}
		m.engines[user.engineID] += used
		if user.pid == 0 {
			guests = max(guests, used)
		} else if p := procs[user.pid]; p != nil && used > p.Now.GPU {
			p.PendGPU += used - p.Now.GPU
			p.Now.GPU = used
		}
	}
	m.last, m.next = m.next, m.last

	for _, c := range m.cards {
		c.Busy = 0
	}
	for id, used := range m.engines {
		used = min(used, length)
		load.Used = max(load.Used, used)
		c := m.card(id.card)
		c.Busy = max(c.Busy, int(used*10_000/max(1, length)))
	}
	load.Known = m.started && len(m.engines) > 0
	m.started = true
	return load, guests
}

func (m *gpuMeter) card(id luid) *card {
	c := m.cards[id]
	if c == nil {
		c = findCard(id)
		m.cards[id] = c
	}
	return c
}

// list describes the cards as of the last sample.
func (m *gpuMeter) list() []GPU {
	const mb = 1 << 20
	present := map[luid]bool{}
	for id := range m.engines {
		present[id.card] = true
	}
	list := []GPU{}
	if len(present) == 0 {
		return list
	}
	used := map[luid]uint64{}
	for _, x := range m.memory.raw(m.memoryQuery, &m.memoryItems) {
		name := instanceName{x.name}
		if id, ok := name.luid(); ok {
			used[id] += x.value
		}
	}
	for id := range present {
		c := *m.card(id)
		c.Memory = int64(used[id] / mb)
		list = append(list, c.GPU)
	}
	slices.SortFunc(list, func(a, b GPU) int {
		return cmp.Or(cmp.Compare(b.Installed, a.Installed), cmp.Compare(a.Name, b.Name))
	})
	return list
}

// ---- where the numbers come from

// rawItem is PDH_RAW_COUNTER_ITEM_W.
type rawItem struct {
	name   *uint16
	status uint32
	_      [3]uint32 // the time
	value  uint64
	_      uint64
	_      uint32
}

// raw collects a query and returns all instances of a counter in it, or nil.
func (c counter) raw(q query, buf *[]byte) []rawItem {
	if c == 0 {
		return nil
	}
	if r, _, _ := pdhCollect.Call(uintptr(q)); r != 0 {
		return nil
	}
	return readItems[rawItem](buf, func(size, count *uint32, first unsafe.Pointer) uintptr {
		r, _, _ := pdhRawArray.Call(uintptr(c), uintptr(unsafe.Pointer(size)), uintptr(unsafe.Pointer(count)), uintptr(first))
		return r
	})
}

// instanceName reads the name of an instance from left to right. There are
// hundreds of them in every sample, so it makes no strings.
type instanceName struct{ at *uint16 }

// skip steps over a text, if the name goes on with it.
func (n *instanceName) skip(text string) bool {
	p := n.at
	for i := range len(text) {
		if *p != uint16(text[i]) { // at the latest at the end of the name, which is a zero
			return false
		}
		p = (*uint16)(unsafe.Add(unsafe.Pointer(p), 2))
	}
	n.at = p
	return true
}

func (n *instanceName) number(base uint64) (v uint64) {
	for {
		c := uint64(*n.at)
		digit := base
		switch {
		case c >= '0' && c <= '9':
			digit = c - '0'
		case c|0x20 >= 'a' && c|0x20 <= 'f':
			digit = c | 0x20 - 'a' + 10
		}
		if digit >= base {
			return v
		}
		v = v*base + digit
		n.at = (*uint16)(unsafe.Add(unsafe.Pointer(n.at), 2))
	}
}

func (n *instanceName) luid() (id luid, ok bool) {
	if !n.skip("luid_0x") {
		return 0, false
	}
	high := n.number(16)
	if !n.skip("_0x") {
		return 0, false
	}
	return luid(high<<32 | n.number(16)), true
}

// engineOf takes a name apart that looks like
// "pid_1234_luid_0x00000000_0x0000FFEB_phys_0_eng_4_engtype_Copy".
func engineOf(name *uint16) (u engineUser, ok bool) {
	n := instanceName{name}
	if !n.skip("pid_") {
		return u, false
	}
	u.pid = uint32(n.number(10))
	if !n.skip("_") {
		return u, false
	}
	if u.card, ok = n.luid(); !ok || !n.skip("_phys_") {
		return u, false
	}
	u.part = uint32(n.number(10))
	if !n.skip("_eng_") {
		return u, false
	}
	u.node = uint32(n.number(10))
	return u, true
}

// findCard looks a card up in the list that DirectX keeps in the registry.
// There are also entries for cards, and for drivers, that are not there any
// more.
func findCard(id luid) *card {
	const (
		path      = `SOFTWARE\Microsoft\DirectX`
		microsoft = 0x1414 // the maker of the GPU that is none
		mb        = 1 << 20
	)
	unnamed := &card{GPU: GPU{Name: "GPU"}}
	var all syscall.Handle
	if syscall.RegOpenKeyEx(syscall.HKEY_LOCAL_MACHINE, winapi.UTF16(path), 0, syscall.KEY_READ, &all) != nil {
		return unnamed
	}
	defer syscall.RegCloseKey(all)
	for i := uint32(0); ; i++ {
		var name [64]uint16
		length := uint32(len(name))
		if syscall.RegEnumKeyEx(all, i, &name[0], &length, nil, nil, nil, nil) != nil {
			return unnamed
		}
		var entry syscall.Handle
		if syscall.RegOpenKeyEx(all, &name[0], 0, syscall.KEY_READ, &entry) != nil {
			continue
		}
		found := luid(numberIn(entry, "AdapterLuid"))
		c := &card{software: numberIn(entry, "VendorId") == microsoft}
		c.Name, c.Installed = textIn(entry, "Description"), int64(numberIn(entry, "DedicatedVideoMemory")/mb)
		syscall.RegCloseKey(entry)
		if found == id {
			c.Name = cmp.Or(c.Name, unnamed.Name)
			return c
		}
	}
}

// valueIn reads a value of a registry key, or nothing if it does not fit.
func valueIn(key syscall.Handle, name string, b []byte) []byte {
	size := uint32(len(b))
	if syscall.RegQueryValueEx(key, winapi.UTF16(name), nil, nil, &b[0], &size) != nil {
		return nil
	}
	return b[:size]
}

// numberIn reads a number of 4 or 8 bytes.
func numberIn(key syscall.Handle, name string) uint64 {
	var b [8]byte
	valueIn(key, name, b[:])
	return binary.LittleEndian.Uint64(b[:])
}

func textIn(key syscall.Handle, name string) string {
	var b [512]byte
	text := winapi.FromUTF16(valueIn(key, name, b[:]))
	for len(text) > 0 && text[len(text)-1] == 0 {
		text = text[:len(text)-1]
	}
	return text
}
