//go:build windows

package main

import (
	"bytes"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/atreas/task-recorder/internal/nettrace"
	"github.com/atreas/task-recorder/internal/recorder"
	"github.com/atreas/task-recorder/internal/winapi"
)

// Windows shows network traffic by app to administrators only. Rather than
// running the whole recorder with those rights, a second copy of this program
// gets them, and does nothing but count: it writes no files, takes no
// commands, and ends when the recorder does.

// startTrace asks for permission and starts that copy.
func startTrace(dir string) bool {
	self, err := os.Executable()
	if err != nil {
		log.Printf("network trace: %v", err)
		return false
	}
	return winapi.RunElevated(self, "--trace-network", "--dir="+dir)
}

// traceNetwork is what the copy does.
func traceNetwork(dir string) error {
	c, err := recorder.ReadConnection(dir)
	if err != nil {
		return err
	}
	t, err := nettrace.Start()
	if err != nil {
		return err
	}
	defer t.Stop()
	client := &http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{Proxy: nil}}
	for range time.Tick(time.Second) {
		if !report(client, c, t.Take()) {
			return nil
		}
	}
	return nil
}

func report(client *http.Client, c recorder.Connection, counted map[uint32]uint64) bool {
	body, err := json.Marshal(counted)
	if err != nil {
		return false
	}
	q, err := http.NewRequest(http.MethodPost, "http://127.0.0.1:"+c.Port+"/api/network", bytes.NewReader(body))
	if err != nil {
		return false
	}
	q.Header.Set(recorder.KeyHeader, c.Key)
	answer, err := client.Do(q)
	if err != nil {
		return false
	}
	answer.Body.Close()
	return answer.StatusCode == http.StatusNoContent
}
