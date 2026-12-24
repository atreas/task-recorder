//go:build windows

package recorder

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/atreas/task-recorder/internal/process"
)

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
	changed := DefaultSettings()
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
	if r.settings != DefaultSettings() || len(r.events.list) != 0 || len(r.names.containers) != 0 {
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
