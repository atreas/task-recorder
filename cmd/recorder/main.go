//go:build windows

// Command recorder is TaskRecorderBackground.exe. It records what every
// process on this PC and inside WSL uses, shows the load in the notification
// area, and serves the window, TaskRecorder.exe.
package main

import (
	"flag"
	"fmt"
	"hash/fnv"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"strings"
	"time"

	"github.com/atreas/task-recorder/internal/demo"
	"github.com/atreas/task-recorder/internal/docker"
	"github.com/atreas/task-recorder/internal/recorder"
	"github.com/atreas/task-recorder/internal/tray"
	"github.com/atreas/task-recorder/internal/winapi"
	"github.com/atreas/task-recorder/internal/winsample"
)

const (
	appName    = "Task Recorder"
	folderName = "TaskRecorder"
	windowFile = "TaskRecorder.exe"
)

type options struct {
	background bool
	demo       string
	until      int
	trace      string
	icon       string
}

func parse(args []string) (o options, err error) {
	f := flag.NewFlagSet(appName, flag.ContinueOnError)
	f.BoolVar(&o.background, "background", false, "do not open the window")
	f.StringVar(&o.demo, "demo", "", "record a made-up PC, with history and settings in this `folder`; needs --until")
	f.IntVar(&o.until, "until", 0, "end the demo when the process with this `PID` ends")
	f.StringVar(&o.trace, "trace-network", "", "only report network traffic by app, to the recorder that uses this `folder`; needs administrator rights")
	f.StringVar(&o.icon, "write-icon", "", "only write the program's icon to this `file`; used by the build")
	return o, f.Parse(args)
}

func main() {
	o, err := parse(os.Args[1:])
	if err != nil {
		os.Exit(2)
	}
	switch {
	case o.icon != "":
		err = writeIcon(o.icon)
	case o.trace != "":
		err = traceNetwork(o.trace)
	case o.demo != "":
		err = runDemo(o.demo, o.until)
	default:
		err = run(o.background)
	}
	if err != nil {
		log.Print(err)
		os.Exit(1)
	}
}

func writeIcon(path string) error {
	b, err := tray.AppIcon()
	if err != nil {
		return err
	}
	return os.WriteFile(path, b, 0o600)
}

func run(background bool) error {
	base, err := os.UserCacheDir() // %LOCALAPPDATA%
	if err != nil {
		return err
	}
	dir := filepath.Join(base, folderName)
	if first, err := prepare(dir); !first || err != nil {
		if err == nil && !background { // it runs already
			openWindow()
		}
		return err
	}
	winapi.AboveNormalPriority()
	startup := winapi.Startup{Name: folderName, Args: "--background"}
	var r *recorder.Recorder
	icon := tray.New(appName, tray.Actions{
		Open:     openWindow,
		StartsOn: startup.On,
		SetStartup: func(on bool) {
			if err := startup.Set(on); err != nil {
				log.Printf("start at sign-in: %v", err)
			}
		},
		End: func() { r.Close() },
	})
	r, err = recorder.New(recorder.Config{
		Dir: dir, Windows: winsample.New(), Startup: startup, Containers: docker.Names,
		Show: icon.Show, Warn: icon.Warn,
		TraceNetwork: func() bool { return startTrace(dir) },
	})
	if err != nil {
		return err
	}
	stopServing, err := r.Serve()
	if err != nil {
		return err
	}
	log.Print("started")
	stop := make(chan struct{})
	go r.Run(stop)
	go r.WatchWSL(stop)
	go r.WatchSessions(stop)
	if !background {
		openWindow()
	}
	icon.Run()
	close(stop)
	stopServing()
	r.Close()
	log.Print("stopped")
	return nil
}

// prepare sets up a folder for one recorder, and the process for a long life.
// It returns false if another recorder uses the folder.
func prepare(dir string) (first bool, err error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return false, err
	}
	if !winapi.OnlyInstance(instanceName(dir)) {
		return false, nil
	}
	// A little more work for a smaller program. Reading a long time from the
	// history needs a lot for a moment, so there is a limit as well.
	const percent, limit = 40, 256 << 20
	debug.SetGCPercent(percent)
	debug.SetMemoryLimit(limit)

	l, err := openLog(filepath.Join(dir, "recorder.log"))
	if err != nil {
		return false, err
	}
	log.SetOutput(l)
	return true, nil
}

// instanceName is the same for everyone who uses the same folder.
func instanceName(dir string) string {
	h := fnv.New64a()
	h.Write([]byte(strings.ToLower(filepath.Clean(dir))))
	return fmt.Sprintf("TaskRecorder-%x", h.Sum64())
}

// runDemo records a made-up PC for the window that has started this program.
func runDemo(dir string, until int) error {
	window, err := os.FindProcess(until)
	if err != nil {
		return fmt.Errorf("the demo needs the window: %w", err)
	}
	if first, err := prepare(dir); !first || err != nil {
		return err
	}
	w := demo.NewWorld(time.Now())
	r, err := recorder.New(recorder.Config{Dir: dir, Windows: w, Startup: &demo.Startup{}, Containers: demo.Containers})
	if err != nil {
		return err
	}
	defer r.Close()
	stopServing, err := r.Serve()
	if err != nil {
		return err
	}
	defer stopServing()
	stop := make(chan struct{})
	go demo.Run(r, w, stop)
	_, err = window.Wait()
	close(stop)
	return err
}

// openWindow starts the window, which brings itself to the front if it is
// open already.
func openWindow() {
	self, err := os.Executable()
	if err == nil {
		c := exec.Command(filepath.Join(filepath.Dir(self), windowFile))
		if err = c.Start(); err == nil {
			err = c.Process.Release()
		}
	}
	if err != nil {
		log.Printf("window: %v", err)
	}
}
