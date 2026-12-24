//go:build windows

package recorder

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"time"

	"github.com/atreas/task-recorder/internal/history"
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

// DefaultSettings warn, but stop nothing. The limits for WSL depend on the
// memory of the PC, of which it gets half unless the person has changed that.
func DefaultSettings(installedGB float64) Settings {
	const share = 1. / 16 // 4 GB on a PC with 64
	free := max(.5, min(4, math.Round(installedGB*share*2)/2))
	guard := max(.5, math.Round(free*3/8*4)/4)
	return Settings{WarnFree: true, WarnFreeGB: free, WarnGrowth: true, WarnGrowthGB: 3, GuardGB: guard, NetMbps: 100}
}

// limit is what one of the numbers can be.
type limit struct {
	number    *float64
	low, high float64
	name      string // for people
	unit      string
}

func (s *Settings) limits() []limit {
	return []limit{
		{&s.WarnFreeGB, .5, 64, "the memory left in WSL for a warning", "GB"},
		{&s.WarnGrowthGB, .5, 64, "the growth for a warning", "GB"},
		{&s.GuardGB, .5, 16, "the memory left in WSL for stopping Chrome", "GB"},
		{&s.NetMbps, 1, 100_000, "the network speed", "Mb/s"},
	}
}

// check says what the person has to correct.
func (s Settings) check() error {
	for _, l := range s.limits() {
		if *l.number < l.low || *l.number > l.high {
			return fmt.Errorf("%s has to be between %v and %v %s", l.name, l.low, l.high, l.unit)
		}
	}
	return nil
}

// limited returns the closest settings that make sense. The file can hold
// anything.
func (s Settings) limited() Settings {
	for _, l := range s.limits() {
		*l.number = max(l.low, min(l.high, *l.number))
	}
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

// state is everything that has to survive a restart, by the name of its file
// in Config.Dir; r.mu is held.
func (r *Recorder) state() map[string]any {
	return map[string]any{
		"settings.json":   &r.settings,
		"sessions.json":   &r.names.sessions,
		"containers.json": &r.names.containers,
		"events.json":     &r.events.list,
	}
}

// savedState is the hash of a file as it was last read or written.
type savedState [sha256.Size]byte

// restore reads what an earlier run has saved.
func (r *Recorder) restore() {
	for name, v := range r.state() {
		b, err := os.ReadFile(filepath.Join(r.cfg.Dir, name))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err == nil {
			err = json.Unmarshal(b, v)
		}
		if err != nil {
			logError(name, err)
			continue
		}
		r.saved[name] = sha256.Sum256(b)
	}
	r.settings = r.settings.limited()
	r.events.finish()
	r.forget()
}

// forget drops the names and events that nothing in the history is about any
// more; r.mu is held.
func (r *Recorder) forget() {
	const remember = history.MaxAge + 24*time.Hour
	before := r.store.Now().Add(-remember)
	r.names.forget(before)
	r.events.forget(before)
}

// save writes the files whose content has changed since it was last written.
// Those that cannot be written now are tried again the next time.
func (r *Recorder) save() error {
	r.saving.Lock()
	defer r.saving.Unlock()
	contents, err := r.contents()
	for name, b := range contents {
		if hash := sha256.Sum256(b); r.saved[name] != hash {
			if e := replaceFile(filepath.Join(r.cfg.Dir, name), b); e != nil {
				err = errors.Join(err, e)
				continue
			}
			r.saved[name] = hash
		}
	}
	return err
}

// contents returns what belongs into the files. The disk can be slow, so
// nothing is written while r.mu is held.
func (r *Recorder) contents() (map[string][]byte, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	contents := map[string][]byte{}
	var errs error
	for name, v := range r.state() {
		b, err := json.Marshal(v)
		if err != nil {
			errs = errors.Join(errs, err)
			continue
		}
		contents[name] = b
	}
	return contents, errs
}

func (r *Recorder) keepSaved(stop <-chan struct{}) {
	t := time.NewTicker(roundEvery)
	defer t.Stop()
	for {
		select {
		case <-t.C:
			if err := r.save(); err != nil {
				logError("save", err)
			}
		case <-stop:
			return
		}
	}
}

// replaceFile leaves either the old or the new file if the PC crashes.
func replaceFile(path string, content []byte) error {
	temporary := path + ".new"
	f, err := os.OpenFile(temporary, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(content)
	if err := errors.Join(err, f.Sync(), f.Close()); err != nil {
		return err
	}
	// Someone can be reading the old one: the window, or a virus scanner.
	const tries, pause = 20, 50 * time.Millisecond
	for range tries {
		if err = os.Rename(temporary, path); err == nil {
			return nil
		}
		time.Sleep(pause)
	}
	return err
}
