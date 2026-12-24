//go:build windows

package tray

import (
	"runtime"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"github.com/atreas/task-recorder/internal/winapi"
)

var (
	notifyIcon     = winapi.Shell32.NewProc("Shell_NotifyIconW")
	postMessage    = winapi.User32.NewProc("PostMessageW")
	defaultHandler = winapi.User32.NewProc("DefWindowProcW")
	destroyIcon    = winapi.User32.NewProc("DestroyIcon")
	createIcon     = winapi.User32.NewProc("CreateIconFromResourceEx")
)

// Actions is what the icon can ask for. They run on goroutines of their own,
// except End, which Windows waits for before it signs the person out.
type Actions struct {
	Open       func() // the icon was clicked
	StartsOn   func() bool
	SetStartup func(on bool)
	End        func() // the person signs out or shuts down
}

// Tray is one icon. Everything that Windows ties to a thread happens in Run;
// the other methods can be called from anywhere and only leave a message.
type Tray struct {
	actions Actions
	name    string
	window  uintptr
	size    int
	ready   chan struct{}

	icon  uintptr
	shown [len(Levels{})]int
	hover time.Time // when the pointer last moved over the icon

	mu       sync.Mutex // guards what follows
	levels   Levels
	tip      string
	warnings []warning // to be shown, one for each msgWarn
}

type warning struct{ title, text string }

// New prepares an icon with a name, which also is its first tooltip.
func New(name string, a Actions) *Tray {
	return &Tray{actions: a, name: name, tip: name, ready: make(chan struct{})}
}

// Show changes the bars, and the tooltip that appears on hovering.
func (t *Tray) Show(l Levels, tip string) {
	t.mu.Lock()
	t.levels, t.tip = l, tip
	t.mu.Unlock()
	t.post(msgShow)
}

// Warn shows a notification.
func (t *Tray) Warn(title, text string) {
	t.mu.Lock()
	t.warnings = append(t.warnings, warning{title, text})
	t.mu.Unlock()
	t.post(msgWarn)
}

// nextWarning returns the oldest warning that was not shown yet.
func (t *Tray) nextWarning() (w warning, ok bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if len(t.warnings) == 0 {
		return warning{}, false
	}
	w, t.warnings = t.warnings[0], t.warnings[1:]
	return w, true
}

// Quit removes the icon and ends Run.
func (t *Tray) Quit() { t.post(msgQuit) }

func (t *Tray) post(message uintptr) {
	<-t.ready
	postMessage.Call(t.window, message, 0, 0)
}

// Messages. The first ones are our own.
const (
	msgPointer = 0x8001 + iota
	msgQuit
	msgShow
	msgWarn

	msgClose       = 0x0010
	msgEndSession  = 0x0016
	msgMouseMove   = 0x0200
	msgLeftUp      = 0x0202
	msgRightUp     = 0x0205
	msgWarnClicked = 0x0405
)

// notifyData is NOTIFYICONDATAW.
type notifyData struct {
	size        uint32
	window      uintptr
	id, flags   uint32
	message     uint32
	icon        uintptr
	tip         [128]uint16
	state, mask uint32
	info        [256]uint16
	version     uint32
	title       [64]uint16
	infoFlags   uint32
	guid        [16]byte
	balloonIcon uintptr
}

const (
	actionAdd = iota
	actionModify
	actionDelete

	hasMessage = 1
	hasIcon    = 2
	hasTip     = 4
	hasInfo    = 16
)

func (t *Tray) notify(action uintptr, flags uint32) {
	d := &notifyData{flags: flags}
	t.mu.Lock()
	winapi.CopyUTF16(d.tip[:], t.tip)
	t.mu.Unlock()
	t.send(action, d)
}

func (t *Tray) showWarning(w warning) {
	const warningSign = 2
	d := &notifyData{flags: hasInfo, infoFlags: warningSign}
	winapi.CopyUTF16(d.title[:], w.title)
	winapi.CopyUTF16(d.info[:], w.text)
	t.send(actionModify, d)
}

func (t *Tray) send(action uintptr, d *notifyData) {
	d.size, d.window, d.id, d.message, d.icon = uint32(unsafe.Sizeof(*d)), t.window, 1, msgPointer, t.icon
	notifyIcon.Call(action, uintptr(unsafe.Pointer(d)))
}

func (t *Tray) add() { t.notify(actionAdd, hasMessage|hasIcon|hasTip) }

// refresh brings the icon up to date. Every change makes Explorer redraw the
// taskbar, so it only happens if a bar moved by a pixel, and the tooltip is
// only changed while someone may be looking at it.
func (t *Tray) refresh() {
	const looking = 15 * time.Second
	t.mu.Lock()
	heights := t.levels.heights(t.size)
	t.mu.Unlock()
	var flags uint32
	var old uintptr
	if heights != t.shown {
		old, t.icon, t.shown = t.icon, t.makeIcon(heights), heights
		flags |= hasIcon
	}
	if time.Since(t.hover) < looking {
		flags |= hasTip
	}
	if flags != 0 {
		t.notify(actionModify, flags)
	}
	if old != 0 {
		destroyIcon.Call(old)
	}
}

