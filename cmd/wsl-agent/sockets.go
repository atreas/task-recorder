//go:build linux

package main

import (
	"bytes"
	"cmp"
	"encoding/binary"
	"slices"
	"strconv"
	"syscall"
	"time"
	"unsafe"
)

// The kernel counts the bytes of every TCP connection. sock_diag(7) lists the
// connections with those counters, but only says which inode each one has, so
// the process has to be found among the open files in /proc/<pid>/fd.
//
// Going through open files is by far the most expensive thing the agent does.
// A new connection is therefore looked for once, among the processes that have
// just run or have connections already, starting with the likeliest. All other
// processes are searched only now and then, and until then its bytes wait.
const (
	fullSearchEvery = 15   // ticks
	forgetAfter     = 300  // ticks until the owner of a stranger's connection is looked for again
	worthSearching  = 2048 // bytes
	searchPause     = 1900 * time.Millisecond
)

type socket struct {
	counted uint64 // bytes that have been given to a process
	owner   int    // PID, or 0
	retry   uint32 // the tick from which its owner is looked for
	tried   bool   // the likely processes do not have it
	seen    uint32
}

type sockets struct {
	fd         int
	buf        []byte
	link       [64]byte
	byCookie   map[uint64]*socket
	lastSearch uint32    // of all processes
	lastLook   time.Time // at the likely ones
}

func newSockets() sockets {
	return sockets{fd: -1, buf: make([]byte, 128<<10), byCookie: map[uint64]*socket{}}
}

// lost is a connection with traffic whose owner is not known.
type lost struct {
	*socket
	total uint64
}

func (k *sockets) sample(s *sampler) {
	unknown := map[uint32]lost{} // by inode
	if err := k.list(s.tick, func(m []byte) { k.count(s, m, unknown) }); err != nil {
		k.close() // and try again next time
		return
	}
	for cookie, x := range k.byCookie {
		if x.seen != s.tick {
			delete(k.byCookie, cookie)
		}
	}
	k.findOwners(s, unknown)
}

func (k *sockets) findOwners(s *sampler, unknown map[uint32]lost) {
	full := s.tick-k.lastSearch >= fullSearchEvery
	fresh := false
	for _, x := range unknown {
		fresh = fresh || !x.tried
	}
	now := time.Now()
	if len(unknown) == 0 || !full && (!fresh || now.Sub(k.lastLook) < searchPause) {
		return
	}
	k.lastLook = now
	var likely, rest []*proc
	for _, p := range s.running {
		if p.active || p.ownsSockets {
			likely = append(likely, p)
		} else {
			rest = append(rest, p)
		}
	}
	slices.SortFunc(likely, func(a, b *proc) int {
		if a.ownsSockets != b.ownsSockets {
			return cmp.Compare(btoi(b.ownsSockets), btoi(a.ownsSockets))
		}
		return cmp.Compare(b.pending.CPU, a.pending.CPU)
	})
	k.search(s.root, likely, unknown)
	for _, x := range unknown {
		x.tried = true
	}
	if !full || len(unknown) == 0 {
		return
	}
	k.lastSearch = s.tick
	k.search(s.root, rest, unknown)
	for _, x := range unknown { // it belongs to another distro
		x.counted, x.retry, x.tried = x.total, s.tick+forgetAfter, false
	}
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}

// search gives the connections in unknown to the processes that have them
// open, and stops once all are found.
func (k *sockets) search(root string, procs []*proc, unknown map[uint32]lost) {
	for _, p := range procs {
		if len(unknown) == 0 {
			return
		}
		p.ownsSockets = false
		k.eachSocket(root, p.pid, func(inode uint32) {
			p.ownsSockets = true
			if x, ok := unknown[inode]; ok {
				p.pending.Net += x.total - x.counted
				x.counted, x.owner = x.total, p.pid
				delete(unknown, inode)
			}
		})
	}
}

// eachSocket calls f with the inode of every socket that a process has open.
func (k *sockets) eachSocket(root string, pid int, f func(inode uint32)) {
	dir, err := syscall.Open(root+"/"+strconv.Itoa(pid)+"/fd", syscall.O_RDONLY|syscall.O_DIRECTORY|syscall.O_CLOEXEC, 0)
	if err != nil {
		return
	}
	defer syscall.Close(dir)
	for {
		n, err := syscall.ReadDirent(dir, k.buf)
		if n <= 0 || err != nil {
			return
		}
		for b := k.buf[:n]; len(b) > direntName; {
			length := int(binary.NativeEndian.Uint16(b[direntLength:]))
			if length <= direntName || length > len(b) {
				return
			}
			if name := b[direntName:length]; name[0] != '.' {
				if inode, ok := bytes.CutPrefix(k.readLink(dir, name), []byte("socket:[")); ok {
					f(uint32(number(inode)))
				}
			}
			b = b[length:]
		}
	}
}

// Offsets in struct linux_dirent64. The name ends with a zero byte.
const (
	direntLength = 16
	direntName   = 19
)

// readLink reads a link relative to an open folder, which spares the kernel
// from walking the whole path for every open file. name ends with a zero byte.
func (k *sockets) readLink(dir int, name []byte) []byte {
	n, _, errno := syscall.Syscall6(syscall.SYS_READLINKAT, uintptr(dir), uintptr(unsafe.Pointer(&name[0])),
		uintptr(unsafe.Pointer(&k.link[0])), uintptr(len(k.link)), 0, 0)
	if errno != 0 {
		return nil
	}
	return k.link[:n]
}

