package agentproto

import (
	"bytes"
	"reflect"
	"testing"
)

func TestRoundTrip(t *testing.T) {
	for _, m := range []any{
		&Process{PID: 7, PPID: 1, Start: 99, Born: 1234, Name: "make", Cwd: "/a b", GitRoot: "/a", Exe: "/usr/bin/make", Session: "s", Container: "c", Cmd: "make all"},
		&Usage{PID: 7, CPU: 1, Mem: 2, Swap: 3, Disk: 4, Net: 5},
		&VM{CPU: 1, MemTotal: 2, MemUsed: 3, SwapTotal: 4, SwapUsed: 5, SwapIO: 6, Disk: 7, Net: 8, Threads: 9, OOMKills: 10},
		Gone{7}, OOM{"chrome", 5}, Title{"id", "A title"}, Guarded{3}, Stopped{7, "ended"}, Frame{1234, 5},
	} {
		var b bytes.Buffer
		Write(&b, m)
		if got := Parse(b.String()); !reflect.DeepEqual(got, m) {
			t.Errorf("sent %+v, got %+v", m, got)
		}
	}
}

func FuzzParse(f *testing.F) {
	f.Add("P\t1\t2\t3\t4\t5\t6")
	f.Fuzz(func(_ *testing.T, line string) { Parse(line) })
}
