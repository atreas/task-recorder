//go:build linux

package main

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/atreas/task-recorder/internal/agentproto"
)

func TestSplitStat(t *testing.T) {
	line := "42 (a) b (c) S 7 1 1 0 -1 4194560 100 200 0 0 11 12 13 14 20 0 1 0 9876 1000 321 18446744073709551615\n"
	comm, f, ok := splitStat([]byte(line))
	if !ok || string(comm) != "a) b (c" {
		t.Fatalf("name %q, ok %v", comm, ok)
	}
	for i, want := range map[int]uint64{statParent: 7, statChildFaults: 200, statUser: 11, statSystem: 12, statChildUser: 13, statChildSystem: 14, statStart: 9876} {
		if got := number(f[i]); got != want {
			t.Errorf("field %d is %d, want %d", i, got, want)
		}
	}
	for _, broken := range []string{"", "42", "42 (a", "42 (a)", "42 (a) S 7", "42 (a)  7 1 1 0 -1 4194560 100 200 0 0 11 12 13 14 20 0 1 0 9876 1000", ") ("} {
		if _, _, ok := splitStat([]byte(broken)); ok {
			t.Errorf("accepted %q", broken)
		}
	}
}

func TestVariable(t *testing.T) {
	env := []byte("MY_ID=wrong\x00ID=right\x00EMPTY=\x00")
	for name, want := range map[string]string{"ID": "right", "MY_ID": "wrong", "EMPTY": "", "D": ""} {
		if got := variable(env, name); got != want {
			t.Errorf("%s is %q, want %q", name, got, want)
		}
	}
}

func TestLocalFolders(t *testing.T) {
	mounts := []byte(`21 1 8:32 / / rw,relatime shared:1 - ext4 /dev/sdc rw
60 21 0:37 / /mnt/c rw,noatime - 9p C:\ rw,aname=drvfs
61 21 0:38 / /home/me/My\040Drive rw - fuse.rclone x rw
62 21 0:39 / /data rw - nfs4 nas:/data rw
63 62 8:48 / /data/fast rw - xfs /dev/sdd rw
64 21 0:40 / /over rw - 9p x rw
65 64 8:64 / /over rw - ext4 /dev/sde rw
`)
	for folder, want := range map[string]bool{
		"/": true, "/home/me": true, "/home/me/My Drive/x": false, "/home/me/My Drivers": true, "/mnt/c/Users": false, "/mnt/cd": true,
		"/data": false, "/data/fast/x": true, "/database": true, "/over/x": true,
	} {
		if got := isLocalFolder(mounts, folder); got != want {
			t.Errorf("%s: %v", folder, got)
		}
	}
	if isLocalFolder(nil, "/") {
		t.Error("without a list of mounts nothing is known to be local")
	}
}

func TestIsLocal(t *testing.T) {
	v6 := func(tail ...byte) []byte { return append(make([]byte, 16-len(tail)), tail...) }
	tests := []struct {
		name           string
		family         byte
		source, target []byte
		want           bool
	}{
		{"loopback", syscall.AF_INET, []byte{127, 0, 0, 1}, []byte{127, 0, 0, 1}, true},
		{"own address", syscall.AF_INET, []byte{10, 0, 0, 5}, []byte{10, 0, 0, 5}, true},
		{"internet", syscall.AF_INET, []byte{10, 0, 0, 5}, []byte{1, 1, 1, 1}, false},
		{"loopback in IPv6", syscall.AF_INET6, v6(1), v6(1), true},
		{"IPv4 loopback within IPv6", syscall.AF_INET6, v6(0xff, 0xff, 127, 0, 0, 2), v6(0xff, 0xff, 127, 0, 0, 1), true},
		{"internet in IPv6", syscall.AF_INET6, v6(5), v6(6), false},
	}
	for _, x := range tests {
		if got := isLocal(x.family, x.source, x.target); got != x.want {
			t.Errorf("%s: %v", x.name, got)
		}
	}
}

func TestTransferredSurvivesDamage(t *testing.T) {
	info := make([]byte, infoSizeNeeded)
	binary.NativeEndian.PutUint64(info[infoAcked:], 1000)
	binary.NativeEndian.PutUint64(info[infoReceived:], 234)
	attr := func(kind uint16, body []byte) []byte {
		b := make([]byte, 4, 4+len(body))
		binary.NativeEndian.PutUint16(b, uint16(4+len(body)))
		binary.NativeEndian.PutUint16(b[2:], kind)
		return append(append(b, body...), make([]byte, aligned(len(body))-len(body))...)
	}
	good := append(attr(99, []byte{1, 2, 3}), attr(attrTCPInfo, info)...)
	if got, ok := transferred(good); !ok || got != 1234 {
		t.Errorf("got %d, %v; want 1234", got, ok)
	}
	for cut := range good {
		transferred(good[:cut]) // must not panic
	}
	if _, ok := transferred([]byte{0, 0, 0, 0, 0, 0}); ok {
		t.Error("accepted an attribute without a length")
	}
}

func TestTraffic(t *testing.T) {
	devices := []byte(`Inter-|   Receive                                                |  Transmit
 face |bytes    packets errs drop fifo frame compressed multicast|bytes    packets errs drop fifo colls carrier compressed
    lo: 9000 1 0 0 0 0 0 0 9000 1 0 0 0 0 0 0
  eth0: 100 1 0 0 0 0 0 0 20 1 0 0 0 0 0 0
  eth1:3000 1 0 0 0 0 0 0 400 1 0 0 0 0 0 0
 veth12: 7000 1 0 0 0 0 0 0 7000 1 0 0 0 0 0 0
docker0: 7000 1 0 0 0 0 0 0 7000 1 0 0 0 0 0 0
`)
	if got := traffic(devices); got != 3520 {
		t.Errorf("%d bytes, want 3520", got)
	}
}

