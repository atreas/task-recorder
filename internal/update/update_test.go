//go:build windows

package update

import (
	"context"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

const program = "the setup program"

// github is a stand-in with one release.
type github struct {
	tag, setup, sums string
	asked            []string
}

func (g *github) ServeHTTP(w http.ResponseWriter, q *http.Request) {
	g.asked = append(g.asked, q.URL.Path)
	switch q.URL.Path {
	case "/releases/latest":
		http.Redirect(w, q, "/releases/tag/"+g.tag, http.StatusFound)
	case "/releases/download/" + g.tag + "/" + setupFile:
		http.Redirect(w, q, "/elsewhere", http.StatusFound) // like the real one
	case "/elsewhere":
		fmt.Fprint(w, g.setup)
	case "/releases/download/" + g.tag + "/" + sumsFile:
		fmt.Fprint(w, g.sums)
	default:
		http.NotFound(w, q)
	}
}

// newTest returns an updater of version 1.2.3, and what it has installed.
func newTest(t *testing.T, g *github) (u *Updater, installed *[]string) {
	server := httptest.NewServer(g)
	t.Cleanup(server.Close)
	installed = new([]string)
	never := func() bool { return false }
	return &Updater{
		Version: "1.2.3", Releases: server.URL + "/releases", Dir: t.TempDir(),
		On: func() bool { return true }, InUse: never,
		Install: func(setup, _ string, _ bool) error {
			b, err := os.ReadFile(setup)
			if err != nil {
				t.Error(err)
			}
			if os.WriteFile(setup, nil, 0o600) == nil || os.Remove(setup) == nil {
				t.Error("someone else could replace the setup program after it was checked")
			}
			*installed = append(*installed, string(b))
			return nil
		},
	}, installed
}

func release(tag string) *github {
	return &github{tag: tag, setup: program, sums: fmt.Sprintf("%064d  install.ps1\r\n%x  %s\r\n", 0, sha256.Sum256([]byte(program)), setupFile)}
}

func TestUpdate(t *testing.T) {
	damaged, large := release("v1.3.0"), release("v1.3.0")
	damaged.setup += "!"
	large.sums = strings.Repeat("x", largestSums+1)
	for name, c := range map[string]struct {
		from *github
		says string // the error, or nothing for an update
		none bool   // and no error either
	}{
		"newer":             {from: release("v1.3.0")},
		"the same":          {from: release("v1.2.3"), none: true},
		"older":             {from: release("v1.2.2"), none: true},
		"damaged":           {from: damaged, says: "does not match its checksum"},
		"too large":         {from: large, says: "too large"},
		"no release at all": {from: release(""), says: "the latest release is at"},
		"a strange tag":     {from: release("v1.3.0-beta"), says: "the latest release is at"},
	} {
		t.Run(name, func(t *testing.T) {
			u, installed := newTest(t, c.from)
			waiting, err := u.check(t.Context())
			if waiting != "" || (err != nil) != (c.says != "") || err != nil && !strings.Contains(err.Error(), c.says) {
				t.Errorf("waiting %q, %v", waiting, err)
			}
			if want := c.says == "" && !c.none; (len(*installed) == 1 && (*installed)[0] == program) != want {
				t.Errorf("installed %q", *installed)
			}
		})
	}
}

func TestTurnedOffItAsksNobody(t *testing.T) {
	g := release("v1.3.0")
	u, installed := newTest(t, g)
	u.On = func() bool { return false }
	if waiting, err := u.check(t.Context()); waiting != "" || err != nil || len(g.asked) != 0 || len(*installed) != 0 {
		t.Errorf("waiting %q, %v, asked for %v, installed %q", waiting, err, g.asked, *installed)
	}
}

func TestItWaitsWhileTheWindowIsOpen(t *testing.T) {
	u, installed := newTest(t, release("v1.3.0"))
	open := true
	u.InUse = func() bool { return open }
	if waiting, err := u.check(t.Context()); waiting != "1.3.0" || err != nil || len(*installed) != 0 {
		t.Errorf("waiting %q, %v, installed %q", waiting, err, *installed)
	}
	open = false
	if waiting, err := u.check(t.Context()); waiting != "" || err != nil || len(*installed) != 1 {
		t.Errorf("waiting %q, %v, installed %q", waiting, err, *installed)
	}
}

// direct asks a server without a network, for which the clock of a synctest
// would not wait.
type direct struct{ server http.Handler }

func (d direct) RoundTrip(q *http.Request) (*http.Response, error) {
	w := httptest.NewRecorder()
	d.server.ServeHTTP(w, q)
	answer := w.Result()
	answer.Request = q
	return answer, nil
}

func TestItInstallsAsSoonAsTheWindowIsClosed(t *testing.T) {
	u, installed := newTest(t, release("v1.3.0"))
	synctest.Test(t, func(t *testing.T) {
		var open atomic.Bool
		open.Store(true)
		u.InUse = open.Load
		u.web = direct{release("v1.3.0")}
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan struct{})
		go func() { u.Run(ctx); close(done) }()
		time.Sleep(afterStart + time.Hour)
		if u.Waiting() != "1.3.0" || len(*installed) != 0 {
			t.Errorf("waiting %q, installed %q", u.Waiting(), *installed)
		}
		open.Store(false)
		time.Sleep(2 * whileInUse)
		if u.Waiting() != "" || len(*installed) != 1 {
			t.Errorf("waiting %q, installed %q", u.Waiting(), *installed)
		}
		cancel()
		<-done
	})
}

