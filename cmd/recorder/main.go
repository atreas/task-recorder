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
	dir        string
	background bool
	demo       bool
	until      int
	trace      bool
	icon       string
}

func parse(args []string) (o options, err error) {
	f := flag.NewFlagSet(appName, flag.ContinueOnError)
	f.StringVar(&o.dir, "dir", filepath.Join(os.Getenv("LOCALAPPDATA"), folderName), "`folder` for history and settings")
	f.BoolVar(&o.background, "background", false, "do not open the window")
	f.BoolVar(&o.demo, "demo", false, "record a made-up PC; needs --dir and --until")
	f.IntVar(&o.until, "until", 0, "stop when the process with this `PID` ends")
	f.BoolVar(&o.trace, "trace-network", false, "only report network traffic by app to the recorder that uses --dir; needs administrator rights")
	f.StringVar(&o.icon, "write-icon", "", "write the program's icon to `file` and stop; used by the build")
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
	case o.trace:
		err = traceNetwork(o.dir)
	default:
		err = record(o)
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

func record(o options) error {
	if err := os.MkdirAll(o.dir, 0o700); err != nil {
		return err
	}
	if !winapi.OnlyInstance(instanceName(o.dir)) { // it runs already
		if !o.background {
			openWindow()
		}
		return nil
	}
	saveMemory()
	if err := logTo(filepath.Join(o.dir, "recorder.log")); err != nil {
		return err
	}
	if o.demo {
		return runDemo(o)
	}
	winapi.AboveNormalPriority()
	return run(o)
}

// instanceName is the same for everyone who uses the same folder.
func instanceName(dir string) string {
	h := fnv.New64a()
	h.Write([]byte(strings.ToLower(filepath.Clean(dir))))
	return fmt.Sprintf("TaskRecorder-%x", h.Sum64())
}

// saveMemory trades a little work for a smaller program. Reading a long time
// from the history needs a lot for a moment, so there is a limit as well.
func saveMemory() {
	const percent, limit = 40, 256 << 20
	debug.SetGCPercent(percent)
	debug.SetMemoryLimit(limit)
}

func logTo(path string) error {
	const largest = 1 << 20
	if info, err := os.Stat(path); err == nil && info.Size() > largest {
		if err := os.Rename(path, path+".old"); err != nil {
			return err
		}
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	log.SetOutput(f)
	return debug.SetCrashOutput(f, debug.CrashOptions{})
}

func run(o options) error {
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
	r, err := recorder.New(recorder.Config{
		Dir: o.dir, Windows: winsample.New(), Startup: startup, Containers: docker.Names,
		Show: icon.Show, Warn: icon.Warn,
		TraceNetwork: func() bool { return startTrace(o.dir) },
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
	if !o.background {
		openWindow()
	}
	icon.Run()
	close(stop)
	stopServing()
	r.Close()
	log.Print("stopped")
	return nil
}

// runDemo records a made-up PC for a window that has started this program.
func runDemo(o options) error {
	window, err := os.FindProcess(o.until)
	if err != nil {
		return fmt.Errorf("the demo needs the window: %w", err)
	}
	w := demo.NewWorld(time.Now())
	r, err := recorder.New(recorder.Config{Dir: o.dir, Windows: w, Startup: &demo.Startup{}, Containers: demo.Containers})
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
