package client

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

type hintErr string

func (e hintErr) Error() string     { return "unreachable" }
func (e hintErr) RelayHint() string { return string(e) }

func TestUnreachableNotice(t *testing.T) {
	wrapped := func(h string) error { return fmt.Errorf("get: %w", hintErr(h)) }
	cases := []struct {
		err  error
		want string
	}{
		{nil, unreachableHub("Studio")},
		{errors.New("boom"), unreachableHub("Studio")},
		{wrapped("offline"), "offline"},
		{wrapped("hub-away"), "pair again"},
		{wrapped("repair"), "pair this device"},
		{wrapped("later"), unreachableHub("Studio")},
	}
	for _, c := range cases {
		got := unreachableNotice("Studio", c.err)
		if Lang() == "zh" {
			if got == "" || !strings.Contains(got, "Studio") {
				t.Errorf("%v: %q", c.err, got)
			}
			continue
		}
		if !strings.Contains(got, c.want) || !strings.Contains(got, "Studio") {
			t.Errorf("%v: %q, want %q in it", c.err, got, c.want)
		}
	}
}
