//go:build windows

package recorder

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"time"
)

// KeyHeader carries the key that proves that a request comes from a program of
// the same person.
const KeyHeader = "X-Task-Recorder"

// Connection is how our own programs find the API. It lies in a file that only
// this person can read, and is new each time the recorder starts.
type Connection struct {
	PID  int    `json:"pid"` // of the recorder; if it does not run, the rest is left over from a crash
	Port int    `json:"port"`
	Key  string `json:"key"`
}

const connectionFile = "connect.json"

// ReadConnection returns the connection of the recorder that uses dir.
func ReadConnection(dir string) (c Connection, err error) {
	b, err := os.ReadFile(filepath.Join(dir, connectionFile))
	if err == nil {
		err = json.Unmarshal(b, &c)
	}
	return c, err
}

// Serve answers the window until stop is called.
func (r *Recorder) Serve() (stop func(), err error) {
	l, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		return nil, err
	}
	key := rand.Text()
	c, err := json.Marshal(Connection{PID: os.Getpid(), Port: l.Addr().(*net.TCPAddr).Port, Key: key})
	path := filepath.Join(r.cfg.Dir, connectionFile)
	if err == nil {
		err = replaceFile(path, c)
	}
	if err != nil {
		return nil, errors.Join(err, l.Close())
	}
	server := &http.Server{
		Handler:           onlyWithKey(l.Addr().String(), key, r.routes()),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		IdleTimeout:       time.Minute,
		MaxHeaderBytes:    16 << 10,
	}
	go func() {
		if err := server.Serve(l); !errors.Is(err, http.ErrServerClosed) {
			logError("api", err)
		}
	}()
	return func() {
		if err := errors.Join(server.Close(), os.Remove(path)); err != nil {
			logError("api", err)
		}
	}, nil
}

// onlyWithKey lets in only who knows the key. Command lines are private: other
// people on this PC cannot read the file with the key, and web pages can
// neither read it nor send the header. The check of Host stops a page whose
// domain name points to this address.
func onlyWithKey(host, key string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		if q.Host != host || subtle.ConstantTimeCompare([]byte(q.Header.Get(KeyHeader)), []byte(key)) != 1 {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		next.ServeHTTP(w, q)
	})
}

func (r *Recorder) routes() http.Handler {
	m := http.NewServeMux()
	m.HandleFunc("GET /api/table", r.serveTable)
	m.HandleFunc("GET /api/members", r.serveMembers)
	m.HandleFunc("GET /api/live", r.serveLive)
	m.HandleFunc("GET /api/threads", r.serveThreads)
	m.HandleFunc("GET /api/status", r.serveStatus)
	m.HandleFunc("POST /api/settings", r.serveSettings)
	m.HandleFunc("POST /api/clear", r.serveClear)
	m.HandleFunc("POST /api/stop", r.serveStop)
	m.HandleFunc("POST /api/tune", r.serveTune)
	m.HandleFunc("POST /api/update", r.serveUpdate)
	m.HandleFunc("POST /api/trace", r.serveTrace)
	m.HandleFunc("POST /api/network", r.serveNetwork)
	return m
}

func reply(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(v); err != nil {
		logError("api", err) // the window went away
	}
}

// accept reads a small JSON body, or answers that it is wrong.
func accept(w http.ResponseWriter, q *http.Request, v any) bool {
	const largest = 1 << 20
	if err := json.NewDecoder(http.MaxBytesReader(w, q.Body, largest)).Decode(v); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return false
	}
	return true
}

// acceptSpan reads the time that is asked for, or answers that it would take
// too much memory.
func acceptSpan(w http.ResponseWriter, q *http.Request) (s span, ok bool) {
	const day = 86_400_000
	from, err1 := strconv.ParseInt(q.FormValue("from"), 10, 64)
	step, err2 := strconv.ParseInt(q.FormValue("step"), 10, 64)
	steps, err3 := strconv.Atoi(q.FormValue("steps"))
	ok = errors.Join(err1, err2, err3) == nil && from > 0 && step >= 1000 && step <= day && steps > 0 && steps <= 1000
	if !ok {
		http.Error(w, "bad range", http.StatusBadRequest)
	}
	return span{from, step, steps}, ok
}

func (r *Recorder) serveTable(w http.ResponseWriter, q *http.Request) {
	if s, ok := acceptSpan(w, q); ok {
		reply(w, r.view(s, mode(q.FormValue("mode"))))
	}
}

func (r *Recorder) serveMembers(w http.ResponseWriter, q *http.Request) {
	if s, ok := acceptSpan(w, q); ok {
		reply(w, r.members(s, mode(q.FormValue("mode")), q.FormValue("group")))
	}
}

func (r *Recorder) serveLive(w http.ResponseWriter, q *http.Request) {
	after, _ := strconv.ParseInt(q.FormValue("after"), 10, 64) // 0 is any
	x, err := r.live(q.Context(), liveRequest{
		after: after, mode: mode(q.FormValue("mode")),
		group: q.FormValue("group"), process: q.FormValue("process"), threads: q.FormValue("threads") != "",
	})
	if err != nil {
		http.Error(w, err.Error(), http.StatusGatewayTimeout)
		return
	}
	reply(w, x)
}

// serveThreads answers with the last minute of each thread. What comes after it
// is in the live ticks.
func (r *Recorder) serveThreads(w http.ResponseWriter, _ *http.Request) {
	r.mu.Lock()
	ticks := append([]threadTick{}, r.threads...) // never null
	r.mu.Unlock()
	reply(w, ticks)
}

