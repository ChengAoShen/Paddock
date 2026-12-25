package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"paddock/internal/pool"
	"paddock/internal/providers"
)

// Account state (cooldowns, usage windows, token counts) is saved to a file
// so a restart neither forgets a spent account nor zeroes the meters.
//
// It is saved by "<provider>/<account id>", and an account's id is who it
// is (providers.AccountID), so what was saved follows the person: an
// account that leaves the pool (signed out, its home signed in as someone
// else) keeps what was saved of it, and has it back when it returns.
// Before 0.0.7 ids were made of where a sign-in was; what was saved under
// such an id goes, on the first load, to the account signed in there now
// (providers.Account.Legacy), merged with what the same person had under
// another id: requests, tokens and costs, and the windows not renewed
// since, shown (with when they were read) until the first read replaces
// them; not a rest, since the person there may have changed (the vendor's
// windows are read again at once and a
// rest is learned again). Loading what was saved again changes nothing.

// savedState is what the gateway keeps of saved state beyond the
// accounts it has now.
type savedState struct {
	mu sync.Mutex
	// all is everything saved last, current accounts or not.
	all map[string]pool.Snapshot
	// left is what the last load gave no account: an account that comes
	// back while the gateway runs is given it (adopt).
	left map[string]pool.Snapshot
}

// accountsFile is beside the state file: who each agent's own sign-in
// was signed in as when last saved, to tell a change of person while
// Paddock was not running.
func accountsFile(statePath string) string {
	return filepath.Join(filepath.Dir(statePath), "accounts.json")
}

type accountsDoc struct {
	Own map[string]providers.OwnHome `json:"own,omitempty"`
}

// LoadState restores account state saved at path; a missing file is fine.
func (g *Gateway) LoadState(path string) error {
	g.sticky.open(stickiesFile(path))
	var doc accountsDoc
	if b, err := os.ReadFile(accountsFile(path)); err == nil {
		_ = json.Unmarshal(b, &doc)
	}
	for _, p := range g.provs() {
		if o, ok := p.(providers.OwnHomer); ok {
			if saved, ok := doc.Own[p.ID()]; ok {
				o.RestoreOwn(saved)
			}
		}
	}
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
	g.saved.mu.Lock()
	defer g.saved.mu.Unlock()
	g.saved.left = maps.Clone(saved)
	g.saved.all = saved
	g.claimLocked()
	return nil
}

// claimLocked gives the accounts the gateway has now what was saved of
// them and is left: under their id, and under the ids they had before
// 0.0.7. g.saved.mu is held.
func (g *Gateway) claimLocked() {
	if len(g.saved.left) == 0 {
		return
	}
	for _, p := range g.provs() {
		for _, a := range p.Accounts() {
			key := p.ID() + "/" + a.ID
			s, found := g.saved.left[key]
			delete(g.saved.left, key)
			for _, old := range a.Legacy() {
				k := p.ID() + "/" + old
				if l, ok := g.saved.left[k]; ok && k != key {
					s, found = mergeSnap(s, usageOnly(l)), true
					delete(g.saved.left, k)
					delete(g.saved.all, k)
				}
			}
			if found {
				a.State.Restore(mergeSnap(a.State.Snapshot(), s))
			}
		}
	}
}

// adopt gives an account that joined the pool since the last load (a
// person signed in again, an own login put back) what was saved of it.
func (g *Gateway) adopt() {
	g.saved.mu.Lock()
	defer g.saved.mu.Unlock()
	g.claimLocked()
}

// usageOnly is what of a snapshot saved under a home's id goes to the
// person signed in there now: the counts, and the windows not renewed
// since (shown as last read, Updated saying when, until the first read
// replaces them), not the rest. Without them an upgraded Hub showed no
// usage at all until its first five-minute read.
func usageOnly(s pool.Snapshot) pool.Snapshot {
	now := pool.Now()
	var ws map[string]pool.Window
	for k, w := range s.Windows {
		if !w.ResetAt.IsZero() && !w.ResetAt.After(now) {
			continue // renewed since: what it said is wrong now
		}
		if ws == nil {
			ws = map[string]pool.Window{}
		}
		ws[k] = w
	}
	if ws == nil {
		s.Updated = time.Time{} // nothing read of the person kept
	}
	s.RestUntil, s.RestWhy, s.Windows, s.QuotaError = time.Time{}, "", ws, ""
	return s
}

