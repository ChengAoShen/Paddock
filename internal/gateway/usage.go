package gateway

import (
	"encoding/json"
	"net/http"
	"slices"
	"sync"
	"time"

	"paddock/internal/pool"
	"paddock/internal/providers"
)

// What each Paddock session used of each pool account: every request
// served is kept (a week and a day, the longest plan window), so a
// session's share of an account's window can be told: the session's part
// of what the account served since the window began, times how full the
// window is. It is an estimate: the account's own use outside Paddock
// (its owner's direct sessions) fills the window too, and is not seen.

// ledgerRow is one request served.
type ledgerRow struct {
	at                  time.Time
	session             string
	provider, account   string
	label               string
	tokensIn, tokensOut int64
	// the parts of tokensIn read from the prompt cache and written to it
	cacheRead, cacheWrite int64
	cost                  float64
}

const (
	ledgerKeep = 8 * 24 * time.Hour
	ledgerMax  = 50000
)

type ledger struct {
	mu   sync.Mutex
	rows []ledgerRow
}

func (l *ledger) add(r ledgerRow) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.rows = append(l.rows, r)
	if len(l.rows) > ledgerMax || (len(l.rows) > 0 && r.at.Sub(l.rows[0].at) > ledgerKeep) {
		cut := 0
		for cut < len(l.rows) && (len(l.rows)-cut > ledgerMax || r.at.Sub(l.rows[cut].at) > ledgerKeep) {
			cut++
		}
		l.rows = slices.Clone(l.rows[cut:])
	}
}

func (l *ledger) snapshot() []ledgerRow {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.rows)
}

// SessionUsage is what one Paddock session used of the pool.
type SessionUsage struct {
	Session  string                `json:"session"`
	Accounts []SessionAccountUsage `json:"accounts"`
	// Masked is how many secrets privacy masking kept from the vendors
	// in the session's requests (each once, however often it was sent).
	Masked int `json:"masked,omitempty"`
}

// SessionAccountUsage is what a session used of one account.
type SessionAccountUsage struct {
	Provider     string `json:"provider"`
	Account      string `json:"account"` // the account's id
	Label        string `json:"label"`
	Requests     int    `json:"requests"`
	InputTokens  int64  `json:"input_tokens"`
	OutputTokens int64  `json:"output_tokens"`
	// the parts of InputTokens read from the prompt cache and written to it
	CacheReadTokens  int64     `json:"cache_read_tokens,omitempty"`
	CacheWriteTokens int64     `json:"cache_write_tokens,omitempty"`
	CostUSD          float64   `json:"cost_usd,omitempty"`
	LastUsed         time.Time `json:"last_used"`
	// Windows are the session's estimated share of each of the account's
	// windows now.
	Windows []WindowShare `json:"windows,omitempty"`
}

// WindowShare is a session's share of one window of an account.
type WindowShare struct {
	Name  string `json:"name"` // five_hour, seven_day, seven_day_opus, primary...
	Kind  string `json:"kind,omitempty"`
	Model string `json:"model,omitempty"`
	// Used is how full the window is; Share the part of it the session's
	// requests used (percent of the whole window, so Share ≤ Used).
	Used    float64   `json:"used_percent"`
	Share   float64   `json:"share_percent"`
	ResetAt time.Time `json:"reset_at,omitzero"`
}

// SessionsUsage is what every session in the ledger used, by session; with
// only set, that session's alone.
func (g *Gateway) SessionsUsage(only string) []SessionUsage {
	rows := g.ledger.snapshot()
	type key struct{ session, provider, account string }
	per := map[key]*SessionAccountUsage{}
	var order []key
	for _, r := range rows {
		if r.session == "" || (only != "" && r.session != only) {
			continue
		}
		k := key{r.session, r.provider, r.account}
		u := per[k]
		if u == nil {
			u = &SessionAccountUsage{Provider: r.provider, Account: r.account, Label: r.label}
			per[k] = u
			order = append(order, k)
		}
		u.Requests++
		u.InputTokens += r.tokensIn
		u.OutputTokens += r.tokensOut
		u.CacheReadTokens += r.cacheRead
		u.CacheWriteTokens += r.cacheWrite
		u.CostUSD += r.cost
		u.LastUsed = r.at
		u.Label = r.label
	}
	now := pool.Now()
	var out []SessionUsage
	idx := map[string]int{}
	for _, k := range order {
		u := per[k]
		if a := g.account(k.provider, k.account); a != nil {
			snap := a.State.Snapshot()
			names := make([]string, 0, len(snap.Windows))
			for n := range snap.Windows {
				names = append(names, n)
			}
			slices.Sort(names)
			for _, n := range names {
				w := snap.Windows[n]
				if w.Minutes <= 0 || w.ResetAt.IsZero() || !w.ResetAt.After(now) || w.Kind == pool.KindBalance {
					continue
				}
				from := w.ResetAt.Add(-time.Duration(w.Minutes) * time.Minute)
				share := shareOf(rows, k.session, k.provider, k.account, from) * w.UsedPercent
				u.Windows = append(u.Windows, WindowShare{Name: n, Kind: w.Kind, Model: w.Model, Used: w.UsedPercent, Share: share, ResetAt: w.ResetAt})
			}
		}
		i, ok := idx[k.session]
		if !ok {
			i = len(out)
			idx[k.session] = i
			out = append(out, SessionUsage{Session: k.session})
		}
		out[i].Accounts = append(out[i].Accounts, *u)
	}
	for i := range out {
		out[i].Masked = g.masked.count(out[i].Session)
	}
	if only != "" && len(out) == 0 {
		if n := g.masked.count(only); n > 0 {
			out = append(out, SessionUsage{Session: only, Masked: n}) // the agent's own sign-in, passed through
		}
	}
	return out
}

// shareOf is the part (0..1) of what account served since from that
// session asked: by list-price cost where the requests are priced (it
// weighs models and cached reads as plans roughly do), else by tokens.
func shareOf(rows []ledgerRow, session, provider, account string, from time.Time) float64 {
	var mineCost, allCost float64
	var mineTok, allTok int64
	for _, r := range rows {
		if r.provider != provider || r.account != account || r.at.Before(from) {
			continue
		}
		allCost += r.cost
		allTok += r.tokensIn + r.tokensOut
		if r.session == session {
			mineCost += r.cost
			mineTok += r.tokensIn + r.tokensOut
		}
	}
	switch {
	case allCost > 0:
		return mineCost / allCost
	case allTok > 0:
		return float64(mineTok) / float64(allTok)
	}
	return 0
}

// account is provider's account id, or nil.
func (g *Gateway) account(provider, id string) *providers.Account {
	p := g.provider(provider)
	if p == nil {
		return nil
	}
	for _, a := range p.Accounts() {
		if a.ID == id {
			return a
		}
	}
	return nil
}

// usageHandler serves GET /paddock/usage/sessions[?session=<id>].
func (g *Gateway) usageHandler(w http.ResponseWriter, r *http.Request) {
	out := g.SessionsUsage(r.URL.Query().Get("session"))
	if out == nil {
		out = []SessionUsage{}
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(out)
}