// status is everything the window shows besides the table and the graph.
type status struct {
	Distros   []string `json:"distros"` // whose agent reports
	WSLUp     bool     `json:"wslUp"`
	Events    []Event  `json:"events"`
	Settings  Settings `json:"settings"`
	Autostart bool     `json:"autostart"`
	Version   string   `json:"version"`
	Updates   *bool    `json:"updates"` // null if this copy cannot be updated
	Waiting   string   `json:"waiting"` // the version that is installed once the window is closed, or ""
	Traced    bool     `json:"traced"`
	Bytes     int64    `json:"bytes"`
	Oldest    int64    `json:"oldest"`
}

func (r *Recorder) serveStatus(w http.ResponseWriter, _ *http.Request) {
	s := status{Distros: []string{}, Events: []Event{}, Autostart: r.cfg.Startup.On(), Version: r.cfg.Version}
	if r.cfg.Updates != nil {
		on := r.cfg.Updates.On()
		s.Updates, s.Waiting = &on, r.cfg.Updates.Waiting()
	}
	s.Bytes, s.Oldest = r.store.Usage()
	r.mu.Lock()
	s.WSLUp, s.Settings, s.Traced = r.vmUp, r.settings, r.cfg.TraceNetwork == nil || time.Now().Before(r.tracedUntil)
	for name := range r.distros {
		s.Distros = append(s.Distros, name)
	}
	for _, e := range r.events.list {
		if !e.Cleared {
			s.Events = append(s.Events, r.names.current(*e))
		}
	}
	r.mu.Unlock()
	reply(w, s)
}

// serveClear hides the events that the person has seen.
func (r *Recorder) serveClear(w http.ResponseWriter, q *http.Request) {
	var in struct {
		Until int64 `json:"until"` // Unix ms
	}
	if !accept(w, q, &in) {
		return
	}
	r.mu.Lock()
	r.events.clear(in.Until)
	r.mu.Unlock()
	if err := r.save(); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	reply(w, struct{}{})
}

func (r *Recorder) serveSettings(w http.ResponseWriter, q *http.Request) {
	var in struct {
		Settings  *Settings `json:"settings"`
		Autostart *bool     `json:"autostart"`
		Updates   *bool     `json:"updates"`
	}
	if !accept(w, q, &in) {
		return
	}
	if in.Settings != nil {
		if err := in.Settings.check(); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
	}
	if in.Updates != nil && r.cfg.Updates == nil {
		http.Error(w, "this copy cannot update itself", http.StatusBadRequest)
		return
	}
	for _, c := range []struct {
		choice *bool
		of     Switch
	}{{in.Autostart, r.cfg.Startup}, {in.Updates, r.cfg.Updates}} {
		if c.choice == nil {
			continue
		}
		if err := c.of.Set(*c.choice); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
	}
	if in.Settings != nil {
		if err := r.change(*in.Settings); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
	}
	reply(w, struct{}{})
}

// serveUpdate looks for a new release, and installs it if the person wants that
// now. By then, the setup program is about to end this one and its window.
func (r *Recorder) serveUpdate(w http.ResponseWriter, q *http.Request) {
	const patience = 10 * time.Minute // it may have to be downloaded
	var in struct {
		Install bool `json:"install"`
	}
	if !accept(w, q, &in) {
		return
	}
	if r.cfg.Updates == nil {
		http.Error(w, "this copy cannot update itself", http.StatusBadRequest)
		return
	}
	// The request loses its own context after ReadTimeout.
	ctx, cancel := context.WithTimeout(context.Background(), patience)
	defer cancel()
	var out struct {
		Newer string `json:"newer"` // or "" if this is the latest
	}
	var err error
	if in.Install {
		err = r.cfg.Updates.Install(ctx)
	} else {
		out.Newer, err = r.cfg.Updates.Look(ctx)
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	reply(w, out)
}

func (r *Recorder) change(s Settings) error {
	r.mu.Lock()
	r.settings = s
	for _, d := range r.distros {
		d.commands.Send(guardCommand(r.settings))
	}
	r.mu.Unlock()
	return r.save()
}

// serveTrace asks Windows, and so the person, for permission to see network
// traffic by app.
func (r *Recorder) serveTrace(w http.ResponseWriter, _ *http.Request) {
	if err := r.traceNetwork(); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	reply(w, struct{}{})
}

// traceNetwork starts the network trace, which is a program of its own, and
// returns when the first report has come. The request that asked for it has
// lost its context by then, because people take longer to agree than
// ReadTimeout.
func (r *Recorder) traceNetwork() error {
	const patience = 15 * time.Second
	traced := func() bool { return time.Now().Before(r.tracedUntil) }
	r.mu.Lock()
	running := traced()
	r.traceError = ""
	r.mu.Unlock()
	if running {
		return nil
	}
	if r.cfg.TraceNetwork == nil || !r.cfg.TraceNetwork() {
		return errors.New("permission was not granted")
	}
	ctx, cancel := context.WithTimeoutCause(context.Background(), patience, errors.New("the network trace did not start"))
	defer cancel()
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := r.await(ctx, func() bool { return traced() || r.traceError != "" }); err != nil {
		return err
	}
	if r.traceError != "" {
		return errors.New(r.traceError)
	}
	return nil
}

// NetworkReport is what the network trace sends every second. Its traffic
// counts in the next sample.
type NetworkReport struct {
	Bytes map[uint32]uint64 `json:"bytes"` // by PID
	Error string            `json:"error"` // why it cannot go on, or ""
}

func (r *Recorder) serveNetwork(w http.ResponseWriter, q *http.Request) {
	var in NetworkReport
	if !accept(w, q, &in) {
		return
	}
	if in.Error != "" {
		logError("network trace", errors.New(in.Error))
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.traceError = in.Error; in.Error != "" {
		r.tracedUntil = time.Time{}
		return
	}
	r.tracedUntil = time.Now().Add(attention)
	r.cfg.Windows.AddNetwork(in.Bytes)
}
