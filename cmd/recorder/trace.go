//go:build windows

package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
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
	return winapi.RunElevated(self, "--trace-network="+dir)
}

// traceNetwork is what the copy does.
func traceNetwork(dir string) error {
	const mostFailures = 5 // in a row; the recorder can be slow to answer
	c, err := recorder.ReadConnection(dir)
	if err != nil {
		return err
	}
	to := newReceiver(c)
	t, err := nettrace.Start("TaskRecorderNetwork")
	if err != nil {
		return errors.Join(err, to.report(recorder.NetworkReport{Error: err.Error()}))
	}
	second := time.NewTicker(time.Second)
	defer second.Stop()
	for failures := 0; failures < mostFailures; {
		select {
		case <-t.Ended():
			// No Stop: a newer copy may have replaced this trace with its own.
			return to.report(recorder.NetworkReport{Error: "another program has ended the network trace"})
		case <-second.C:
		}
		if to.report(recorder.NetworkReport{Bytes: t.Take()}) == nil {
			failures = 0
		} else {
			failures++
		}
	}
	t.Stop()
	return nil
}

// receiver is the recorder that wants to know.
type receiver struct {
	recorder.Connection
	client *http.Client
}

func newReceiver(c recorder.Connection) *receiver {
	const patience = 10 * time.Second
	return &receiver{c, &http.Client{Timeout: patience, Transport: &http.Transport{Proxy: nil}}}
}

func (to *receiver) report(r recorder.NetworkReport) error {
	body, err := json.Marshal(r)
	if err != nil {
		return err
	}
	q, err := http.NewRequest(http.MethodPost, fmt.Sprintf("http://127.0.0.1:%d/api/network", to.Port), bytes.NewReader(body))
	if err != nil {
		return err
	}
	q.Header.Set(recorder.KeyHeader, to.Key)
	answer, err := to.client.Do(q)
	if err != nil {
		return err
	}
	defer answer.Body.Close()
	if answer.StatusCode != http.StatusOK {
		return errors.New(answer.Status)
	}
	return nil
}
