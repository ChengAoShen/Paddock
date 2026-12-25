package providers

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"paddock/internal/claudeauth"
	"paddock/internal/claudebridge"
	"paddock/internal/config"
	"paddock/internal/netproxy"
	"paddock/internal/pool"
	"paddock/internal/tempfiles"
	"paddock/internal/translate"
)

// The Claude subscription: requests in Anthropic's format are answered by
// the local Claude Code, signed in to the account, through the bridge
// (internal/claudebridge). Each CLAUDE_CONFIG_DIR is one account. The
// gateway sends the provider an ordinary HTTP request; the provider's
// client hands it to the bridge instead of the network, so routing,
// failover, stickiness and accounting work as for any provider.

const claudeBridgeURL = "http://claude-bridge.paddock/v1/messages"

// ClaudeProvider pools Claude subscription sign-ins, one account per
// Claude account (roster.go), each signed in at one or more config dirs.
type ClaudeProvider struct {
	id     string
	mu     sync.RWMutex // r, infos, stamps, refused: AddHomes and Reread change them
	r      roster
	infos  map[string]claudeauth.Info // config dir -> who is signed in there
	stamps signInStamps
	// refused: accounts whose sign-in Claude Code said it cannot use, until
	// their usage is read with it again.
	refused map[string]bool
	// lacks: account id and model, when the vendor refused it (Access).
	lacks  map[string]time.Time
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
		if bin, err = claudeauth.Find(); err != nil {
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
	// Runs get this machine's proxy setting (claudebridge); the
	// provider's own proxy, when it names one, wins.
	var env []string
	if c.Proxy != "" {
		env = netproxy.EnvFor(c.Proxy)
	}
	p := &ClaudeProvider{id: c.ID, infos: map[string]claudeauth.Info{}, stamps: signInStamps{}, refused: map[string]bool{}, lacks: map[string]time.Time{},
		r:      newRoster("claude", "", claudeLegacyID, nil),
		bridge: claudebridge.New(claudebridge.Options{Binary: bin, MaxRuns: c.MaxRuns, Env: env, Mode: c.Mode}), usage: usage}
	p.client = &http.Client{Transport: claudeTransport{p}}
	p.r.seat = func(id string) Auth { return claudeAuth{p, id} }
	homes := c.Homes
	if len(homes) == 0 {
		homes = []string{""}
	}
	p.AddHomes(homes)
	if len(p.r.accts) == 0 {
		return nil, fmt.Errorf("provider %s: no Claude sign-in found in %v", c.ID, homes)
	}
	go tempfiles.SweepClaude() // what a gateway that was killed left in the temporary folder
	return p, nil
}

// Close ends the provider's Claude Code runs and removes their folders.
func (p *ClaudeProvider) Close() { p.bridge.Close() }

// AddHomes adds the homes (CLAUDE_CONFIG_DIR directories) not known yet
// and reads who they are signed in as; it returns how many accounts
// joined the pool (a home signed in as an account the pool has adds a
// home to that account, not an account).
func (p *ClaudeProvider) AddHomes(homes []string) int {
	dirs := make([]string, 0, len(homes))
	for _, h := range homes {
		dirs = append(dirs, claudeDir(h))
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	fresh := p.r.add(dirs)
	if len(fresh) == 0 {
		return 0
	}
	p.r.read(fresh, p.readHome)
	_, added := p.r.rebuild()
	return added
}

// readHome is roster's homeRead for a config dir. p.mu is held.
func (p *ClaudeProvider) readHome(dir string) (person, bool, error) {
	info, err := claudeauth.ReadInfo(dir)
	if err != nil {
		if claudeauth.SignedOut(err) {
			delete(p.infos, dir)
			return person{}, false, nil
		}
		return person{}, false, err
	}
	p.infos[dir] = info
	// One Claude account in one organization: a personal plan and a
	// Team seat of the same person are two subscriptions.
	return person{key: info.Account + "\x00" + info.Org, label: claudeLabel(dir, info), plan: info.Plan}, true, nil
}

// claudeLegacyID is the id the account signed in at dir had before
// accounts were told apart by who they are.
func claudeLegacyID(dir string) string { return shortHash("claude:" + dir) }

func claudeLabel(dir string, info claudeauth.Info) string {
	if info.Email != "" {
		return info.Email
	}
	return filepath.Base(claudeauth.HomeDir(dir))
}

// Reread reads again who each home is signed in as. A /login in a home
// (the default home is the user's own login as well as a place the pool
// reads) moves the home to that account: the one before keeps its state
// and leaves the pool unless another home is signed in as it. A home
// signed out leaves its account; a state file that cannot be read just
// then (Claude Code rewrites it as it runs) leaves it as it was. Reread
// reports whether anything changed.
func (p *ClaudeProvider) Reread() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.rereadLocked()
}

func (p *ClaudeProvider) rereadLocked() bool {
	p.r.read(p.r.homes, p.readHome)
	changed, _ := p.r.rebuild()
	return changed
}

// FollowSignIn is Reread when a sign-in was written since the last look
// (signin_follow.go). moved: one was; changed: the pool's accounts did.
func (p *ClaudeProvider) FollowSignIn() (moved, changed bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.stamps.moved(p.signInFiles()...) {
		return false, false
	}
	return true, p.rereadLocked()
}

// signInFiles are where the homes' sign-ins are kept: the state file says
// who, the credentials file or the keychain has the token.
func (p *ClaudeProvider) signInFiles() []string {
	var out []string
	for _, h := range p.r.homes {
		out = append(out, claudeauth.StatePath(h), filepath.Join(claudeauth.HomeDir(h), ".credentials.json"))
	}
	if k := keychainFile(); k != "" {
		out = append(out, k)
	}
	return out
}

func (p *ClaudeProvider) isRefused(id string) bool {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.refused[id]
}

func (p *ClaudeProvider) setRefused(id string, on bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if on {
		p.refused[id] = true
	} else {
		delete(p.refused, id)
	}
}

// dir is the config dir account id's requests run in: a home Paddock
// made when it has one, else the default home.
func (p *ClaudeProvider) dir(id string) string {
	p.mu.RLock()
	defer p.mu.RUnlock()
	_, dir, _ := p.r.person(id)
	return dir
}

// info is who account id is, as its preferred home says. p.mu is held.
func (p *ClaudeProvider) info(id string) (claudeauth.Info, string) {
	_, dir, _ := p.r.person(id)
	return p.infos[dir], dir
}

func (p *ClaudeProvider) OwnHome() (OwnHome, bool) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.r.ownHome()
}

