package process

import (
	"testing"

	"github.com/atreas/task-recorder/internal/history"
)

type sample struct {
	name, cmd, exe, cwd, git, session string
	parent                            *Proc
}

func linux(s sample) *Proc {
	p := &Proc{Source: "Ubuntu", GitRoot: s.git, Session: s.session, Parent: s.parent}
	p.Name, p.Cmd, p.Exe, p.Cwd, p.PID = s.name, s.cmd, s.exe, s.cwd, 50
	p.Classify()
	return p
}

func windows(name, exe string, parent *Proc) *Proc {
	p := &Proc{Source: history.Windows, Parent: parent, WinSession: 1}
	p.Name, p.Exe, p.PID = name, exe, 5000
	p.Classify()
	return p
}

func TestLinuxOwners(t *testing.T) {
	claude := linux(sample{name: "claude", cmd: "/x/claude", exe: "/x/claude", cwd: "/home/a/shop", session: "abc"})
	const server = "/home/a/.vscode-server/bin/x/node"
	for _, c := range []struct {
		p              *Proc
		owner, program string
	}{
		{linux(sample{name: "chrome", exe: "/x/chrome", cwd: "/tmp", parent: claude}), "s:abc", "Chrome"},
		{linux(sample{name: "MainThread", cmd: "node /home/a/w/node_modules/vite/bin/vite.js dev", exe: "/usr/bin/node", cwd: "/home/a/shop-worktrees/fix-1/web", git: "/home/a/shop-worktrees/fix-1"}), "p:fix-1 (shop)", "Node: vite"},
		{linux(sample{name: "node", cmd: "node /a/node_modules/@scope/tool/x.js", exe: "/usr/bin/node"}), "n:Node: @scope/tool", "Node: @scope/tool"},
		{linux(sample{name: "MainThread", cmd: server + " /home/a/.vscode-server/out/server-main.js", exe: server, cwd: "/home/a"}), "a:vscode-server", "VS Code server"},
		{linux(sample{name: "python", cmd: ".venv/bin/python -I scripts/watch.py a", exe: "/usr/bin/python3", cwd: "/home/a/search"}), "p:search", "Python: watch.py"},
		{linux(sample{name: "cron", cmd: "cron -f", exe: "/usr/sbin/cron", cwd: "/"}), "a:linux", "cron"},
		{linux(sample{name: "make", exe: "/usr/bin/make", cwd: "/mnt/c/game"}), "p:game", "make"},
		{linux(sample{name: "make", exe: "/usr/bin/make", cwd: "/mnt/c/Windows/x"}), "n:make", "make"},
	} {
		if c.p.Owner != c.owner || c.p.Program != c.program {
			t.Errorf("%s %q: owner %q, program %q; want %q, %q", c.p.Name, c.p.Cmd, c.p.Owner, c.p.Program, c.owner, c.program)
		}
	}
}

func TestWindowsOwners(t *testing.T) {
	const chromeExe = `C:\Program Files\Google\Chrome\Application\chrome.exe`
	shell := windows("explorer.exe", `C:\Windows\explorer.exe`, nil)
	launcher := windows("Launcher.exe", `C:\Users\a\AppData\Local\Programs\Launcher\Launcher.exe`, shell)
	chrome := windows("chrome.exe", chromeExe, launcher)
	for _, c := range []struct {
		p    *Proc
		want string
	}{
		{shell, "a:windows"},
		{launcher, "n:Launcher"},
		{chrome, "n:Google Chrome"}, // opened by the launcher, but another app
		{windows("chrome.exe", chromeExe, chrome), "n:Google Chrome"},
		{windows("conhost.exe", `C:\Windows\System32\conhost.exe`, launcher), "n:Launcher"},
		{windows("svchost.exe", `D:\Windows\System32\svchost.exe`, nil), "a:windows"},
		{windows("vmmemWSL", "", nil), "vm"},
	} {
		if c.p.Owner != c.want {
			t.Errorf("%s: owner %q, want %q", c.p.Name, c.p.Owner, c.want)
		}
	}
}

