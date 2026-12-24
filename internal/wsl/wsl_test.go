//go:build windows

package wsl

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/atreas/task-recorder/internal/agentproto"
	"github.com/atreas/task-recorder/internal/winapi"
)

func TestNamesOfDistros(t *testing.T) {
	got := names("Ubuntu-24.04\r\ndocker-desktop\r\n\r\nmy_distro\r\nThere are no running distributions.\r\n")
	if want := []string{"Ubuntu-24.04", "docker-desktop", "my_distro"}; !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

// The agent is played by this test program, which starts itself again.
const (
	role    = "TASK_RECORDER_TEST_AGENT"
	program = "the program of the agent"
)

func TestMain(m *testing.M) {
	if part := os.Getenv(role); part != "" {
		play(part)
		return
	}
	os.Exit(m.Run())
}

func play(part string) {
	in := bufio.NewReader(os.Stdin)
	received := make([]byte, len(program))
	if _, err := io.ReadFull(in, received); err != nil || string(received) != program {
		return
	}
	switch part {
	case "good":
		fmt.Println("noise from a login script")
		agentproto.Write(os.Stdout, agentproto.Frame{Time: 1})
		for {
			command, err := in.ReadString('\n')
			if err != nil {
				return
			}
			agentproto.Write(os.Stdout, agentproto.Title{Session: "got", Text: strings.TrimSpace(command)})
		}
	case "endless line":
		for {
			if _, err := fmt.Print(strings.Repeat("x", 1000)); err != nil {
				return
			}
		}
	case "stuck":
		agentproto.Write(os.Stdout, agentproto.Frame{Time: 1})
		time.Sleep(time.Minute)
	}
}

func startAs(t *testing.T, part string) *Agent {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctx, kill := context.WithCancel(t.Context())
	c := winapi.Hidden(ctx, self)
	c.Env = append(os.Environ(), role+"="+part)
	a, err := start(c, kill, []byte(program))
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func TestConversation(t *testing.T) {
	t.Parallel()
	a := startAs(t, "good")
	if !a.Send("early 1\n") { // before the agent has said anything
		t.Error("not queued")
	}
	var got []string
	a.Listen(func(m any) bool {
		if answer, ok := m.(agentproto.Title); ok {
			got = append(got, answer.Text)
			a.Send("then " + strconv.Itoa(len(got)+1) + "\n")
		}
		return len(got) < 3
	})
	if want := []string{"early 1", "then 2", "then 3"}; !slices.Equal(got, want) {
		t.Errorf("the agent got %q, want %q", got, want)
	}
	for range 2 {
		if err := a.Close(); err != nil {
			t.Errorf("close: %v", err)
		}
	}
}

func TestEndlessLineEndsTheConversation(t *testing.T) {
	t.Parallel()
	a := startAs(t, "endless line")
	defer a.Close()
	a.Listen(func(m any) bool { t.Errorf("received %v", m); return true })
}

func TestStuckAgentIsKilled(t *testing.T) {
	t.Parallel()
	a := startAs(t, "stuck")
	listened := make(chan struct{})
	go func() { a.Listen(func(any) bool { return true }); close(listened) }()
	started := time.Now()
	if err := a.Close(); err == nil {
		t.Error("it should have been killed")
	}
	if took := time.Since(started); took > 10*time.Second {
		t.Errorf("it took %v", took)
	}
	<-listened
}

func TestFullQueueRefusesCommands(t *testing.T) {
	a := &Agent{commands: make(chan string, 1)}
	if !a.Send("one") || a.Send("two") {
		t.Error("the second command does not fit")
	}
}