func (t *Tray) makeIcon(heights [len(Levels{})]int) uintptr {
	const isIcon, version = 1, 0x30000
	b := iconResource(draw(t.size, heights))
	h, _, _ := createIcon.Call(uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)), isIcon, version, uintptr(t.size), uintptr(t.size), 0)
	return h
}

func (t *Tray) pointer(event uintptr) {
	switch event {
	case msgMouseMove:
		stale := time.Since(t.hover) > time.Second
		t.hover = time.Now()
		if stale { // in time for the tooltip, which waits a moment
			t.notify(actionModify, hasTip)
		}
	case msgLeftUp, msgWarnClicked:
		go t.actions.Open()
	case msgRightUp:
		t.menu()
	}
}

// Run shows the icon and returns after Quit.
func (t *Tray) Run() {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	const smallIconWidth = 49
	winapi.User32.NewProc("SetProcessDpiAwarenessContext").Call(^uintptr(3)) // per monitor, for a sharp icon
	n, _, _ := winapi.User32.NewProc("GetSystemMetrics").Call(smallIconWidth)
	t.size = max(16, min(64, int(n)))
	t.icon = t.makeIcon(t.shown)
	t.window = t.makeWindow()
	t.add()
	close(t.ready)

	var message [12]uint64 // an MSG
	get, dispatch := winapi.User32.NewProc("GetMessageW"), winapi.User32.NewProc("DispatchMessageW")
	for {
		r, _, _ := get.Call(uintptr(unsafe.Pointer(&message)), 0, 0, 0)
		if int32(r) <= 0 {
			return
		}
		dispatch.Call(uintptr(unsafe.Pointer(&message)))
	}
}

// makeWindow makes the invisible window that receives the messages.
func (t *Tray) makeWindow() uintptr {
	explorerRestarted, _, _ := winapi.User32.NewProc("RegisterWindowMessageW").Call(uintptr(unsafe.Pointer(winapi.UTF16("TaskbarCreated"))))
	handler := syscall.NewCallback(func(window, message, w, l uintptr) uintptr {
		switch message {
		case msgPointer:
			t.pointer(l & 0xffff)
		case msgShow:
			t.refresh()
		case msgWarn:
			if w, ok := t.nextWarning(); ok {
				t.showWarning(w)
			}
		case msgQuit, msgClose:
			t.notify(actionDelete, 0)
			winapi.User32.NewProc("PostQuitMessage").Call(0)
		case msgEndSession:
			if w != 0 {
				t.actions.End()
			}
		case explorerRestarted:
			t.add()
		default:
			r, _, _ := defaultHandler.Call(window, message, w, l)
			return r
		}
		return 0
	})
	class := winapi.UTF16("TaskRecorderTray")
	c := struct { // WNDCLASSEXW
		size, style                      uint32
		handler                          uintptr
		classExtra, windowExtra          int32
		instance, icon, cursor, backdrop uintptr
		menu, name                       *uint16
		small                            uintptr
	}{handler: handler, name: class}
	c.size = uint32(unsafe.Sizeof(c))
	winapi.User32.NewProc("RegisterClassExW").Call(uintptr(unsafe.Pointer(&c)))
	h, _, _ := winapi.User32.NewProc("CreateWindowExW").Call(0, uintptr(unsafe.Pointer(class)), uintptr(unsafe.Pointer(class)), 0, 0, 0, 0, 0, 0, 0, 0, 0)
	return h
}

func (t *Tray) menu() {
	const (
		choseOpen = 1 + iota
		choseStartup
		choseQuit

		checked   = 0x0008
		separator = 0x0800

		returnChoice = 0x0100
		bottomAlign  = 0x0020
	)
	menu, _, _ := winapi.User32.NewProc("CreatePopupMenu").Call()
	defer winapi.User32.NewProc("DestroyMenu").Call(menu)
	add := func(id, flags uintptr, text string) {
		winapi.User32.NewProc("AppendMenuW").Call(menu, flags, id, uintptr(unsafe.Pointer(winapi.UTF16(text))))
	}
	starts := t.actions.StartsOn()
	var mark uintptr
	if starts {
		mark = checked
	}
	add(choseOpen, 0, "Open "+t.name)
	add(choseStartup, mark, "Start when I sign in")
	add(0, separator, "")
	add(choseQuit, 0, "Quit and stop recording")
	var at [2]int32
	winapi.User32.NewProc("GetCursorPos").Call(uintptr(unsafe.Pointer(&at)))
	winapi.User32.NewProc("SetForegroundWindow").Call(t.window) // or the menu stays open
	choice, _, _ := winapi.User32.NewProc("TrackPopupMenu").Call(menu, returnChoice|bottomAlign, uintptr(at[0]), uintptr(at[1]), 0, t.window, 0)
	switch choice {
	case choseOpen:
		go t.actions.Open()
	case choseStartup:
		go t.actions.SetStartup(!starts)
	case choseQuit:
		go t.Quit()
	}
}