// Offsets in struct inet_diag_msg, and in the struct tcp_info that follows it
// as an attribute.
const (
	diagFamily = 0
	diagSource = 8
	diagTarget = 24
	diagCookie = 44
	diagInode  = 68
	diagSize   = 72

	attrTCPInfo    = 2
	infoAcked      = 120 // bytes sent that have arrived
	infoReceived   = 128
	infoSizeNeeded = 136
)

// count takes in one connection of the list.
func (k *sockets) count(s *sampler, m []byte, unknown map[uint32]lost) {
	total, ok := transferred(m[diagSize:])
	if !ok || isLocal(m[diagFamily], m[diagSource:diagSource+16], m[diagTarget:diagTarget+16]) {
		return
	}
	cookie, inode := binary.NativeEndian.Uint64(m[diagCookie:]), binary.NativeEndian.Uint32(m[diagInode:])
	x := k.byCookie[cookie]
	if x == nil {
		x = &socket{}
		if s.tick == 1 { // what came before the agent does not count
			x.counted = total
		}
		k.byCookie[cookie] = x
	}
	x.seen = s.tick
	x.counted = min(x.counted, total)
	if x.counted == total {
		return
	}
	if p := s.procs[x.owner]; p != nil {
		p.pending.Net += total - x.counted
		x.counted = total
	} else if inode != 0 && total-x.counted >= worthSearching && s.tick >= x.retry {
		unknown[inode] = lost{x, total}
	}
}

// isLocal leaves out connections that never leave the VM.
func isLocal(family byte, source, target []byte) bool {
	if family == syscall.AF_INET {
		return target[0] == 127 || bytes.Equal(source[:4], target[:4])
	}
	mapped := []byte{0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0xff, 0xff} // an IPv4 address within IPv6
	return bytes.Equal(source, target) || bytes.HasPrefix(target, mapped) && target[len(mapped)] == 127
}

// transferred adds up both directions from the attributes of a connection.
func transferred(attrs []byte) (bytes uint64, ok bool) {
	for len(attrs) >= syscall.SizeofRtAttr {
		length, kind := int(binary.NativeEndian.Uint16(attrs)), binary.NativeEndian.Uint16(attrs[2:])
		if length < syscall.SizeofRtAttr || length > len(attrs) {
			return 0, false
		}
		if info := attrs[syscall.SizeofRtAttr:length]; kind == attrTCPInfo && len(info) >= infoSizeNeeded {
			return binary.NativeEndian.Uint64(info[infoAcked:]) + binary.NativeEndian.Uint64(info[infoReceived:]), true
		}
		attrs = attrs[min(aligned(length), len(attrs)):]
	}
	return 0, false
}

func aligned(n int) int { return (n + 3) &^ 3 }

func (k *sockets) close() {
	if k.fd >= 0 {
		syscall.Close(k.fd)
	}
	k.fd = -1
}

// list calls f with the struct inet_diag_msg of every open TCP connection.
//
// The kernel goes through its whole table of connections for each request, and
// a request in the current form covers IPv4 or IPv6 but not both. The older
// form, which is used here, returns both in one go.
func (k *sockets) list(sequence uint32, f func([]byte)) error {
	const (
		getTCPSockets = 18      // TCPDIAG_GETSOCK
		listening     = 1 << 10 // states, as bits
		timeWait      = 1 << 6
		synReceived   = 1 << 3
		allStates     = 0x7FE
		statesOffset  = 52
		requestSize   = syscall.NLMSG_HDRLEN + 60 // struct inet_diag_req
	)
	if k.fd < 0 {
		fd, err := syscall.Socket(syscall.AF_NETLINK, syscall.SOCK_DGRAM|syscall.SOCK_CLOEXEC, syscall.NETLINK_INET_DIAG)
		if err != nil {
			return err
		}
		k.fd = fd
		if err := syscall.SetsockoptTimeval(fd, syscall.SOL_SOCKET, syscall.SO_RCVTIMEO, &syscall.Timeval{Usec: 300_000}); err != nil {
			return err
		}
	}
	request := make([]byte, requestSize)
	binary.NativeEndian.PutUint32(request, requestSize)
	binary.NativeEndian.PutUint16(request[4:], getTCPSockets)
	binary.NativeEndian.PutUint16(request[6:], syscall.NLM_F_REQUEST|syscall.NLM_F_DUMP)
	binary.NativeEndian.PutUint32(request[8:], sequence)
	body := request[syscall.NLMSG_HDRLEN:]
	body[0], body[3] = syscall.AF_INET, 1<<(attrTCPInfo-1)
	binary.NativeEndian.PutUint32(body[statesOffset:], allStates&^(listening|timeWait|synReceived))
	if err := syscall.Sendto(k.fd, request, 0, &syscall.SockaddrNetlink{Family: syscall.AF_NETLINK}); err != nil {
		return err
	}
	for {
		n, _, err := syscall.Recvfrom(k.fd, k.buf, 0)
		if err != nil {
			return err
		}
		for b := k.buf[:n]; len(b) >= syscall.NLMSG_HDRLEN; {
			length, kind := int(binary.NativeEndian.Uint32(b)), binary.NativeEndian.Uint16(b[4:])
			if length < syscall.NLMSG_HDRLEN || length > len(b) || kind == syscall.NLMSG_DONE {
				return nil
			}
			if kind == syscall.NLMSG_ERROR {
				return syscall.EIO
			}
			if m := b[syscall.NLMSG_HDRLEN:length]; len(m) >= diagSize && binary.NativeEndian.Uint32(b[8:]) == sequence {
				f(m)
			}
			b = b[min(aligned(length), len(b)):]
		}
	}
}
