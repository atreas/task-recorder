//go:build windows

package recorder

import (
	"log"
	"maps"
	"strings"
	"sync"
	"time"
)

// Some errors come back with every sample, or whenever something is tried
// again. The log gets the same one only once an hour, even if the numbers in it
// differ, such as those in the name of a file.
var logged = struct {
	sync.Mutex
	at map[string]time.Time
}{at: map[string]time.Time{}}

func logError(what string, err error) {
	text := what + ": " + err.Error()
	key := strings.Map(func(c rune) rune {
		if '0' <= c && c <= '9' {
			return -1
		}
		return c
	}, text)
	now := time.Now()
	logged.Lock()
	maps.DeleteFunc(logged.at, func(_ string, at time.Time) bool { return now.Sub(at) >= time.Hour })
	_, known := logged.at[key]
	if !known {
		logged.at[key] = now
	}
	logged.Unlock()
	if !known {
		log.Print(text)
	}
}
