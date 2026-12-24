//go:build windows

package recorder

import (
	"log"
	"maps"
	"sync"
	"time"
)

// Some errors come back with every sample, or whenever something is tried
// again. The log gets the same one only once an hour.
var logged = struct {
	sync.Mutex
	at map[string]time.Time
}{at: map[string]time.Time{}}

func logError(what string, err error) {
	text := what + ": " + err.Error()
	now := time.Now()
	logged.Lock()
	maps.DeleteFunc(logged.at, func(_ string, at time.Time) bool { return now.Sub(at) >= time.Hour })
	_, known := logged.at[text]
	if !known {
		logged.at[text] = now
	}
	logged.Unlock()
	if !known {
		log.Print(text)
	}
}
