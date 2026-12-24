//go:build windows

package main

import (
	"os"
	"runtime/debug"
)

// logFile is a log that starts again when it has become too large. The one
// before is kept. Package log only lets one goroutine write at a time.
type logFile struct {
	path string
	file *os.File
	size int64
}

const largestLog = 1 << 20

func openLog(path string) (*logFile, error) {
	l := &logFile{path: path}
	return l, l.open()
}

// open begins or goes on with the file. If this program crashes, the reason is
// written there too.
func (l *logFile) open() (err error) {
	if l.file, err = os.OpenFile(l.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600); err != nil {
		return err
	}
	if info, err := l.file.Stat(); err == nil {
		l.size = info.Size()
	}
	return debug.SetCrashOutput(l.file, debug.CrashOptions{})
}

func (l *logFile) Write(b []byte) (int, error) {
	if l.size >= largestLog {
		if err := l.startAgain(); err != nil {
			return 0, err
		}
	}
	n, err := l.file.Write(b)
	l.size += int64(n)
	return n, err
}

func (l *logFile) startAgain() error {
	debug.SetCrashOutput(nil, debug.CrashOptions{}) // Windows does not rename a file that is open
	l.file.Close()
	failed := os.Rename(l.path, l.path+".old")
	if err := l.open(); err != nil {
		return err
	}
	if failed != nil { // someone else has it open; go on with it for now
		l.size = 0
	}
	return nil
}