func (p *ClaudeProvider) SetOwnPooled(on bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.r.ownOut = !on
	p.r.rebuild()
}

func (p *ClaudeProvider) RestoreOwn(saved OwnHome) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.r.restoreOwn(saved)
}

// claudeDir is a configured home as a config dir; "" is the default home.
func claudeDir(h string) string {
	h = expandHome(strings.TrimSpace(h))
	if h == claudeauth.HomeDir("") {
		return ""
	}
	return h
}

// SetLog has the bridge log to l (which mode a run is in, a fallback).
func (p *ClaudeProvider) SetLog(l *slog.Logger) { p.bridge.SetLog(l) }

func (p *ClaudeProvider) ID() string   { return p.id }
func (p *ClaudeProvider) Kind() string { return "claude" }
func (p *ClaudeProvider) Billing() pool.BillingInfo {
	return pool.BillingInfo{Kind: pool.BillingPlan, Preset: "claude"}
}
func (p *ClaudeProvider) Accounts() []*Account {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return slices.Clone(p.r.accts)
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
	for _, a := range p.r.accts {
		info, dir := p.info(a.ID)
		for _, m := range claudeauth.Models(dir, info) {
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
	info, dir := p.info(a.ID)
	p.mu.RUnlock()
	models := claudeauth.Models(dir, info)
	c := claudeCaps(models, a.Plan())
	c.Models = p.offers(a, models)
	return c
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
		OnLimits: func(ls []claudeauth.Limit) { SetClaudeWindows(acct, ls) },
		OnNotice: func(n string) { Note(ctx, acct.Label+": "+n) }})
	return &http.Response{StatusCode: rep.Status, Status: http.StatusText(rep.Status), Header: rep.Header,
		Body: rep.Body, Request: req, Proto: "HTTP/1.1", ProtoMajor: 1, ProtoMinor: 1}, nil
}

// SetClaudeWindows records Claude's plan windows on an account.
func SetClaudeWindows(a *Account, ls []claudeauth.Limit) {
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
		if err := p.pollAccount(ctx, a); err != nil {
			last = err
		}
	}
	return last
}

// PollAccountUsage reads account id's windows alone.
func (p *ClaudeProvider) PollAccountUsage(ctx context.Context, id string) error {
	return pollOneOf(ctx, p.Accounts(), id, p.pollAccount)
}

// pollAccount reads a's windows. An expired sign-in is said, not renewed:
// starting Claude Code only to read a number cost a process start every
// few minutes for an account nobody used. Claude Code renews the sign-in
// itself on the account's next real run, and the next read sees it.
func (p *ClaudeProvider) pollAccount(ctx context.Context, a *Account) error {
	ls, err := claudeauth.Usage(ctx, p.usage, p.dir(a.ID))
	if err != nil {
		if p.isRefused(a.ID) && errors.Is(err, claudeauth.ErrExpired) {
			return err // refused says more: this one is not renewed by a run
		}
		a.State.QuotaFailed(err.Error())
		return err
	}
	if p.isRefused(a.ID) {
		p.setRefused(a.ID, false)
		a.State.SignInWorks()
	}
	SetClaudeWindows(a, ls)
	return nil
}

// Warm starts the account's 5-hour window with one tiny turn.
func (p *ClaudeProvider) Warm(ctx context.Context, a *Account) error {
	return p.bridge.Warm(ctx, p.dir(a.ID))
}

// ClaudeSignInRefused begins an account's quota error while its sign-in
// must be made again (the Quotas page says how).
const ClaudeSignInRefused = "Claude sign-in refused"

// claudeAuth is an account's sign-in: Claude Code's, in its preferred home.
type claudeAuth struct {
	p  *ClaudeProvider
	id string
}

func (claudeAuth) Apply(context.Context, http.Header) error { return nil }

// Refresh: Claude Code renews its own sign-in; a refusal it reports means
// the account must sign in again.
func (a claudeAuth) Refresh(context.Context) error {
	why := fmt.Sprintf("%s: Claude Code cannot use the one in %s; sign in again", ClaudeSignInRefused, claudeauth.HomeDir(a.p.dir(a.id)))
	a.p.setRefused(a.id, true)
	for _, x := range a.p.Accounts() {
		if x.ID == a.id {
			x.State.QuotaFailed(why)
		}
	}
	return errors.New(why)
}
