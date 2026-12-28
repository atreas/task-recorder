//go:build windows

package demo

import (
	"fmt"
	"path"
	"strings"
	"time"

	"github.com/atreas/task-recorder/internal/agentproto"
	"github.com/atreas/task-recorder/internal/history"
	"github.com/atreas/task-recorder/internal/process"
)

// program is one made-up process.
type program struct {
	pid, ppid uint32
	name      string // of the file, or comm on Linux
	text      string // what it calls itself; Windows only
	exe, cmd  string
	folder    string
	repo      string
	session   string
	container string
	vm        bool

	from, to time.Duration // relative to the end of the made-up past; 0 is always
	use      func(t time.Duration) load
	stopped  bool
}

// born is when the program started, relative to the end of the made-up past.
func (p *program) born() time.Duration {
	if p.from != 0 {
		return p.from
	}
	return -past - time.Duration(p.pid)*time.Second
}

func (p *program) start(now time.Time) *process.Proc {
	x := &process.Proc{Source: history.Windows, StartKey: uint64(p.pid), WinSession: 1, Session: p.session, GitRoot: p.repo}
	x.Def = history.Def{PID: p.pid, PPID: p.ppid, Start: now.Add(p.born()).UnixMilli(), Name: p.name, Program: p.text, Cmd: p.command(), Cwd: p.folder, Exe: p.exe}
	return x
}

// introduce describes a program like the agent does. now is the end of the
// made-up past, counted from when WSL started.
func (p *program) introduce(now time.Duration) *agentproto.Process {
	return &agentproto.Process{PID: int(p.pid), PPID: int(p.ppid), Start: uint64((now + p.born()) / agentproto.ClockTick), Name: p.name,
		Cwd: p.folder, GitRoot: p.repo, Exe: p.exe, Session: p.session, Container: p.container, Cmd: p.command()}
}

func (p *program) command() string {
	if p.cmd != "" {
		return p.cmd
	}
	return p.exe
}

// ---- how much programs use

func steady(l load) func(time.Duration) load { return func(time.Duration) load { return l } }

// every repeats a burst of a length: once per period, starting at an offset.
func every(period, offset, length time.Duration, idle, busy load) func(time.Duration) load {
	return func(t time.Duration) load {
		if ((t-offset)%period+period)%period < length {
			return busy
		}
		return idle
	}
}

// at is busy once.
func at(from, to time.Duration, idle, busy load) func(time.Duration) load {
	return func(t time.Duration) load {
		if t >= from && t < to {
			return busy
		}
		return idle
	}
}

// ---- Windows

