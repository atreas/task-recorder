//go:build windows

// Package wsl starts the agent inside WSL distros and talks to it.
package wsl

import (
	"bufio"
	"bytes"
	"embed"
	"errors"
	"io"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/atreas/task-recorder/internal/agentproto"
	"github.com/atreas/task-recorder/internal/winapi"
)

//go:embed bin
var bin embed.FS

// ErrNoAgent means that this program was built without its agent.
var ErrNoAgent = errors.New("built without the agent for WSL; build with build.ps1")

// Running lists the distros that are up. It does not start WSL, but it is not
// for free either: only call it while the virtual machine is known to run.
func Running() ([]string, error) {
	out, err := winapi.Hidden(winapi.SystemFile("wsl.exe"), "--list", "--running", "--quiet").Output()
	if err != nil {
		return nil, err // also if none is running
	}
	return strings.Fields(winapi.FromUTF16(out)), nil
}

// Agent is the connection to the agent in one distro.
type Agent struct {
	Distro   string
	cmd      *exec.Cmd
	in       io.WriteCloser
	lines    *bufio.Reader
	commands chan string
	done     chan struct{}
	close    func() error
}

// The agent arrives through standard input rather than from a file on the
// Windows side: that file would run as root, and other programs of this person
// could have changed it. /run belongs to root and is in memory.
const install = `umask 077; rm -f /run/tr-agent; head -c "$1" > /run/tr-agent && chmod 700 /run/tr-agent && exec /run/tr-agent`

// Connect starts the agent in a running distro.
func Connect(distro string) (*Agent, error) {
	program, err := bin.ReadFile("bin/tr-agent")
	if err != nil {
		return nil, ErrNoAgent
	}
	c := winapi.Hidden(winapi.SystemFile("wsl.exe"), "--distribution", distro, "--user", "root", "--exec", "sh", "-c", install, "sh", strconv.Itoa(len(program)))
	in, err := c.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := c.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := c.Start(); err != nil {
		return nil, err
	}
	a := &Agent{Distro: distro, cmd: c, in: in, lines: bufio.NewReaderSize(out, 64<<10), commands: make(chan string, mostWaiting), done: make(chan struct{})}
	a.close = sync.OnceValue(a.end)
	if _, err := io.Copy(in, bytes.NewReader(program)); err != nil {
		return nil, errors.Join(err, a.Close())
	}
	return a, nil
}

// Listen passes every message to receive until the agent ends or receive
// returns false. The first message shows that the agent runs; only then are
// commands sent, because until then sh would swallow them.
func (a *Agent) Listen(receive func(message any) bool) {
	sending := false
	for {
		line, err := a.lines.ReadString('\n')
		if err != nil {
			return
		}
		m := agentproto.Parse(line)
		if m == nil {
			continue
		}
		if !sending {
			sending = true
			go a.send()
		}
		if !receive(m) {
			return
		}
	}
}

// mostWaiting is enough to stop every process of a large group at once.
const mostWaiting = 4096

// Send queues a command. It never blocks: an agent that does not take its
// commands is stuck, and so would be whoever waited for it.
func (a *Agent) Send(command string) {
	select {
	case a.commands <- command:
	default:
	}
}

func (a *Agent) send() {
	for {
		select {
		case c := <-a.commands:
			if _, err := io.WriteString(a.in, c); err != nil {
				return
			}
		case <-a.done:
			return
		}
	}
}

// Close ends the agent and waits for it. Only the first call does anything.
func (a *Agent) Close() error { return a.close() }

// end relies on the agent to stop by itself when its input closes.
func (a *Agent) end() error {
	const patience = 3 * time.Second
	close(a.done)
	a.in.Close() // it fails if the agent ended first, which is fine
	killer := time.AfterFunc(patience, func() { a.cmd.Process.Kill() })
	defer killer.Stop()
	return a.cmd.Wait()
}