// The recorder ends and starts again even if an update fails.
func TestAFailedUpdateIsNotRepeatedAllDay(t *testing.T) {
	g := release("v1.3.0")
	u, installed := newTest(t, g)
	check := func(want int) {
		t.Helper()
		if _, err := u.check(t.Context()); err != nil || len(*installed) != want {
			t.Errorf("%d updates, want %d, %v", len(*installed), want, err)
		}
	}
	check(1)
	check(1)
	if err := os.WriteFile(u.attemptFile(), fmt.Appendf(nil, `{"version":"1.3.0","at":%q}`, time.Now().Add(-betweenAttempts).Format(time.RFC3339)), 0o600); err != nil {
		t.Fatal(err)
	}
	check(2)
	*g = *release("v1.3.1") // probably has the fix
	check(3)
}

func TestAskedForItUpdatesInAnyCase(t *testing.T) {
	g := release("v1.3.0")
	u, installed := newTest(t, g)
	u.On, u.InUse = func() bool { return false }, func() bool { return true }
	if newer, err := u.Look(t.Context()); newer != "1.3.0" || err != nil || u.Waiting() != "" {
		t.Errorf("found %q, %v, waiting %q", newer, err, u.Waiting())
	}
	for i := range 2 { // also if it has failed before
		if err := u.Now(t.Context()); err != nil || len(*installed) != i+1 {
			t.Errorf("%v, installed %q", err, *installed)
		}
	}
	*g = *release("v1.2.3")
	if newer, err := u.Look(t.Context()); newer != "" || err != nil {
		t.Errorf("found %q, %v", newer, err)
	}
	if err := u.Now(t.Context()); err == nil || len(*installed) != 2 {
		t.Errorf("%v, installed %q", err, *installed)
	}
}

func TestOnlyWhatWillBeInstalledIsWaiting(t *testing.T) {
	u, _ := newTest(t, release("v1.3.0"))
	on := true
	u.On, u.InUse = func() bool { return on }, func() bool { return true }
	look := func(want string) {
		t.Helper()
		if newer, err := u.Look(t.Context()); newer != "1.3.0" || err != nil || u.Waiting() != want {
			t.Errorf("found %q, %v, waiting %q, want %q", newer, err, u.Waiting(), want)
		}
	}
	look("1.3.0")
	on = false
	if u.Waiting() != "" {
		t.Error("it waits although updates are off")
	}
	on = true
	if err := u.attempt("1.3.0"); err != nil {
		t.Fatal(err)
	}
	look("")
}

func TestItCleansUp(t *testing.T) {
	u, _ := newTest(t, release("v1.3.0"))
	for range 2 {
		if _, err := u.check(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Stat(filepath.Join(u.Dir, "update")); !os.IsNotExist(err) {
		t.Errorf("the download is still there: %v", err)
	}
}

func TestRunEnds(t *testing.T) {
	u, _ := newTest(t, release("v1.3.0"))
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	u.Run(ctx)
}

func TestNewer(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{"1.10.0", "1.9.9", true},
		{"2.0.0", "1.9.9", true},
		{"1.9.9", "2.0.0", false},
		{"1.2.3", "1.2.3", false},
		{"1.2", "1.1.0", false},
		{"", "1.1.0", false},
	} {
		if newer(c.a, c.b) != c.want {
			t.Errorf("%q newer than %q: %v", c.a, c.b, !c.want)
		}
	}
}
