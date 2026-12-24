//go:build windows

package recorder

import (
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"time"
)

// Settings are the choices the person makes in the window.
type Settings struct {
	WarnFree     bool    `json:"warnFree"` // when WSL has less memory left than this
	WarnFreeGB   float64 `json:"warnFreeGB"`
	WarnGrowth   bool    `json:"warnGrowth"` // when an app grows by this in ten minutes
	WarnGrowthGB float64 `json:"warnGrowthGB"`
	Guard        bool    `json:"guard"` // stop browsers in WSL when it has less left than this
	GuardGB      float64 `json:"guardGB"`
	NetMbps      float64 `json:"netMbps"` // what counts as 100 % of the network
}

// DefaultSettings warn, but stop nothing.
func DefaultSettings() Settings {
	return Settings{WarnFree: true, WarnFreeGB: 4, WarnGrowth: true, WarnGrowthGB: 3, GuardGB: 1.5, NetMbps: 100}
}

// limited keeps the numbers within reason. A speed of 0 keeps the current one.
func (s Settings) limited(current Settings) Settings {
	between := func(v *float64, low, high float64) { *v = max(low, min(high, *v)) }
	if s.NetMbps <= 0 {
		s.NetMbps = current.NetMbps
	}
	between(&s.WarnFreeGB, .5, 64)
	between(&s.WarnGrowthGB, .5, 64)
	between(&s.GuardGB, .5, 16)
	between(&s.NetMbps, 1, 100_000)
	return s
}

// guardLimit is the free memory in KB below which the guard acts, or 0.
func (s Settings) guardLimit() int64 {
	if !s.Guard {
		return 0
	}
	return int64(s.GuardGB * kbPerGB)
}

const kbPerGB = 1 << 20

// The files in Config.Dir.
const (
	settingsFile   = "settings.json"
	sessionsFile   = "titles.json"
	containersFile = "containers.json"
	eventsFile     = "events.json"
)

// remember is a little longer than the history lasts.
const remember = 8 * 24 * time.Hour

// restore reads what an earlier run has saved.
func (r *Recorder) restore(now time.Time) {
	r.read(settingsFile, &r.settings)
	r.settings = r.settings.limited(DefaultSettings())
	r.read(sessionsFile, &r.names.sessions)
	r.read(containersFile, &r.names.containers)
	r.read(eventsFile, &r.events.list)
	r.names.forget(now.Add(-remember))
	r.events.forget(now.Add(-remember))
}

// save writes what has changed; r.mu is held.
func (r *Recorder) save() {
	if r.names.changed {
		r.write(sessionsFile, r.names.sessions)
		r.write(containersFile, r.names.containers)
		r.names.changed = false
	}
	if r.events.changed {
		r.write(eventsFile, r.events.list)
		r.events.changed = false
	}
}

func (r *Recorder) read(name string, v any) {
	b, err := os.ReadFile(filepath.Join(r.cfg.Dir, name))
	if errors.Is(err, fs.ErrNotExist) {
		return
	}
	if err == nil {
		err = json.Unmarshal(b, v)
	}
	if err != nil {
		logError(name, err)
	}
}

func (r *Recorder) write(name string, v any) {
	if err := WriteFile(filepath.Join(r.cfg.Dir, name), v); err != nil {
		logError(name, err)
	}
}

// WriteFile replaces a file with v as JSON. A crash leaves either the old or
// the new one.
func WriteFile(path string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	temporary := path + ".new"
	if err := os.WriteFile(temporary, b, 0o600); err != nil {
		return err
	}
	return os.Rename(temporary, path)
}

func logError(what string, err error) { log.Printf("%s: %v", what, err) }
