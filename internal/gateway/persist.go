package gateway

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"time"

	"paddock/internal/pool"
)

// Account state (cooldowns, usage windows, token counts) is saved to a file
// so a restart neither forgets a spent account nor zeroes the meters.

// LoadState restores account state saved at path; a missing file is fine.
func (g *Gateway) LoadState(path string) error {
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	var saved map[string]pool.Snapshot
	if err := json.Unmarshal(b, &saved); err != nil {
		return err
	}
	for _, p := range g.provs() {
		for _, a := range p.Accounts() {
			if s, ok := saved[p.ID()+"/"+a.ID]; ok {
				a.State.Restore(s)
			}
		}
	}
	return nil
}

// SaveState writes account state to path atomically.
func (g *Gateway) SaveState(path string) error {
	out := map[string]pool.Snapshot{}
	for _, p := range g.provs() {
		for _, a := range p.Accounts() {
			out[p.ID()+"/"+a.ID] = a.State.Snapshot()
		}
	}
	b, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// Usage is implemented by providers that can ask how much of a plan is left.
type Usage interface {
	PollUsage(ctx context.Context) error
}

// Close ends what the providers keep running (the Claude provider's
// Claude Code runs, with their folders).
func (g *Gateway) Close() {
	for _, p := range g.provs() {
		if c, ok := p.(interface{ Close() }); ok {
			c.Close()
		}
	}
}

// Run keeps state saved and plan usage fresh until ctx ends, then saves once more.
func (g *Gateway) Run(ctx context.Context, statePath string) {
	poll := func() { g.PollUsage(ctx) }
	poll()
	save := time.NewTicker(30 * time.Second)
	usage := time.NewTicker(5 * time.Minute)
	warm := time.NewTicker(time.Minute)
	defer save.Stop()
	defer usage.Stop()
	defer warm.Stop()
	for {
		select {
		case now := <-warm.C:
			g.WarmUp(ctx, now)
		case <-ctx.Done():
			if err := g.SaveState(statePath); err != nil {
				g.log.Warn("saving state failed", "err", err)
			}
			g.Close()
			return
		case <-save.C:
			if err := g.SaveState(statePath); err != nil {
				g.log.Warn("saving state failed", "err", err)
			}
		case <-usage.C:
			poll()
		}
	}
}
