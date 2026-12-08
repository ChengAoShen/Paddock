package providers

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"paddock/internal/claudebridge"
	"paddock/internal/config"
	"paddock/internal/pool"
	"paddock/internal/translate"
)

// The Claude subscription: requests in Anthropic's format are answered by
// the local Claude Code, signed in to the account, through the bridge
// (internal/claudebridge). Each CLAUDE_CONFIG_DIR is one account. The
// gateway sends the provider an ordinary HTTP request; the provider's
// client hands it to the bridge instead of the network, so routing,
// failover, stickiness and accounting work as for any provider.

const claudeBridgeURL = "http://claude-bridge.paddock/v1/messages"

// ClaudeProvider pools Claude subscription sign-ins.
type ClaudeProvider struct {
	id     string
	mu     sync.RWMutex // accts, dirs, infos: AddHomes adds to them
	seen   map[string]bool
	accts  []*Account
	dirs   map[string]string // account id -> config dir
	infos  map[string]claudebridge.Info
	parked map[string]string // account id -> config dir, set aside by Reread
	bridge *claudebridge.Bridge
	client *http.Client // to the bridge
	usage  *http.Client // to Anthropic's usage endpoint
}

// NewClaudeProvider reads the Claude Code sign-ins in c.Homes (default:
// Claude Code's own home). Homes not signed in are skipped; none at all,
// or no claude binary, is an error.
func NewClaudeProvider(c config.Provider) (*ClaudeProvider, error) {
	bin := c.Binary
	if bin == "" {
		var err error
		if bin, err = claudebridge.Find(); err != nil {
			return nil, fmt.Errorf("provider %s: %w", c.ID, err)
		}
	}
	switch c.Mode {
	case "", claudebridge.ModeInteractive, claudebridge.ModePrint:
	default:
		return nil, fmt.Errorf("provider %s: unknown claude mode %q (interactive or print)", c.ID, c.Mode)
	}
	usage, err := ClientFor(c.Proxy)
	if err != nil {
		return nil, fmt.Errorf("provider %s: %w", c.ID, err)
	}
	var env []string
	if c.Proxy != "" && !strings.EqualFold(c.Proxy, "direct") && !strings.EqualFold(c.Proxy, "none") {
		env = append(env, "HTTPS_PROXY="+c.Proxy, "HTTP_PROXY="+c.Proxy)
	}
	p := &ClaudeProvider{id: c.ID, dirs: map[string]string{}, infos: map[string]claudebridge.Info{},
		bridge: claudebridge.New(claudebridge.Options{Binary: bin, MaxRuns: c.MaxRuns, Env: env, Mode: c.Mode}), usage: usage}
	p.client = &http.Client{Transport: claudeTransport{p}}
	homes := c.Homes
	if len(homes) == 0 {
		homes = []string{""}
	}
	p.seen = map[string]bool{}
	p.AddHomes(homes)
	if len(p.accts) == 0 {
		return nil, fmt.Errorf("provider %s: no Claude sign-in found in %v", c.ID, homes)
	}
	go claudebridge.Sweep() // what a gateway that was killed left in the temporary folder
	return p, nil
}

// Close ends the provider's Claude Code runs and removes their folders.
func (p *ClaudeProvider) Close() { p.bridge.Close() }

// AddHomes adds the accounts signed in at homes (CLAUDE_CONFIG_DIR
// directories) that are not in the pool yet; it returns how many.
func (p *ClaudeProvider) AddHomes(homes []string) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	n := 0
	for _, h := range homes {
		dir := claudeDir(h)
		id := shortHash("claude:" + dir)
		if _, ok := p.dirs[id]; ok {
			continue
		}
		info, err := claudebridge.ReadInfo(dir)
		if err != nil || p.seen[info.Account] {
			continue
		}
		p.seen[info.Account] = true
		delete(p.parked, id)
		p.dirs[id], p.infos[id] = dir, info
		p.accts = append(p.accts, &Account{ID: id, Label: claudeLabel(dir, info), plan: info.Plan, Auth: claudeAuth{dir}})
		n++
	}
	return n
}

func claudeLabel(dir string, info claudebridge.Info) string {
	if info.Email != "" {
		return info.Email
	}
	return filepath.Base(claudebridge.HomeDir(dir))
}