func TestSessionReachesTheWholeTree(t *testing.T) {
	claude := linux(sample{name: "claude", exe: "/x/claude", cwd: "/home/a/shop"})
	build := linux(sample{name: "make", exe: "/usr/bin/make", cwd: "/home/a/shop", session: "abc", parent: claude})
	if claude.Owner != "p:shop" {
		t.Fatalf("before: %q", claude.Owner)
	}
	if build.AdoptSession() != claude || build.AdoptSession() != nil {
		t.Fatal("the session should be news exactly once")
	}
	claude.Redefine = false
	moved := ClassifyAll([]*Proc{build, claude}, true)
	if claude.Owner != "s:abc" || build.Owner != "s:abc" || !claude.Redefine {
		t.Errorf("claude %q, build %q, redefine %v", claude.Owner, build.Owner, claude.Redefine)
	}
	if len(moved) != 1 || moved[0] != claude {
		t.Errorf("%d processes got another owner, want only Claude", len(moved))
	}
}

func TestChainSurvivesALoop(t *testing.T) {
	a := &Proc{Source: history.Windows}
	b := &Proc{Source: history.Windows, Parent: a}
	a.Parent = b // a reused PID
	a.Name, b.Name = "a.exe", "b.exe"
	a.Classify()
	b.Classify()
	if a.Chain == "" {
		t.Error("no chain")
	}
}

// Stopping what a session has started leaves it its MCP servers, on both sides.
func TestServersOfASession(t *testing.T) {
	for _, source := range []string{history.Windows, "Ubuntu"} {
		start := func(parent *Proc, pid uint32, name, cmd string) *Proc {
			p := &Proc{Source: source, Parent: parent, WinSession: 1}
			p.PID, p.Name, p.Cmd, p.Exe = pid, name, cmd, "/x/"+name
			p.Classify()
			return p
		}
		claude := start(nil, 70, "claude", "claude")
		launcher := start(claude, 71, "npm", "npm exec @playwright/MCP@latest")
		server := start(launcher, 72, "node", "node /x/playwright-mcp --headless")
		browser := start(server, 73, "chrome", "chrome --user-data-dir=/x/mcp-chrome")
		if source == history.Windows {
			browser.Name = "chrome.exe"
			browser.Classify()
		}
		tab := start(browser, 74, "chrome_helper", "helper --user-data-dir=/x/mcp-chrome")
		shell := start(claude, 75, "bash", "bash -c npm run dev")
		demo := start(shell, 76, "node", "node /home/a/mcp-demo/server.js")
		other := start(nil, 77, "node", "node /home/a/mcp-demo/server.js")
		for p, want := range map[*Proc]bool{claude: false, launcher: false, server: false, browser: true, tab: true, shell: true, demo: true, other: true} {
			if got := p.CanStop(false); got != want {
				t.Errorf("%s: %q can be stopped: %v", source, p.Cmd, got)
			}
			if !p.CanStop(true) {
				t.Errorf("%s: %q cannot be stopped by itself", source, p.Cmd)
			}
		}
	}
}

func TestProtectedProcesses(t *testing.T) {
	lsass := &Proc{Source: history.Windows}
	lsass.Name, lsass.PID, lsass.Owner = "lsass.exe", 900, "n:x"
	claude := &Proc{Source: "Ubuntu"}
	claude.Name, claude.PID, claude.Owner = "claude", 77, "s:abc"
	initial := &Proc{Source: "Ubuntu"}
	initial.Name, initial.PID, initial.Owner = "systemd", 1, "n:systemd"
	for _, c := range []struct {
		p           *Proc
		alone, want bool
	}{{lsass, true, false}, {claude, false, false}, {claude, true, true}, {initial, true, false}} {
		if got := c.p.CanStop(c.alone); got != c.want {
			t.Errorf("%s, alone %v: got %v", c.p.Name, c.alone, got)
		}
	}
}
