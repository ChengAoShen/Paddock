package acp

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// What the verbose log says of an agent process: its arguments, a long
// one (a prompt, a JSON setting) by its length only, and the names of the
// variables it was given, never their values.

func logArgs(args []string) []string {
	out := make([]string, len(args))
	for i, a := range args {
		if len(a) > 40 || strings.ContainsAny(a, " \n") {
			a = fmt.Sprintf("…(%d chars)", len(a))
		}
		out[i] = a
	}
	return out
}

func envNames(env []string) []string {
	out := make([]string, 0, len(env))
	for _, kv := range env {
		k, _, _ := strings.Cut(kv, "=")
		out = append(out, k)
	}
	return out
}

// timedServe is serve with the method and how long it took in the
// verbose log.
func (c *Client) timedServe(ctx context.Context, method string, params json.RawMessage) (any, error) {
	start := time.Now()
	out, err := c.serve(ctx, method, params)
	c.log.Debug("acp request from the agent", "method", method, "took", time.Since(start).Round(time.Millisecond), "err", err)
	return out, err
}
