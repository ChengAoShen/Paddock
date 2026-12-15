package sample

import (
	"context"
	"errors"
	"strings"
	"time"

	"paddock/app/client"
)

// MakeHub in the sample walks through the steps; a host whose name has
// "fail-<step>" in it (fail-upload, fail-start, fail-pair) fails there.
func (m *Mock) MakeHub(ctx context.Context, host, trust, password, name string, step func(client.HubStep)) (*client.HubMade, error) {
	if step == nil {
		step = func(client.HubStep) {}
	}
	pause := func() error {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(30 * time.Millisecond):
			return nil
		}
	}
	for _, s := range []string{"upload", "start", "pair"} {
		step(client.HubStep{Step: s, State: "running"})
		if err := pause(); err != nil {
			return nil, err
		}
		if strings.Contains(host, "fail-"+s) {
			msg := map[string]string{"upload": "upload Paddock: mkdir: Permission denied",
				"start": "the Hub did not start on linux/amd64 (port 3537): listen :3537: address already in use",
				"pair":  "paddock pair gave no pairing link"}[s]
			step(client.HubStep{Step: s, State: "failed", Error: msg})
			return nil, errors.New(msg)
		}
		step(client.HubStep{Step: s, State: "done"})
	}
	return &client.HubMade{Link: "paddock://pair?o=SAMPLE-" + strings.ReplaceAll(host, "@", "-"), Platform: "linux/amd64"}, nil
}
