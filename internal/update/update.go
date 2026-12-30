//go:build windows

// Package update keeps an installed program at the latest release. It asks
// GitHub which one that is, and lets its setup program do the rest.
package update

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/atreas/task-recorder/internal/winapi"
)

const (
	setupFile = "TaskRecorder-Setup.exe"
	sumsFile  = "SHA256SUMS.txt"

	afterStart = time.Minute // or it would add to the load of signing in
	usually    = 6 * time.Hour
	afterError = 30 * time.Minute // often there is no connection yet
	whileInUse = 3 * time.Second  // between looks whether it still is
	// An update that fails would interrupt the recording each time.
	betweenAttempts = 24 * time.Hour

	largestSums  = 64 << 10
	largestSetup = 200 << 20
	patience     = 15 * time.Minute // for one file
)

// Updater installs new releases.
type Updater struct {
	Version  string // of this program, such as 1.2.3
	Releases string // the page with all releases
	Dir      string // of the recorder
	On       func() bool
	InUse    func() bool // the person would notice an update now
	// Install starts the setup program, which ends this one. With reopen it opens
	// the window afterwards.
	Install func(setup, log string, reopen bool) error

	busy    sync.Mutex // guards the files in Dir
	waiting atomic.Pointer[string]
	web     http.RoundTripper // nil is the real one
}

// Run looks for updates until ctx ends.
func (u *Updater) Run(ctx context.Context) {
	last := ""
	for pause := afterStart; u.rest(ctx, pause); {
		waiting, err := u.check(ctx)
		u.waiting.Store(&waiting)
		pause = usually
		if err != nil {
			pause = afterError
		}
		// A PC can be offline for days, which is worth one line.
		if err == nil {
			last = ""
		} else if text := err.Error(); text != last && ctx.Err() == nil {
			last = text
			log.Printf("update: %v", err)
		}
	}
}

// rest returns after the pause, or already when an update no longer has to
// wait. It returns false if ctx has ended.
func (u *Updater) rest(ctx context.Context, pause time.Duration) bool {
	end := time.After(pause)
	look := time.NewTicker(whileInUse)
	defer look.Stop()
	for {
		select {
		case <-end:
			return true
		case <-look.C:
			if u.Waiting() != "" && !u.InUse() {
				return true
			}
		case <-ctx.Done():
			return false
		}
	}
}

// Waiting returns the version that will be installed when the program is not
// in use any more, or "".
func (u *Updater) Waiting() string {
	if v := u.waiting.Load(); v != nil && u.On() { // it can have been turned off since
		return *v
	}
	return ""
}

// check installs the latest release if it is newer. If that has to wait because
// the program is in use, it returns the version.
func (u *Updater) check(ctx context.Context) (waiting string, err error) {
	u.busy.Lock()
	defer u.busy.Unlock()
	if err := u.cleanUp(); err != nil {
		return "", err
	}
	if !u.On() {
		return "", nil
	}
	latest, err := u.newer(ctx)
	if err != nil || latest == "" || u.attempted(latest) {
		return "", err
	}
	if u.InUse() {
		return latest, nil
	}
	setup, err := u.download(ctx, latest)
	if err != nil {
		return "", err
	}
	defer setup.Close() // until it runs, nobody can replace it
	if !u.On() {
		return "", nil
	}
	if u.InUse() {
		return latest, nil
	}
	return "", u.start(setup, latest, false)
}

// Look returns the version of the latest release if it is newer, or "". From
// then on it waits to be installed, if that happens by itself.
func (u *Updater) Look(ctx context.Context) (newer string, err error) {
	newer, err = u.newer(ctx)
	if err != nil {
		return "", err
	}
	waiting := newer
	if u.attempted(newer) {
		waiting = "" // for now, only the person can start that again
	}
	u.waiting.Store(&waiting)
	return newer, nil
}

// Now installs the latest release because the person has asked for it: also if
// the program is in use, and if it has failed before.
func (u *Updater) Now(ctx context.Context) error {
	u.busy.Lock()
	defer u.busy.Unlock()
	if err := u.cleanUp(); err != nil {
		return err
	}
	latest, err := u.newer(ctx)
	if err != nil {
		return err
	}
	if latest == "" {
		return errors.New("this is the latest version already")
	}
	setup, err := u.download(ctx, latest)
	if err != nil {
		return err
	}
	defer setup.Close()
	return u.start(setup, latest, true)
}

func (u *Updater) folder() string { return filepath.Join(u.Dir, "update") }

// cleanUp removes what the last update has left.
func (u *Updater) cleanUp() error { return os.RemoveAll(u.folder()) }

func (u *Updater) start(setup *os.File, version string, reopen bool) error {
	if err := u.attempt(version); err != nil {
		return err
	}
	log.Printf("updating from %s to %s", u.Version, version)
	return u.Install(setup.Name(), filepath.Join(u.Dir, "update.log"), reopen)
}

