//go:build windows

package winsample

import (
	"bytes"
	"fmt"
	"strings"
	"syscall"
	"unsafe"

	"github.com/atreas/task-recorder/internal/gitrepo"
	"github.com/atreas/task-recorder/internal/process"
	"github.com/atreas/task-recorder/internal/redact"
	"github.com/atreas/task-recorder/internal/session"
	"github.com/atreas/task-recorder/internal/winapi"
)

var (
	queryProcess  = ntdll.NewProc("NtQueryInformationProcess")
	readMemory    = winapi.Kernel32.NewProc("ReadProcessMemory")
	queryDevice   = winapi.Kernel32.NewProc("QueryDosDeviceW")
	driveType     = winapi.Kernel32.NewProc("GetDriveTypeW")
	versionDLL    = syscall.NewLazyDLL("version.dll")
	versionSize   = versionDLL.NewProc("GetFileVersionInfoSizeW")
	versionInfo   = versionDLL.NewProc("GetFileVersionInfoW")
	versionLookup = versionDLL.NewProc("VerQueryValueW")
)

// details finds out about a process what never changes, once.
type details struct {
	volumes      map[string]string // \Device\HarddiskVolume3 -> C:
	descriptions map[string]string // by program file
	repos        *gitrepo.Finder
}

func newDetails() details {
	return details{volumes: map[string]string{}, descriptions: map[string]string{}, repos: gitrepo.NewFinder(onLocalDrive)}
}

// findVolumes notes which device is behind each drive letter.
func (d *details) findVolumes() {
	clear(d.volumes)
	for drive, device := range drives {
		d.volumes[device] = drive
	}
}