func TestVictims(t *testing.T) {
	const (
		old       = "<3>[ 10.1] Out of memory: Killed process 11 (old) total-vm:9kB, anon-rss:8kB, file-rss:0kB, UID:0\n"
		chrome    = "<3>[ 99.1] Out of memory: Killed process 4242 (chrome) total-vm:1460kB, anon-rss:512kB, file-rss:4kB, shmem-rss:0kB, UID:1000 pgtables:7kB oom_score_adj:300\n"
		relay     = "<3>[ 99.2] Out of memory: Killed process 43 (Relay(42)) total-vm:9kB, anon-rss:1kB, file-rss:0kB, UID:0\n"
		container = "<3>[ 99.3] Memory cgroup out of memory: Killed process 77 (java) total-vm:99kB, anon-rss:64kB, file-rss:0kB, UID:999\n"
		other     = "<4>[ 99.4] oom_reaper: reaped process 4242 (chrome), now anon-rss:0kB, file-rss:0kB, shmem-rss:0kB\n"
	)
	for name, c := range map[string]struct {
		log  string
		n    int
		want []agentproto.OOM
	}{
		"only the new ones":      {old + chrome + other + relay, 2, []agentproto.OOM{{Name: "chrome", Mem: 512}, {Name: "Relay(42)", Mem: 1}}},
		"a container's limit":    {old + container + other, 1, nil},
		"both":                   {old + chrome + container, 2, []agentproto.OOM{{Name: "chrome", Mem: 512}}},
		"the log has moved on":   {other, 1, []agentproto.OOM{{Name: "a process"}}},
		"more than it remembers": {chrome, 5, []agentproto.OOM{{Name: "chrome", Mem: 512}}},
	} {
		if got := victims([]byte(c.log), c.n); !slices.Equal(got, c.want) {
			t.Errorf("%s: %+v, want %+v", name, got, c.want)
		}
	}
}

// asVictim makes this test program do nothing but wait, see victim.
const asVictim = "TR_TEST_VICTIM"

func TestMain(m *testing.M) {
	if os.Getenv(asVictim) != "" {
		time.Sleep(30 * time.Second)
		return
	}
	os.Exit(m.Run())
}

// victim starts a harmless process with a name of its own: a copy of this
// test program.
func victim(t *testing.T, name string) (*exec.Cmd, <-chan error) {
	t.Helper()
	program, err := os.ReadFile("/proc/self/exe")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, program, 0o700); err != nil {
		t.Fatal(err)
	}
	c := exec.Command(path)
	c.Env = append(os.Environ(), asVictim+"=1")
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	ended := make(chan error, 1)
	go func() { ended <- c.Wait() }()
	t.Cleanup(func() { _ = c.Process.Kill() })
	return c, ended
}

func startOf(t *testing.T, pid int) uint64 {
	t.Helper()
	r := reader{make([]byte, 4096)}
	_, f, ok := splitStat(r.file("/proc/" + strconv.Itoa(pid) + "/stat"))
	if !ok {
		t.Fatal("the process is not in /proc")
	}
	return number(f[statStart])
}

func TestStopChecksThatItIsTheSameProcess(t *testing.T) {
	c, ended := victim(t, "tr-test-stop")
	start := startOf(t, c.Process.Pid)
	if got := stop(c.Process.Pid, start+1); got != hadEnded {
		t.Errorf("with another start time: %q", got)
	}
	select {
	case <-ended:
		t.Fatal("it stopped a process that was not meant")
	case <-time.After(100 * time.Millisecond):
	}
	if got := stop(c.Process.Pid, start); got != "ended" {
		t.Errorf("got %q", got)
	}
	<-ended
	if got := stop(c.Process.Pid, start); got != hadEnded {
		t.Errorf("after it has ended: %q", got)
	}
	for _, pid := range []int{-1, 0, 1, os.Getpid()} {
		if got := stop(pid, 1); got != "refused" {
			t.Errorf("PID %d: %q", pid, got)
		}
	}
}

func TestStopAllOnlyStopsTheNamedOnes(t *testing.T) {
	_, named := victim(t, "tr-test-named")
	_, other := victim(t, "tr-test-other")
	if n := stopAll(map[string]bool{"tr-test-named": true}); n != 1 {
		t.Errorf("stopped %d processes, want 1", n)
	}
	select {
	case <-named:
	case <-time.After(2 * time.Second):
		t.Error("the named one still runs")
	}
	select {
	case <-other:
		t.Error("the other one was stopped too")
	default:
	}
}

func TestObey(t *testing.T) {
	var every atomic.Int64
	g := &guard{}
	out := &output{w: bufio.NewWriter(io.Discard)}
	obey(strings.NewReader("every 10\nnonsense\nguard x\n\nguard 4096\nstop 5\n"), out, &every, g)
	if time.Duration(every.Load()) != minEvery {
		t.Errorf("samples every %v, want no less than %v", time.Duration(every.Load()), minEvery)
	}
	if g.limit.Load() != 4096 {
		t.Errorf("the guard's limit is %d", g.limit.Load())
	}
}

func TestSampleFindsThisProcess(t *testing.T) {
	var b bytes.Buffer
	s := newSampler(bufio.NewWriter(&b))
	defer s.sockets.close()
	s.sample()
	s.sockets.sample(s)
	s.report()
	s.vm()
	if err := s.out.Flush(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(b.String(), "\nN\t"+strconv.Itoa(os.Getpid())+"\t") && !strings.HasPrefix(b.String(), "N\t"+strconv.Itoa(os.Getpid())+"\t") {
		t.Error("it does not know itself")
	}
	if !strings.Contains(b.String(), "V\t") {
		t.Error("nothing about the whole system")
	}
}