// newer returns the version of the latest release, or "" if this one is as new.
func (u *Updater) newer(ctx context.Context) (string, error) {
	latest, err := u.latest(ctx)
	if err != nil || !newer(latest, u.Version) {
		return "", err
	}
	return latest, nil
}

// latest returns the version of the latest release. The page about it has an
// address that ends in its tag.
func (u *Updater) latest(ctx context.Context) (string, error) {
	stay := &http.Client{Transport: u.web, Timeout: time.Minute, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	answer, err := u.get(ctx, stay, u.Releases+"/latest")
	if err != nil {
		return "", err
	}
	defer answer.Body.Close()
	to, err := answer.Location()
	if err != nil {
		return "", fmt.Errorf("the latest release: %s", answer.Status)
	}
	version, tagged := strings.CutPrefix(path.Base(to.Path), "v")
	if _, ok := parse(version); !tagged || !ok {
		return "", fmt.Errorf("the latest release is at %s", to)
	}
	return version, nil
}

// download returns the setup program of a release, open so that nobody can
// change it, after comparing it with the checksum in the release.
func (u *Updater) download(ctx context.Context, version string) (setup *os.File, err error) {
	folder := u.folder()
	if err := os.Mkdir(folder, 0o700); err != nil {
		return nil, err
	}
	sums, setupPath := filepath.Join(folder, sumsFile), filepath.Join(folder, setupFile)
	from := u.Releases + "/download/v" + version + "/"
	if err := errors.Join(u.save(ctx, from+sumsFile, sums, largestSums), u.save(ctx, from+setupFile, setupPath, largestSetup)); err != nil {
		return nil, err
	}
	list, err := os.ReadFile(sums)
	if err != nil {
		return nil, err
	}
	setup, err = winapi.OpenUnchanging(setupPath)
	if err != nil {
		return nil, err
	}
	hash := sha256.New()
	if _, err := io.Copy(hash, setup); err != nil {
		setup.Close()
		return nil, err
	}
	want := hex.EncodeToString(hash.Sum(nil)) + "  " + setupFile
	for line := range strings.Lines(string(list)) {
		if strings.TrimSpace(line) == want {
			return setup, nil
		}
	}
	setup.Close()
	return nil, fmt.Errorf("%s of %s does not match its checksum", setupFile, version)
}

func (u *Updater) save(ctx context.Context, from, to string, most int64) error {
	client := &http.Client{Transport: u.web, Timeout: patience, CheckRedirect: func(next *http.Request, before []*http.Request) error {
		const mostRedirects = 10
		if len(before) >= mostRedirects || before[0].URL.Scheme == "https" && next.URL.Scheme != "https" {
			return fmt.Errorf("it leads to %s", next.URL.Redacted())
		}
		return nil
	}}
	answer, err := u.get(ctx, client, from)
	if err != nil {
		return err
	}
	defer answer.Body.Close()
	if answer.StatusCode != http.StatusOK {
		return fmt.Errorf("%s: %s", from, answer.Status)
	}
	f, err := os.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	n, err := io.Copy(f, io.LimitReader(answer.Body, most+1))
	if n > most {
		err = fmt.Errorf("%s is too large", from)
	}
	return errors.Join(err, f.Close())
}

func (u *Updater) get(ctx context.Context, client *http.Client, address string) (*http.Response, error) {
	q, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	q.Header.Set("User-Agent", "TaskRecorder/"+u.Version)
	return client.Do(q)
}

// attempt is the last update that was started. If it is still there and this
// version is older, it has failed.
type attempt struct {
	Version string    `json:"version"`
	At      time.Time `json:"at"`
}

func (u *Updater) attemptFile() string { return filepath.Join(u.Dir, "update.json") }

func (u *Updater) attempted(version string) bool {
	var a attempt
	b, err := os.ReadFile(u.attemptFile())
	if err != nil || json.Unmarshal(b, &a) != nil {
		return false
	}
	ago := time.Since(a.At)
	return a.Version == version && ago >= 0 && ago < betweenAttempts
}

func (u *Updater) attempt(version string) error {
	b, err := json.Marshal(attempt{version, time.Now()})
	if err != nil {
		return err
	}
	return os.WriteFile(u.attemptFile(), b, 0o600)
}

var threeNumbers = regexp.MustCompile(`^(\d{1,6})\.(\d{1,6})\.(\d{1,6})$`)

func parse(version string) (numbers [3]int, ok bool) {
	parts := threeNumbers.FindStringSubmatch(version)
	if parts == nil {
		return numbers, false
	}
	for i := range numbers {
		numbers[i], _ = strconv.Atoi(parts[i+1]) // it only has digits
	}
	return numbers, true
}

// newer never lets an update go back.
func newer(version, than string) bool {
	a, ok := parse(version)
	b, alsoOK := parse(than)
	if !ok || !alsoOK {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return a[i] > b[i]
		}
	}
	return false
}
