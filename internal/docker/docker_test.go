//go:build windows

package docker

import (
	"io"
	"maps"
	"strings"
	"testing"
)

type engine struct{ io.Reader }

func (engine) Write(b []byte) (int, error) { return len(b), nil }

func TestNames(t *testing.T) {
	answer := "HTTP/1.0 200 OK\r\n\r\n" + `[{"Id":"0123456789abcdef0123","Names":["/shop-db"]},{"Id":"short","Names":["/x"]},{"Id":"fedcba98765432100000","Names":[]}]`
	got, err := names(engine{strings.NewReader(answer)})
	if want := map[string]string{"0123456789ab": "shop-db"}; err != nil || !maps.Equal(got, want) {
		t.Errorf("got %v, %v", got, err)
	}
	for _, bad := range []string{"", "HTTP/1.0 500 Oops\r\n\r\n[]", "HTTP/1.0 200 OK\r\n\r\n{"} {
		if got, err := names(engine{strings.NewReader(bad)}); err == nil {
			t.Errorf("%q gave %v", bad, got)
		}
	}
}
