//go:build windows

package main

import (
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"testing"

	"github.com/atreas/task-recorder/internal/recorder"
)

// The window starts the demo like this.
func TestOptions(t *testing.T) {
	o, err := parse([]string{`--demo=C:\Temp\a folder`, "--until=42"})
	if want := (options{demo: `C:\Temp\a folder`, until: 42}); err != nil || o != want {
		t.Errorf("options %+v, %v", o, err)
	}
	if o, err := parse([]string{"--until=soon"}); err == nil {
		t.Errorf("options %+v", o)
	}
}

func TestLogStartsAgain(t *testing.T) {
	path := filepath.Join(t.TempDir(), "recorder.log")
	l, err := openLog(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		debug.SetCrashOutput(nil, debug.CrashOptions{})
		l.file.Close()
	})
	write := func(line string) {
		t.Helper()
		if _, err := l.Write([]byte(line)); err != nil {
			t.Error(err)
		}
	}
	size := func(path string) int64 {
		info, err := os.Stat(path)
		if err != nil {
			return -1
		}
		return info.Size()
	}
	write(strings.Repeat("x", largestLog))
	if size(path+".old") != -1 {
		t.Error("it starts again too early")
	}
	write("second\n")
	if size(path) != 7 || size(path+".old") != largestLog {
		t.Errorf("%d and %d bytes", size(path), size(path+".old"))
	}

	reader, err := os.Open(path) // while someone reads it, it cannot be renamed
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	write(strings.Repeat("y", largestLog))
	write("third\n")
	if size(path) != 7+largestLog+6 {
		t.Errorf("%d bytes", size(path))
	}
}

func TestReport(t *testing.T) {
	var got recorder.NetworkReport
	status := http.StatusOK
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		if q.Header.Get(recorder.KeyHeader) != "secret" || q.URL.Path != "/api/network" {
			t.Errorf("request %v %v", q.URL, q.Header)
		}
		if err := json.NewDecoder(q.Body).Decode(&got); err != nil {
			t.Error(err)
		}
		w.WriteHeader(status)
	}))
	defer s.Close()
	to := newReceiver(recorder.Connection{Port: s.Listener.Addr().(*net.TCPAddr).Port, Key: "secret"})
	if err := to.report(recorder.NetworkReport{Bytes: map[uint32]uint64{7: 1500}}); err != nil || got.Bytes[7] != 1500 {
		t.Errorf("report %+v, %v", got, err)
	}
	status = http.StatusForbidden
	if err := to.report(recorder.NetworkReport{Error: "no luck"}); err == nil || got.Error != "no luck" {
		t.Errorf("report %+v, %v", got, err)
	}
}
