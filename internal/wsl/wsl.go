//go:build windows

// Package wsl starts the agent inside WSL distros and talks to it.
package wsl

import (
	"bufio"
	"bytes"
	"context"
	"embed"
	"errors"
	"io"
	"os"
	"os/exec"
	"regexp"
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
	const patience = 20 * time.Second
	ctx, cancel := context.WithTimeout(context.Background(), patience)
	defer cancel()
	c := winapi.Hidden(ctx, winapi.SystemFile("wsl.exe"), "--list", "--running", "--quiet")
	c.Env = append(os.Environ(), "WSL_UTF8=0") // or a setting of this person could change the encoding
	c.WaitDelay = time.Second
	out, err := c.Output()
	// If none is running, it says so and fails.
	if _, answered := errors.AsType[*exec.ExitError](err); err != nil && (!answered || ctx.Err() != nil) {
		return nil, err
	}
	return names(winapi.FromUTF16(out)), nil
}

var distroName = regexp.MustCompile(`^[\w.-]+$`)

// names returns the lines that can be the name of a distro. The others are
// messages, in the language of Windows.
func names(answer string) (distros []string) {
	for line := range strings.Lines(answer) {
		if name := strings.TrimSpace(line); distroName.MatchString(name) {
			distros = append(distros, name)
		}
	}
	return distros
}

// Agent is the connection to the agent in one distro.
type Agent struct {
	cmd      *exec.Cmd
	kill     context.CancelFunc
	overdue  *time.Timer // kills it unless a first message comes
	in       io.WriteCloser
	lines    *bufio.Scanner
	commands chan string
	done     chan struct{}
	close    func() error
}

// The agent arrives through standard input rather than from a file on the
// Windows side: that file would run as root, and other programs of this person
// could have changed it. /run belongs to root and is in memory.
const (
	install     = `umask 077; rm -f "$2"; head -c "$1" > "$2" && chmod 700 "$2" && exec "$2"`
	destination = "/run/" + agentproto.Program
)

// Connect starts the agent in a running distro.
func Connect(distro string) (*Agent, error) {
	program, err := bin.ReadFile("bin/" + agentproto.Program)
	if err != nil {
		return nil, ErrNoAgent
	}
	ctx, kill := context.WithCancel(context.Background())
	return start(winapi.Hidden(ctx, winapi.SystemFile("wsl.exe"), "--distribution", distro, "--user", "root", "--exec",
		"sh", "-c", install, "sh", strconv.Itoa(len(program)), destination), kill, program)
}

// start runs c, which first reads program and then is the agent.
func start(c *exec.Cmd, kill context.CancelFunc, program []byte) (*Agent, error) {
	const (
		patience    = time.Minute // WSL can be very busy
		mostWaiting = 4096        // commands; enough to stop every process of a large group at once
		longestLine = 64 << 10
		usualLine   = 4 << 10
	)
	in, err1 := c.StdinPipe()
	out, err2 := c.StdoutPipe()
	if err := errors.Join(err1, err2, c.Start()); err != nil {
		kill()
		return nil, err
	}
	a := &Agent{
		cmd: c, kill: kill, overdue: time.AfterFunc(patience, kill),
		in: in, lines: bufio.NewScanner(out), commands: make(chan string, mostWaiting), done: make(chan struct{}),
	}
	a.lines.Buffer(make([]byte, 0, usualLine), longestLine)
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
	started := false
	for a.lines.Scan() {
		m := agentproto.Parse(a.lines.Text())
		if m == nil {
			continue
		}
		if !started {
			started = true
			a.overdue.Stop()
			go a.send()
		}
		if !receive(m) {
			return
		}
	}
}

// Send queues a command. It never blocks: an agent that does not take its
// commands is stuck, and so would be whoever waited for it. It returns false
// if the queue is full.
func (a *Agent) Send(command string) bool {
	select {
	case a.commands <- command:
		return true
	default:
		return false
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
	a.overdue.Stop()
	a.in.Close() // it fails if the agent ended first, which is fine
	defer time.AfterFunc(patience, a.kill).Stop()
	defer a.kill()
	return a.cmd.Wait()
}