// mergeSnap is one account's two snapshots as one: counts added; the
// windows, rest and error of a, else of b.
func mergeSnap(a, b pool.Snapshot) pool.Snapshot {
	out := a
	out.Requests += b.Requests
	out.TokensIn += b.TokensIn
	out.TokensOut += b.TokensOut
	out.CostUSD += b.CostUSD
	if b.Updated.After(out.Updated) {
		out.Updated = b.Updated
	}
	if len(b.Models) > 0 {
		out.Models = maps.Clone(a.Models)
		if out.Models == nil {
			out.Models = map[string]pool.ModelUsage{}
		}
		for m, u := range b.Models {
			mu := out.Models[m]
			mu.Add(u)
			out.Models[m] = mu
		}
	}
	if len(out.Windows) == 0 {
		out.Windows = b.Windows
	}
	if b.RestUntil.After(out.RestUntil) {
		out.RestUntil, out.RestWhy = b.RestUntil, b.RestWhy
	}
	if out.QuotaError == "" {
		out.QuotaError = b.QuotaError
	}
	if out.Credits == nil {
		out.Credits = b.Credits
	}
	return out
}

// SaveState writes account state to path atomically, with what was saved
// of accounts not in the pool now.
func (g *Gateway) SaveState(path string) error { return g.saveState(path, false) }

// saveState is SaveState; quiet (the periodic save) keeps an account's
// saved read time when nothing else of it changed: a usage read that
// finds the same windows writes nothing (Paddock at rest writes nothing),
// and the last save, on the way out, writes the time of the last read.
func (g *Gateway) saveState(path string, quiet bool) error {
	g.saved.mu.Lock()
	g.claimLocked() // an account back since the last load
	out := maps.Clone(g.saved.all)
	if out == nil {
		out = map[string]pool.Snapshot{}
	}
	doc := accountsDoc{Own: map[string]providers.OwnHome{}}
	for _, p := range g.provs() {
		for _, a := range p.Accounts() {
			key := p.ID() + "/" + a.ID
			snap := a.State.Snapshot()
			if old, ok := g.saved.all[key]; quiet && ok && sameButRead(old, snap) {
				snap.Updated = old.Updated
			}
			out[key] = snap
		}
		if o, ok := p.(providers.OwnHomer); ok {
			if h, ok := o.OwnHome(); ok {
				doc.Own[p.ID()] = h
			}
		}
	}
	g.saved.all = out
	g.saved.mu.Unlock()
	if err := writeJSON(path, out); err != nil {
		return err
	}
	return writeJSON(accountsFile(path), doc)
}

// sameButRead: a and b differ in their read time at most.
func sameButRead(a, b pool.Snapshot) bool {
	a.Updated, b.Updated = time.Time{}, time.Time{}
	ja, err1 := json.Marshal(a)
	jb, err2 := json.Marshal(b)
	return err1 == nil && err2 == nil && bytes.Equal(ja, jb)
}

