//go:build windows

package recorder

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/atreas/task-recorder/internal/process"
)

// A PC with little memory must not be warned all the time.
func TestDefaultsFitThePC(t *testing.T) {
	for installed, want := range map[float64][2]float64{63.9: {4, 1.5}, 128: {4, 1.5}, 31.8: {2, .75}, 15.9: {1, .5}, 7.9: {.5, .5}, 0: {.5, .5}} {
		s := DefaultSettings(installed)
		if s.WarnFreeGB != want[0] || s.GuardGB != want[1] {
			t.Errorf("%v GB: a warning at %v and the guard at %v, want %v", installed, s.WarnFreeGB, s.GuardGB, want)
		}
		if err := s.check(); err != nil {
			t.Error(err)
		}
	}
}

func TestSettingsStayWithinLimits(t *testing.T) {
	s := Settings{WarnFreeGB: -4, GuardGB: 900, NetMbps: 0, WarnGrowthGB: 3}.limited()
	if s.WarnFreeGB != .5 || s.GuardGB != 16 || s.NetMbps != 1 || s.WarnGrowthGB != 3 {
		t.Errorf("settings %+v", s)
	}
	if s.guardLimit() != 0 {
		t.Error("the guard is off")
	}
	if s.Guard = true; s.guardLimit() != 16<<20 {
		t.Errorf("limit %d KB", s.guardLimit())
	}
}

func TestEverythingSurvivesARestart(t *testing.T) {
	r, pc := newTest(t)
	now := time.Now()
	r.names.session("abc", now).Name = "A title"
	r.names.containers["0123"] = &label{Name: "shop-db", Seen: now.UnixMilli()}
	r.events.happened(outOfMem, now.UnixMilli(), 2, "WSL out of memory", nil)
	changed := DefaultSettings(64)
	changed.WarnFreeGB = 7
	if err := r.change(changed); err != nil {
		t.Fatal(err)
	}
	r.Close()

	again := open(t, r.cfg.Dir, pc)
	if again.settings != changed {
		t.Errorf("settings %+v, want %+v", again.settings, changed)
	}
	if l := again.names.sessions["abc"]; l == nil || *l != *r.names.sessions["abc"] {
		t.Errorf("session %+v", l)
	}
	if l := again.names.containers["0123"]; l == nil || l.Name != "shop-db" {
		t.Errorf("container %+v", l)
	}
	if len(again.events.list) != 1 || *again.events.list[0] != *r.events.list[0] {
		t.Errorf("events %+v", again.events.list)
	}
}

func TestBrokenFilesDoNoHarm(t *testing.T) {
	dir := t.TempDir()
	for name, content := range map[string]string{
		"settings.json": `{"warnFreeGB": 5, "guard`, "sessions.json": "null", "containers.json": `{"0123": null}`, "events.json": `[null]`,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	r := open(t, dir, &fakePC{procs: map[uint32]*process.Proc{}})
	if r.settings != DefaultSettings(64) || len(r.events.list) != 0 || len(r.names.containers) != 0 {
		t.Errorf("settings %+v, events %v, containers %v", r.settings, r.events.list, r.names.containers)
	}
	r.names.session("abc", time.Now()) // the map has to be there
}

func TestOnlyWhatHasChangedIsWritten(t *testing.T) {
	r, _ := newTest(t)
	save := func() {
		t.Helper()
		if err := r.save(); err != nil {
			t.Fatal(err)
		}
	}
	exists := func(name string) bool {
		_, err := os.Stat(filepath.Join(r.cfg.Dir, name))
		return err == nil
	}
	save()
	for name := range r.state() {
		if !exists(name) {
			t.Errorf("%s was not written", name)
		}
		os.Remove(filepath.Join(r.cfg.Dir, name)) // to see whether it is written again
	}
	r.names.session("abc", time.Now())
	save()
	for name := range r.state() {
		if exists(name) != (name == "sessions.json") {
			t.Errorf("%s: exists %v", name, exists(name))
		}
	}
}

func TestFilesCanBeReplacedWhileTheyAreRead(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	reader, err := os.Open(path) // until it is closed, Windows does not let go of the file
	if err != nil {
		t.Fatal(err)
	}
	time.AfterFunc(100*time.Millisecond, func() { _ = reader.Close() })
	if err := replaceFile(path, []byte("new")); err != nil {
		t.Error(err)
	}
	if b, _ := os.ReadFile(path); string(b) != "new" {
		t.Errorf("it says %q", b)
	}
}

func TestFailedWritesAreTriedAgain(t *testing.T) {
	r, _ := newTest(t)
	path := filepath.Join(r.cfg.Dir, "settings.json")
	obstacle := path + ".new"
	if err := os.Mkdir(obstacle, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := r.change(Settings{WarnFreeGB: 7}); err == nil {
		t.Error("nobody heard that the settings were not saved")
	}
	os.Remove(obstacle)
	if err := r.save(); err != nil {
		t.Error(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Error(err)
	}
}