// Reread reads again who each home is signed in as. A /login in a home
// (the default home is the user's own login as well as the pool's first
// account) makes it another account: a fresh one, with that account's
// label, plan and quota. A home signed out, or now signed in to an
// account an earlier home has, is set aside, and comes back when it is
// signed in to an account of its own again. A state file that cannot be
// read just then (Claude Code rewrites it as it runs) leaves its account
// as it was. Reread reports whether anything changed.
func (p *ClaudeProvider) Reread() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	changed := false
	seen := map[string]bool{}
	kept := make([]*Account, 0, len(p.accts))
	for _, a := range p.accts {
		dir := p.dirs[a.ID]
		old := p.infos[a.ID]
		info, err := claudebridge.ReadInfo(dir)
		if err != nil && !claudebridge.SignedOut(err) {
			info, err = old, nil
		}
		if err != nil || seen[info.Account] {
			p.park(a.ID, dir)
			changed = true
			continue
		}
		seen[info.Account] = true
		if info.Account != old.Account || claudeLabel(dir, info) != a.Label {
			a = &Account{ID: a.ID, Label: claudeLabel(dir, info), plan: info.Plan, Auth: claudeAuth{dir}}
			changed = true
		} else if info.Plan != old.Plan {
			a.SetPlan(info.Plan)
		}
		p.infos[a.ID] = info
		kept = append(kept, a)
	}
	for id, dir := range p.parked {
		info, err := claudebridge.ReadInfo(dir)
		if err != nil || seen[info.Account] {
			continue
		}
		delete(p.parked, id)
		seen[info.Account] = true
		p.dirs[id], p.infos[id] = dir, info
		kept = append(kept, &Account{ID: id, Label: claudeLabel(dir, info), plan: info.Plan, Auth: claudeAuth{dir}})
		changed = true
	}
	p.accts, p.seen = kept, seen
	return changed
}

// park sets account id (home dir) aside until Reread finds it signed in
// to an account no other home has. p.mu is held.
func (p *ClaudeProvider) park(id, dir string) {
	if p.parked == nil {
		p.parked = map[string]string{}
	}
	p.parked[id] = dir
	delete(p.dirs, id)
	delete(p.infos, id)
}

func (p *ClaudeProvider) dir(id string) string {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.dirs[id]
}

// claudeDir is a configured home as a config dir; "" is the default home.
func claudeDir(h string) string {
	h = strings.TrimSpace(h)
	if strings.HasPrefix(h, "~/") {
		home, _ := os.UserHomeDir()
		h = filepath.Join(home, h[2:])
	}
	if h == claudebridge.HomeDir("") {
		return ""
	}
	return h
}

// SetLog has the bridge log to l (which mode a run is in, a fallback).
func (p *ClaudeProvider) SetLog(l *slog.Logger) { p.bridge.SetLog(l) }

func (p *ClaudeProvider) ID() string   { return p.id }
func (p *ClaudeProvider) Kind() string { return "claude" }
func (p *ClaudeProvider) Accounts() []*Account {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return slices.Clone(p.accts)
}
func (p *ClaudeProvider) Formats(string) []Format          { return []Format{Anthropic} }
func (p *ClaudeProvider) Client() *http.Client             { return p.client }
func (p *ClaudeProvider) Observe(*Account, *http.Response) {}

// Models are what Claude Code's catalog offers any of the accounts.
func (p *ClaudeProvider) Models(context.Context) []string {
	seen := map[string]bool{}
	var out []string
	p.mu.RLock()
	defer p.mu.RUnlock()
	for _, a := range p.accts {
		for _, m := range claudebridge.Models(p.dirs[a.ID], p.infos[a.ID]) {
			if !seen[m] {
				seen[m] = true
				out = append(out, m)
			}
		}
	}
	return out
}

