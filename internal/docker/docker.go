//go:build windows

// Package docker asks Docker Desktop for the names of its containers.
package docker

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"syscall"
	"time"

	"github.com/atreas/task-recorder/internal/winapi"
)

const (
	pipe        = `\\.\pipe\docker_engine`
	timeout     = 10 * time.Second
	largest     = 4 << 20
	shortLength = 12
)

// Names returns the names of the running containers by their short ID.
func Names() (map[string]string, error) {
	f, err := open(pipe)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if err := f.SetDeadline(time.Now().Add(timeout)); err != nil {
		return nil, err
	}
	return names(f)
}

func names(engine io.ReadWriter) (map[string]string, error) {
	if _, err := io.WriteString(engine, "GET /containers/json HTTP/1.0\r\nHost: docker\r\n\r\n"); err != nil {
		return nil, err
	}
	r, err := http.ReadResponse(bufio.NewReader(io.LimitReader(engine, largest)), nil)
	if err != nil {
		return nil, err
	}
	defer r.Body.Close()
	if r.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("docker answered %s", r.Status)
	}
	var containers []struct {
		ID    string `json:"Id"`
		Names []string
	}
	if err := json.NewDecoder(r.Body).Decode(&containers); err != nil {
		return nil, err
	}
	names := map[string]string{}
	for _, c := range containers {
		if len(c.ID) >= shortLength && len(c.Names) > 0 {
			names[c.ID[:shortLength]] = strings.TrimPrefix(c.Names[0], "/")
		}
	}
	return names, nil
}

// open connects to a pipe. Any program can make a pipe of that name before
// Docker does, so it is not allowed to act in this person's name.
func open(name string) (*os.File, error) {
	const (
		identifyNobody = 0x00100000 // SECURITY_SQOS_PRESENT | SECURITY_ANONYMOUS
		overlapped     = 0x40000000 // needed for the deadline
	)
	h, err := syscall.CreateFile(winapi.UTF16(name), syscall.GENERIC_READ|syscall.GENERIC_WRITE, 0, nil, syscall.OPEN_EXISTING, identifyNobody|overlapped, 0)
	if err != nil {
		return nil, err
	}
	return os.NewFile(uintptr(h), name), nil
}