// drives yields the drive letters in use, such as "C:", and the device behind
// each. It does not touch the devices themselves.
func drives(yield func(drive, device string) bool) {
	buf := make([]uint16, 512)
	for letter := 'A'; letter <= 'Z'; letter++ {
		drive := string(letter) + ":"
		n, _, _ := queryDevice.Call(uintptr(unsafe.Pointer(winapi.UTF16(drive))), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
		if n > 0 && !yield(drive, syscall.UTF16ToString(buf)) {
			return
		}
	}
}

// localVolume is how the names of devices start that are on a disk of this PC.
const localVolume = `\Device\HarddiskVolume`

// onLocalDrive says whether a file can be opened without waiting for the
// network.
func onLocalDrive(path string) bool {
	const remote = 4
	if len(path) < 3 || path[1] != ':' {
		return false
	}
	kind, _, _ := driveType.Call(uintptr(unsafe.Pointer(winapi.UTF16(path[:2] + `\`))))
	return kind != remote
}

// systemPID is the process that stands for the Windows kernel.
const systemPID = 4

func (d *details) read(p *process.Proc) {
	if p.PID == systemPID {
		p.Name = "System"
	}
	p.Exe = d.path(p.PID)
	if p.PID > systemPID {
		const longestFolder = 200
		b := readBlock(p.PID)
		p.Session = session.ID(b.session)
		if p.Session == "" && p.IsClaude() {
			p.Session = session.FromCommand(b.command)
		}
		p.Cmd = redact.Command(b.command)
		p.Cwd = redact.Clip(strings.TrimRight(b.folder, `\`), longestFolder)
		if process.IsDevRuntime(p.Name) {
			p.GitRoot = d.repos.Root(p.Cwd)
		}
	}
	if p.Cmd == "" {
		p.Cmd = p.Exe
	}
	p.Program = d.description(p.Exe)
}

// path returns the program file of a process. This way works for protected
// processes too.
func (d *details) path(pid uint32) string {
	buf := make([]uint16, 1024)
	query := struct {
		pid         uint64
		length, max uint16
		path        *uint16
	}{pid: uint64(pid), max: uint16(2 * len(buf)), path: &buf[0]}
	if r, _, _ := querySystem.Call(systemProcessPath, uintptr(unsafe.Pointer(&query)), unsafe.Sizeof(query), 0); r != 0 {
		return ""
	}
	path := syscall.UTF16ToString(buf)
	if drive := d.withDrive(path); drive != "" {
		return drive
	}
	if strings.HasPrefix(path, localVolume) { // on a drive that is new
		d.findVolumes()
		if drive := d.withDrive(path); drive != "" {
			return drive
		}
	}
	return path
}

// withDrive replaces the device in a path by its drive letter, if it has one.
func (d *details) withDrive(path string) string {
	for device, drive := range d.volumes {
		if rest, ok := strings.CutPrefix(path, device+`\`); ok {
			return drive + `\` + rest
		}
	}
	return ""
}

// description returns what a program calls itself in its version resource.
func (d *details) description(exe string) string {
	const longest, most = 60, 2000
	text, known := d.descriptions[exe]
	if known {
		return text
	}
	if onLocalDrive(exe) {
		text = redact.Clip(fileDescription(exe), longest)
	}
	if len(d.descriptions) >= most {
		clear(d.descriptions)
	}
	d.descriptions[exe] = text
	return text
}

func fileDescription(exe string) string {
	path := winapi.UTF16(exe)
	size, _, _ := versionSize.Call(uintptr(unsafe.Pointer(path)), 0)
	if size == 0 || size > 1<<20 {
		return ""
	}
	info := make([]byte, size)
	if r, _, _ := versionInfo.Call(uintptr(unsafe.Pointer(path)), 0, size, uintptr(unsafe.Pointer(&info[0]))); r == 0 {
		return ""
	}
	lookup := func(name string) (value unsafe.Pointer, length uint32) {
		versionLookup.Call(uintptr(unsafe.Pointer(&info[0])), uintptr(unsafe.Pointer(winapi.UTF16(name))), uintptr(unsafe.Pointer(&value)), uintptr(unsafe.Pointer(&length)))
		return value, length
	}
	language, length := lookup(`\VarFileInfo\Translation`)
	if length < 4 {
		return ""
	}
	text, length := lookup(fmt.Sprintf(`\StringFileInfo\%04x%04x\FileDescription`, at[uint16](language, 0), at[uint16](language, 2)))
	if length < 2 || length > 200 {
		return ""
	}
	return syscall.UTF16ToString(unsafe.Slice((*uint16)(text), length))
}

// block is what is used of a process environment block.
type block struct{ command, folder, session string }

// Offsets in the process environment block (PEB) and the parameters it points
// to. Windows has not changed them since 64-bit Windows exists.
const (
	pebParameters      = 0x20
	paramFolder        = 0x38
	paramCommand       = 0x70
	paramEnvironment   = 0x80
	paramEnvironmentSz = 0x3F0
	paramSize          = 0x400

	largestEnvironment = 512 << 10
	largestCommand     = 8000 // bytes
)

// memory reads from another process.
type memory syscall.Handle

func (m memory) read(address uintptr, b []byte) bool {
	if address == 0 || len(b) == 0 {
		return false
	}
	r, _, _ := readMemory.Call(uintptr(m), address, uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)), 0)
	return r != 0
}

// readBlock reads the command line, folder and Claude Code session of a
// process that this person may look into; for others it returns nothing. The
// session is the only thing it takes from the environment.
func readBlock(pid uint32) (b block) {
	const queryLimited, vmRead = 0x1000, 0x10
	h, err := syscall.OpenProcess(queryLimited|vmRead, false, pid)
	if err != nil {
		return b
	}
	defer winapi.CloseHandle(h)
	var basic struct {
		exit, peb, affinity, priority, pid, parent uintptr
	}
	if r, _, _ := queryProcess.Call(uintptr(h), 0, uintptr(unsafe.Pointer(&basic)), unsafe.Sizeof(basic), 0); r != 0 || basic.peb == 0 {
		return b
	}
	m := memory(h)
	var address [8]byte
	params := make([]byte, paramSize)
	word := func(b []byte) uintptr { return *(*uintptr)(unsafe.Pointer(&b[0])) }
	if !m.read(basic.peb+pebParameters, address[:]) || !m.read(word(address[:]), params) {
		return b
	}
	text := func(offset, most int) string { // a UNICODE_STRING
		s := make([]byte, min(int(*(*uint16)(unsafe.Pointer(&params[offset]))), most)&^1)
		if !m.read(word(params[offset+8:]), s) {
			return ""
		}
		return winapi.FromUTF16(s)
	}
	b.folder, b.command = text(paramFolder, 1024), text(paramCommand, largestCommand)
	if size := word(params[paramEnvironmentSz:]); size > 0 && size < largestEnvironment {
		env := make([]byte, size)
		if m.read(word(params[paramEnvironment:]), env) {
			b.session = findSession(env)
		}
	}
	return b
}

var sessionVariable = wide(session.EnvVar + "=")

func wide(s string) (b []byte) {
	for _, c := range []byte(s) {
		b = append(b, c, 0)
	}
	return b
}

func findSession(env []byte) string {
	const longest = 2 * 64
	i := bytes.Index(env, sessionVariable)
	if i < 0 {
		return ""
	}
	value := env[i+len(sessionVariable):]
	id, _, _ := strings.Cut(winapi.FromUTF16(value[:min(len(value), longest)]), "\x00")
	return id
}