// writeJSON writes v to path when that changes it: the state is saved
// every 30 seconds, and at rest it is the same each time.
func writeJSON(path string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	if old, err := os.ReadFile(path); err == nil && bytes.Equal(old, b) {
		return nil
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

// unreadRetries are when an account not read yet is tried again after the
// start-up read, one after the other.
var unreadRetries = []time.Duration{15 * time.Second, 60 * time.Second}

// SaveEvery is how often Run saves the accounts' state (when it changed).
var SaveEvery = 30 * time.Second

// UsageEvery is how often Run reads every account's usage while someone
// looks at it (usagewhen.go; IdleUsageEvery when nobody does). The first
// read is at start, and the Quotas page asks for one when what it shows
// is older than this (POST /paddock/usage/refresh).
var UsageEvery = 5 * time.Minute

// unread: an account of a provider that can tell its usage has none read
// since the gateway started, nor saved from before.
func (g *Gateway) unread() bool {
	for _, p := range g.provs() {
		if _, ok := p.(Usage); !ok {
			continue
		}
		for _, a := range p.Accounts() {
			if s := a.State.Snapshot(); s.Updated.IsZero() || s.QuotaError != "" {
				return true
			}
		}
	}
	return false
}

// renewLag is how long after a window's renewal its usage is read: the
// vendor's count needs a moment to show it.
const renewLag = 5 * time.Second

// untilRenewal is how long until the next account's rest ends or used-up
// window renews (pool.State.Renews), plus renewLag; an hour when none.
func (g *Gateway) untilRenewal(now time.Time) time.Duration {
	next := g.nextRenewal(now)
	if next.IsZero() {
		return time.Hour
	}
	return next.Sub(now) + renewLag
}

// nextRenewal is when the next account's rest ends or used-up window
// renews; zero when none does.
func (g *Gateway) nextRenewal(now time.Time) time.Time {
	var next time.Time
	for _, p := range g.provs() {
		for _, a := range p.Accounts() {
			if t := a.State.Renews(now); !t.IsZero() && (next.IsZero() || t.Before(next)) {
				next = t
			}
		}
	}
	return next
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
	defer func() {
		if g.lend.store != nil {
			_ = g.lend.store.Flush() // what borrowing machines used, not yet written
		}
	}()
	if statePath != "" {
		g.OpenRouteLog(filepath.Join(filepath.Dir(statePath), "routes"))
		defer g.disk.close()
	}
	poll := func() { g.PollUsage(ctx) }
	poll()
	// An account the first read could not read (the network not up yet
	// at login, a sign-in being refreshed) is read again soon, not five
	// minutes later with the pages showing no usage meanwhile.
	retries := slices.Clone(unreadRetries)
	retry := time.NewTimer(time.Hour)
	retry.Stop() // set only for a retry (it fired an extra read at the hour)
	defer retry.Stop()
	next := func() {
		if len(retries) > 0 && g.unread() {
			retry.Reset(retries[0])
			retries = retries[1:]
		}
	}
	next()
	save := time.NewTicker(SaveEvery)
	signIns := time.NewTicker(signInEvery)
	defer signIns.Stop()
	usage := time.NewTimer(g.untilUsage(pool.Now()))
	warm := time.NewTimer(g.untilWarm(pool.Now(), time.Minute)) // warmup.go
	defer save.Stop()
	defer usage.Stop()
	defer warm.Stop()
	// When an account's rest ends or a used-up window renews, its usage
	// is read again at once (a little after, for the vendor to have it).
	renew := time.NewTimer(time.Hour)
	defer renew.Stop()
	for {
		renewing := !g.nextRenewal(pool.Now()).IsZero()
		renew.Reset(g.untilRenewal(pool.Now()))
		usage.Reset(g.untilUsage(pool.Now()))
		select {
		case <-retry.C:
			poll()
			next()
		case <-renew.C:
			if renewing { // not the hourly look when nothing waits
				poll()
			}
		case now := <-warm.C:
			g.WarmUp(ctx, now)
			warm.Reset(g.untilWarm(pool.Now(), warmRetry))
		case <-ctx.Done():
			if err := g.SaveState(statePath); err != nil {
				g.log.Warn("saving state failed", "err", err)
			}
			_ = g.sticky.save()
			g.Close()
			return
		case <-signIns.C:
			g.followSignIns()
		case <-save.C:
			if err := g.saveState(statePath, true); err != nil {
				g.log.Warn("saving state failed", "err", err)
			}
		case <-usage.C:
			if g.untilUsage(pool.Now()) == 0 {
				poll()
			}
		case <-g.uw.wakeC():
			// someone started looking: the timer is set again above
		}
	}
}