func (p *ClaudeProvider) Build(ctx context.Context, a *Account, r Request) (*http.Request, error) {
	req, err := newReq(ctx, claudeBridgeURL, r.Body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("X-Paddock-Account", a.ID)
	req.Header.Set("X-Paddock-Model", r.Model)
	if r.Long {
		req.Header.Set("X-Paddock-Long", "1")
	}
	if r.Speed != "" {
		req.Header.Set("X-Paddock-Speed", r.Speed)
	}
	if r.Effort != "" {
		req.Header.Set("X-Paddock-Effort", r.Effort)
	}
	return req, nil
}

// Caps is what a's plan offers of the models its catalog lists.
func (p *ClaudeProvider) Caps(a *Account) Caps {
	p.mu.RLock()
	models := claudebridge.Models(p.dirs[a.ID], p.infos[a.ID])
	p.mu.RUnlock()
	return claudeCaps(models, a.Plan())
}

// LongModels are the [1m] variants a plan of the pool's includes (Opus
// 4.6's on Max and above): the variants Claude Code's own picker offers.
func (p *ClaudeProvider) LongModels(context.Context) []string {
	seen := map[string]bool{}
	var out []string
	for _, a := range p.Accounts() {
		for _, m := range p.Caps(a).Long {
			if !seen[m] {
				seen[m] = true
				out = append(out, m+"[1m]")
			}
		}
	}
	return out
}

// claudeTransport hands requests to the bridge.
type claudeTransport struct{ p *ClaudeProvider }

func (t claudeTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	p := t.p
	defer req.Body.Close()
	var buf bytes.Buffer
	if _, err := buf.ReadFrom(req.Body); err != nil {
		return nil, err
	}
	var m translate.MsgRequest
	if err := json.Unmarshal(buf.Bytes(), &m); err != nil {
		return nil, err
	}
	id := req.Header.Get("X-Paddock-Account")
	var acct *Account
	for _, a := range p.Accounts() {
		if a.ID == id {
			acct = a
		}
	}
	if acct == nil {
		return nil, fmt.Errorf("claude: no account %q", id)
	}
	model := req.Header.Get("X-Paddock-Model")
	if model == "" {
		model = m.Model
	}
	// Claude Code and Anthropic clients ask effort in output_config
	var extra struct {
		Output struct {
			Effort string `json:"effort"`
		} `json:"output_config"`
	}
	_ = json.Unmarshal(buf.Bytes(), &extra)
	effort := req.Header.Get("X-Paddock-Effort")
	if effort == "" {
		effort = extra.Output.Effort
	}
	ctx := req.Context()
	long, fast, notes := claudeIntent(model, acct.Plan(), req.Header.Get("X-Paddock-Long") == "1",
		req.Header.Get("X-Paddock-Speed") == SpeedFast)
	for _, n := range notes {
		Note(ctx, acct.Label+": "+n)
	}
	rep := p.bridge.Serve(ctx, claudebridge.Turn{ConfigDir: p.dir(id), Model: model, Req: m, Effort: ClaudeEffort(effort),
		Long: long, Fast: fast,
		OnLimits: func(ls []claudebridge.Limit) { SetClaudeWindows(acct, ls) },
		OnNotice: func(n string) { Note(ctx, acct.Label+": "+n) }})
	return &http.Response{StatusCode: rep.Status, Status: http.StatusText(rep.Status), Header: rep.Header,
		Body: rep.Body, Request: req, Proto: "HTTP/1.1", ProtoMajor: 1, ProtoMinor: 1}, nil
}

// SetClaudeWindows records Claude's plan windows on an account.
func SetClaudeWindows(a *Account, ls []claudebridge.Limit) {
	for _, l := range ls {
		w := pool.Window{UsedPercent: l.Used, ResetAt: l.ResetsAt}
		switch {
		case l.Kind == "five_hour":
			w.Minutes = 5 * 60
		case strings.HasPrefix(l.Kind, "seven_day"):
			w.Minutes = 7 * 24 * 60
		}
		w.Kind = pool.KindOf(w.Minutes)
		w.Model = claudeWindowModel(l.Kind)
		if l.Status == "rejected" && w.UsedPercent < 100 {
			w.UsedPercent = 100
		}
		a.State.SetWindow(l.Kind, w)
	}
}

// claudeWindowModel is the model family a window of kind counts alone
// (seven_day_opus: Opus; "Week · Opus" on the Quotas page), "" for the
// plan's windows.
func claudeWindowModel(kind string) string {
	i := strings.LastIndex(kind, "_")
	if i < 0 {
		return ""
	}
	switch fam := kind[i+1:]; fam {
	case "opus", "sonnet", "haiku", "fable", "mythos":
		return fam
	}
	return ""
}

// PollUsage reads each account's windows from Anthropic's usage endpoint,
// after reading again who each home is signed in as (Reread).
func (p *ClaudeProvider) PollUsage(ctx context.Context) error {
	p.Reread()
	var last error
	for _, a := range p.Accounts() {
		ls, err := claudebridge.Usage(ctx, p.usage, p.dir(a.ID))
		if err != nil {
			a.State.QuotaFailed(err.Error())
			last = err
			continue
		}
		SetClaudeWindows(a, ls)
	}
	return last
}

// Warm starts the account's 5-hour window with one tiny turn.
func (p *ClaudeProvider) Warm(ctx context.Context, a *Account) error {
	return p.bridge.Warm(ctx, p.dir(a.ID))
}

type claudeAuth struct{ dir string }

func (claudeAuth) Apply(context.Context, http.Header) error { return nil }

// Refresh: Claude Code renews its own sign-in; a refusal it reports means
// the account must sign in again.
func (a claudeAuth) Refresh(context.Context) error {
	return fmt.Errorf("the Claude sign-in in %s was refused; run claude /login there", claudebridge.HomeDir(a.dir))
}