func windowsPrograms() []*program {
	const (
		apps  = `C:\Program Files\`
		local = `C:\Users\demo\AppData\Local\Programs\`
	)
	list := []*program{
		{pid: 612, name: "explorer.exe", exe: `C:\Windows\explorer.exe`, use: steady(load{.03, 190, 0, 0, .012})},
		// A scan starts in the middle of the video call.
		{pid: 2204, name: "MsMpEng.exe", exe: `C:\ProgramData\Microsoft\Windows Defender\Platform\MsMpEng.exe`,
			use: at(-160*time.Minute, -147*time.Minute, load{.05, 280, .1, 0, 0}, load{6, 420, 60, 0, 0})},
		{pid: 3020, name: "vmmem", vm: true, use: steady(load{})},
		{pid: 4100, ppid: 612, name: "Code.exe", exe: local + `Microsoft VS Code\Code.exe`, use: steady(load{.35, 640, .3, .1, .02})},
		{pid: 7010, ppid: 612, name: "PhotoStudio.exe", text: "Photo Studio", exe: apps + `Photo Studio\PhotoStudio.exe`,
			use: every(3*time.Hour+50*time.Minute, 6*time.Minute, 9*time.Minute, load{.08, 1900, 0, 0, 0}, load{5.2, 3600, 45, 0, .7})},
		{pid: 7300, ppid: 612, name: "Mail.exe", text: "Mail", exe: apps + `Mail\Mail.exe`, use: steady(load{.02, 310, 0, .05, 0})},
		{pid: 7420, ppid: 612, name: "Music.exe", text: "Music", exe: apps + `Music\Music.exe`, use: steady(load{.06, 260, 0, .3, 0})},
		{pid: 7550, ppid: 612, name: "VideoCall.exe", text: "Video Call", exe: apps + `Video Call\VideoCall.exe`,
			use: every(5*time.Hour, 2*time.Hour, 50*time.Minute, load{.03, 380, 0, .02, 0}, load{1.7, 900, 0, 9, .2})},
		{pid: 7700, name: "NightBackup.exe", text: "Night Backup", exe: apps + `Night Backup\NightBackup.exe`,
			use: at(-11*time.Hour, -10*time.Hour-20*time.Minute, load{.01, 90, 0, 0, 0}, load{1.1, 540, 210, 62, 0})},
		{pid: 7810, ppid: 612, name: "node.exe", exe: apps + `nodejs\node.exe`, cmd: `node server.js --port 8080`, folder: `C:\Projects\weather-app`, repo: `C:\Projects\weather-app`,
			use: steady(load{.12, 210, .1, .4, 0})},
		// A build takes the whole processor for a while.
		{pid: 7840, ppid: 612, name: "node.exe", exe: apps + `nodejs\node.exe`, cmd: `node build.js --release`, folder: `C:\Projects\weather-app`, repo: `C:\Projects\weather-app`,
			from: -11 * time.Minute, to: -8 * time.Minute, use: steady(load{13, 1700, 60, 0, 0})},
	}
	const chrome = apps + `Google\Chrome\Application\chrome.exe`
	list = append(list, &program{pid: 5000, ppid: 612, name: "chrome.exe", exe: chrome, use: steady(load{.2, 420, .1, .6, .05})})
	for i := range 14 {
		list = append(list, &program{pid: uint32(5010 + 4*i), ppid: 5000, name: "chrome.exe", exe: chrome, cmd: chrome + " --type=renderer",
			use: every(4*time.Minute, time.Duration(i)*17*time.Second, 12*time.Second, load{.02, 90 + 14*float64(i), 0, .05, 0}, load{.7, 150 + 14*float64(i), .2, 4, 0})})
	}
	for i := range 6 {
		list = append(list, &program{pid: uint32(4110 + 6*i), ppid: 4100, name: "Code.exe", exe: local + `Microsoft VS Code\Code.exe`, use: steady(load{.05, 130 + 40*float64(i), 0, 0, 0})})
	}
	return list
}

// ---- WSL

const (
	sessionCheckout = "6f1c2c1e-0000-4000-8000-000000000001"
	sessionSearch   = "6f1c2c1e-0000-4000-8000-000000000002"

	// A test run opens more and more browsers until WSL runs out of memory.
	floodStart = -38 * time.Minute
	floodEnd   = -27 * time.Minute
	floodSize  = 64
)

const database = "5e1f0c7a9b3d"

// Containers returns the name of the only made-up one.
func Containers() (map[string]string, error) { return map[string]string{database: "shop-db"}, nil }

var sessionTitles = map[string]string{sessionCheckout: "Fix the checkout total", sessionSearch: "Speed up image search"}

func wslPrograms() []*program {
	const (
		home   = "/home/demo/"
		claude = home + ".local/bin/claude"
		node   = "/usr/bin/node"
	)
	list := []*program{
		{pid: 1, name: "init", exe: "/init", use: steady(load{0, 3, 0, 0, 0})},
		{pid: 210, ppid: 1, name: "dockerd", exe: "/usr/bin/dockerd", use: steady(load{.02, 120, 0, 0, 0})},
		{pid: 400, ppid: 1, name: "claude", exe: claude, cmd: claude, folder: home + "shop", repo: home + "shop", session: sessionCheckout, use: steady(load{.15, 520, 0, .2, 0})},
		{pid: 410, ppid: 400, name: "node", exe: node, cmd: "node " + home + "shop/node_modules/vitest/vitest.mjs run", folder: home + "shop",
			use: every(13*time.Minute, 0, 100*time.Second, load{.05, 260, 0, 0, 0}, load{2.9, 1250, 9, 0, 0})},
		{pid: 500, ppid: 1, name: "claude", exe: claude, cmd: claude, folder: home + "image-search", repo: home + "image-search", session: sessionSearch, use: steady(load{.2, 610, 0, .3, 0})},
		{pid: 520, ppid: 500, name: "python3", exe: "/usr/bin/python3.12", cmd: "python3 train.py --epochs 40", folder: home + "image-search",
			use: every(70*time.Second, 0, 42*time.Second, load{.6, 1500, 22, 0, 0}, load{2.2, 1750, 3, 0, 0})},
		{pid: 600, ppid: 1, name: "node", exe: node, cmd: "node " + home + "blog/node_modules/.bin/astro dev", folder: home + "blog", repo: home + "blog", use: steady(load{.06, 340, 0, .02, 0})},
		{pid: 700, ppid: 1, name: "node", exe: node, cmd: "node " + home + ".vscode-server/bin/server-main.js", use: steady(load{.1, 480, .1, .1, 0})},
	}
	const postgres = "/usr/lib/postgresql/17/bin/postgres"
	for i := range 5 {
		list = append(list, &program{pid: uint32(810 + i), ppid: 1, name: path.Base(postgres), exe: postgres, container: database,
			use: every(3*time.Minute, time.Duration(i)*20*time.Second, 25*time.Second, load{.02, 60, .1, 0, 0}, load{.5, 95, 14, 0, 0})})
	}
	for i := range floodSize {
		opened := floodStart + time.Duration(i)*6*time.Second
		list = append(list, &program{pid: uint32(9000 + i), ppid: 410, name: "chrome", exe: "/opt/chrome/chrome", folder: home + "shop",
			cmd:  strings.Join([]string{"/opt/chrome/chrome", "--headless", fmt.Sprintf("--window=%d", i)}, " "),
			from: opened, to: floodEnd + time.Duration(i%7)*time.Second,
			use: func(t time.Duration) load { return load{.16, min(168, 40+(t-opened).Seconds()/2), .2, .1, 0} }})
	}
	return list
}
