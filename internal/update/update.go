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
	"time"

	"github.com/atreas/task-recorder/internal/winapi"
)

const (
	setupFile = "TaskRecorder-Setup.exe"
	sumsFile  = "SHA256SUMS.txt"

	afterStart = time.Minute // or it would add to the load of signing in
	usually    = 6 * time.Hour
	afterError = 30 * time.Minute // often there is no connection yet
	whileInUse = 10 * time.Minute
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
	// Install starts the setup program, which ends this one.
	Install func(setup, log string) error
}

// Run looks for updates until ctx ends.
func (u *Updater) Run(ctx context.Context) {
	last := ""
	for pause := afterStart; ; {
		select {
		case <-time.After(pause):
		case <-ctx.Done():
			return
		}
		waiting, err := u.check(ctx)
		switch {
		case err != nil:
			pause = afterError
		case waiting:
			pause = whileInUse
		default:
			pause = usually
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

// check installs the latest release if it is newer. It returns true if that
// has to wait because the program is in use.
func (u *Updater) check(ctx context.Context) (waiting bool, err error) {
	folder := filepath.Join(u.Dir, "update")
	if err := os.RemoveAll(folder); err != nil { // what the last update has left
		return false, err
	}
	if !u.On() {
		return false, nil
	}
	latest, err := u.latest(ctx)
	if err != nil {
		return false, err
	}
	if !newer(latest, u.Version) || u.attempted(latest) {
		return false, nil
	}
	if u.InUse() {
		return true, nil
	}
	if err := os.Mkdir(folder, 0o700); err != nil {
		return false, err
	}
	setup, err := u.download(ctx, latest, folder)
	if err != nil {
		return false, err
	}
	defer setup.Close() // until it runs, nobody can replace it
	if !u.On() {
		return false, nil
	}
	if u.InUse() {
		return true, nil
	}
	if err := u.attempt(latest); err != nil {
		return false, err
	}
	log.Printf("updating from %s to %s", u.Version, latest)
	return false, u.Install(setup.Name(), filepath.Join(u.Dir, "update.log"))
}

// latest returns the version of the latest release. The page about it has an
// address that ends in its tag.
func (u *Updater) latest(ctx context.Context) (string, error) {
	stay := &http.Client{Timeout: time.Minute, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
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
func (u *Updater) download(ctx context.Context, version, folder string) (setup *os.File, err error) {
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
	client := &http.Client{Timeout: patience, CheckRedirect: func(next *http.Request, before []*http.Request) error {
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
