package providers

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"paddock/internal/config"
	"paddock/internal/modelinfo"
	"paddock/internal/pool"
)

// The ChatGPT subscription, reached the way Codex CLI reaches it.
const (
	codexURL          = "https://chatgpt.com/backend-api/codex/responses"
	codexRefreshURL   = "https://auth.openai.com/oauth/token"
	codexClientID     = "app_EMoamEEZ73f0CkXaXp7hrann"
	codexVersionFloor = "0.169.1"
	codexUsageURL     = "https://chatgpt.com/backend-api/wham/usage"
)

// CodexHome is $CODEX_HOME, else ~/.codex.
func CodexHome() string {
	if h := os.Getenv("CODEX_HOME"); h != "" {
		return h
	}
	h, _ := os.UserHomeDir()
	return filepath.Join(h, ".codex")
}

// CodexProvider pools ChatGPT sign-ins, one account per ChatGPT account
// (roster.go), each signed in at one or more CODEX_HOMEs.
type CodexProvider struct {
	id     string
	mu     sync.RWMutex // r, auths: AddHomes and Reread change them
	r      roster
	auths  map[string]*codexAuth // home -> its sign-in
	stamps signInStamps
	cache  *codexCache
	client *http.Client
}

// NewCodexProvider reads the sign-ins in homes. Homes without a ChatGPT
// sign-in are skipped; no sign-in at all is an error.
func NewCodexProvider(c config.Provider) (*CodexProvider, error) {
	homes := c.Homes
	if len(homes) == 0 {
		homes = []string{CodexHome()}
	}
	client, err := ClientFor(c.Proxy)
	if err != nil {
		return nil, fmt.Errorf("provider %s: %w", c.ID, err)
	}
	p := &CodexProvider{id: c.ID, cache: &codexCache{path: filepath.Join(homes[0], "models_cache.json")}, client: client,
		stamps: signInStamps{}, auths: map[string]*codexAuth{}}
	p.r = newRoster("codex", filepath.Clean(CodexHome()), func(h string) string { return shortHash(h) },
		func(id string) Auth { return codexSeat{p, id} })
	p.AddHomes(homes)
	if len(p.r.accts) == 0 {
		return nil, fmt.Errorf("provider %s: no ChatGPT sign-in found in %v", c.ID, homes)
	}
	return p, nil
}

// AddHomes adds the homes (CODEX_HOME directories) not known yet and
// reads who they are signed in as; it returns how many accounts joined
// the pool.
func (p *CodexProvider) AddHomes(homes []string) int {
	clean := make([]string, 0, len(homes))
	for _, h := range homes {
		clean = append(clean, filepath.Clean(h))
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	fresh := p.r.add(clean)
	if len(fresh) == 0 {
		return 0
	}
	p.r.read(fresh, p.readHome)
	_, added := p.r.rebuild()
	return added
}

// Reread reads again who each home is signed in as (a `codex login` in
// one moves it to that account); it reports whether anything changed.
func (p *CodexProvider) Reread() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.rereadLocked()
}

func (p *CodexProvider) rereadLocked() bool {
	p.r.read(p.r.homes, p.readHome)
	changed, _ := p.r.rebuild()
	return changed
}

// FollowSignIn is Reread when a sign-in was written since the last look
// (signin_follow.go). moved: one was; changed: the pool's accounts did.
func (p *CodexProvider) FollowSignIn() (moved, changed bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.stamps.moved(authFiles(p.r.homes)...) {
		return false, false
	}
	return true, p.rereadLocked()
}

// readHome is roster's homeRead for a CODEX_HOME: who its auth.json is
// signed in as, keeping the home's sign-in while it is the same account.
// p.mu is held.
func (p *CodexProvider) readHome(home string) (person, bool, error) {
	b, err := os.ReadFile(filepath.Join(home, "auth.json"))
	if errors.Is(err, os.ErrNotExist) {
		delete(p.auths, home)
		return person{}, false, nil
	}
	if err != nil {
		return person{}, false, err
	}
	if !json.Valid(b) {
		return person{}, false, errors.New("auth.json is being written")
	}
	email, plan, key, err := CodexWho(b)
	if err != nil {
		delete(p.auths, home)
		return person{}, false, nil
	}
	if a := p.auths[home]; a == nil || a.who() != key {
		a, err := loadCodexAuth(home)
		if err != nil {
			return person{}, false, err
		}
		a.client = p.client
		p.auths[home] = a
	}
	label := email
	if label == "" {
		label = filepath.Base(home)
	}
	return person{key: key, label: label, plan: plan}, true, nil
}

// auth is account id's sign-in: its preferred home's.
func (p *CodexProvider) auth(id string) *codexAuth {
	p.mu.RLock()
	defer p.mu.RUnlock()
	_, home, _ := p.r.person(id)
	return p.auths[home]
}

// codexSeat is an account's Auth: the sign-in of its preferred home when
// it is used.
type codexSeat struct {
	p  *CodexProvider
	id string
}

var errNoSignIn = errors.New("no ChatGPT sign-in for this account any more")

func (s codexSeat) Apply(ctx context.Context, h http.Header) error {
	a := s.p.auth(s.id)
	if a == nil {
		return errNoSignIn
	}
	return a.Apply(ctx, h)
}

func (s codexSeat) Refresh(ctx context.Context) error {
	a := s.p.auth(s.id)
	if a == nil {
		return errNoSignIn
	}
	return a.Refresh(ctx)
}

func (p *CodexProvider) OwnHome() (OwnHome, bool) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.r.ownHome()
}

func (p *CodexProvider) SetOwnPooled(on bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.r.ownOut = !on
	p.r.rebuild()
}

func (p *CodexProvider) RestoreOwn(saved OwnHome) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.r.restoreOwn(saved)
}

func shortHash(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])[:8]
}

func (p *CodexProvider) ID() string   { return p.id }
func (p *CodexProvider) Kind() string { return "codex" }
func (p *CodexProvider) Billing() pool.BillingInfo {
	return pool.BillingInfo{Kind: pool.BillingPlan, Preset: "codex"}
}
func (p *CodexProvider) Accounts() []*Account {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return slices.Clone(p.r.accts)
}
func (p *CodexProvider) Formats(string) []Format { return []Format{Responses} }
func (p *CodexProvider) Client() *http.Client    { return p.client }

func (p *CodexProvider) Models(context.Context) []string {
	var out []string
	for _, m := range p.cache.models() {
		if m.Visibility != "hide" {
			out = append(out, m.Slug)
		}
	}
	return out
}

// ModelInfo is what Codex's own model listing (the cache its sign-in last
// fetched) says of model: its window, efforts and image input.
func (p *CodexProvider) ModelInfo(model string) (modelinfo.Info, bool) {
	for _, m := range p.cache.models() {
		if m.Slug != model {
			continue
		}
		in := modelinfo.Info{Window: m.Window, Images: slices.Contains(m.Inputs, "image")}
		for _, l := range m.Levels {
			if l.Effort != "" {
				in.Efforts = append(in.Efforts, l.Effort)
			}
		}
		return in, true
	}
	return modelinfo.Info{}, false
}

func (p *CodexProvider) Build(ctx context.Context, a *Account, r Request) (*http.Request, error) {
	auth := p.auth(a.ID)
	if auth == nil {
		return nil, errNoSignIn
	}
	codexClient := isCodexClient(r.Inbound)
	in, err := codexIntent(r.Body, r)
	if err != nil {
		return nil, err
	}
	body, cacheKey, err := codexBody(in, r.Model, p.cache, codexClient, r.Session)
	if err != nil {
		return nil, err
	}
	req, err := newReq(ctx, codexURL, body)
	if err != nil {
		return nil, err
	}
	if err := auth.Apply(ctx, req.Header); err != nil {
		return nil, err
	}
	ver := p.cache.clientVersion()
	h := req.Header
	h.Set("OpenAI-Beta", "responses=experimental")
	h.Set("version", ver)
	if codexClient {
		h.Set("originator", r.Inbound.Header.Get("originator"))
		h.Set("User-Agent", r.Inbound.Header.Get("User-Agent"))
	} else {
		h.Set("originator", "codex_cli_rs")
		h.Set("User-Agent", fmt.Sprintf("codex_cli_rs/%s (%s; %s) paddock", ver, osName(), runtime.GOARCH))
	}
	h.Set("session-id", cacheKey)
	h.Set("thread-id", cacheKey)
	return req, nil
}

// codexSearchURL is where Codex's own web search (its web.run tool) goes on
// a ChatGPT sign-in: alpha/search under the backend's Codex address. Codex
// asks it under its model provider's base, so through the gateway it
// arrives as /v1/alpha/search.
const codexSearchURL = "https://chatgpt.com/backend-api/codex/alpha/search"

// BuildSearch makes the request for Codex's web search on account a: the
// agent's body as it came, model swapped, with the account's sign-in and
// the headers its Responses requests carry.
func (p *CodexProvider) BuildSearch(ctx context.Context, a *Account, in *http.Request, model string, body []byte) (*http.Request, error) {
	var b map[string]any
	if err := json.Unmarshal(body, &b); err != nil {
		return nil, err
	}
	b["model"] = model
	out, err := json.Marshal(b)
	if err != nil {
		return nil, err
	}
	req, err := newReq(ctx, codexSearchURL, out)
	if err != nil {
		return nil, err
	}
	if err := a.Auth.Apply(ctx, req.Header); err != nil {
		return nil, err
	}
	h := req.Header
	h.Set("version", p.cache.clientVersion())
	for _, k := range []string{"originator", "User-Agent", "X-Codex-Turn-Metadata", "OpenAI-Beta"} {
		if v := in.Header.Get(k); v != "" {
			h.Set(k, v)
		}
	}
	if h.Get("originator") == "" {
		h.Set("originator", "codex_cli_rs")
	}
	return req, nil
}

func osName() string {
	switch runtime.GOOS {
	case "darwin":
		return "Mac OS"
	case "windows":
		return "Windows"
	}
	return "Linux"
}

func isCodexClient(in *http.Request) bool {
	if in == nil {
		return false
	}
	o := in.Header.Get("originator")
	return strings.HasPrefix(strings.ToLower(o), "codex") && strings.HasPrefix(in.Header.Get("User-Agent"), o)
}

// Observe reads x-codex-* limit headers, and the credits the account
// holds (codexHeaderCredits).
func (p *CodexProvider) Observe(a *Account, resp *http.Response) {
	if c, ok := codexHeaderCredits(resp.Header); ok {
		a.State.SetCredits(c)
	}
	for _, w := range []string{"primary", "secondary"} {
		used := resp.Header.Get("x-codex-" + w + "-used-percent")
		if used == "" {
			continue
		}
		pct, _ := strconv.ParseFloat(used, 64)
		win := pool.Window{UsedPercent: pct}
		win.Minutes, _ = strconv.Atoi(resp.Header.Get("x-codex-" + w + "-window-minutes"))
		win.Kind = pool.KindOf(win.Minutes)
		if v := resp.Header.Get("x-codex-" + w + "-reset-at"); v != "" {
			if n, err := strconv.ParseInt(v, 10, 64); err == nil {
				win.ResetAt = time.Unix(n, 0)
			}
		} else if v := resp.Header.Get("x-codex-" + w + "-reset-after-seconds"); v != "" {
			if n, err := strconv.Atoi(v); err == nil {
				win.ResetAt = time.Now().Add(time.Duration(n) * time.Second).Round(0) // on the wall clock: see pool.onWall
			}
		}
		a.State.SetWindow(w, win)
	}
}

// codexHeaderCredits is the credits the x-codex-credits-* headers tell, as
// Codex reads them (codex-api's parse_credits_snapshot): has-credits and
// unlimited both said ("true"/"false", "1"/"0"), the balance if said.
// None when x-codex-active-limit names another allowance than Codex's
// own (images), whose headers they then are (magpie's gateway/codex_limits.go).
func codexHeaderCredits(h http.Header) (pool.Credits, bool) {
	if l := strings.ReplaceAll(strings.ToLower(strings.TrimSpace(h.Get("x-codex-active-limit"))), "-", "_"); l != "" && l != "codex" {
		return pool.Credits{}, false
	}
	has, ok1 := headerBool(h.Get("x-codex-credits-has-credits"))
	unlimited, ok2 := headerBool(h.Get("x-codex-credits-unlimited"))
	if !ok1 || !ok2 {
		return pool.Credits{}, false
	}
	return pool.GoesOnCredits(has, unlimited, h.Get("x-codex-credits-balance")), true
}

// headerBool reads a header's bool as Codex does (parse_header_bool).
func headerBool(v string) (bool, bool) {
	v = strings.TrimSpace(v)
	switch {
	case strings.EqualFold(v, "true") || v == "1":
		return true, true
	case strings.EqualFold(v, "false") || v == "0":
		return false, true
	}
	return false, false
}

// PollUsage asks the backend how much of each account's plan is used,
// after reading again who each home is signed in as (Reread).
func (p *CodexProvider) PollUsage(ctx context.Context) error {
	p.Reread()
	var lastErr error
	for _, a := range p.Accounts() {
		if err := p.pollOne(ctx, a); err != nil {
			a.State.QuotaFailed(err.Error()) // said, as the other providers do
			lastErr = err
		}
	}
	return lastErr
}

// PollAccountUsage reads account id's plan usage alone.
func (p *CodexProvider) PollAccountUsage(ctx context.Context, id string) error {
	return pollOneOf(ctx, p.Accounts(), id, func(ctx context.Context, a *Account) error {
		err := p.pollOne(ctx, a)
		if err != nil {
			a.State.QuotaFailed(err.Error())
		}
		return err
	})
}

func (p *CodexProvider) pollOne(ctx context.Context, a *Account) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, codexUsageURL, nil)
	if err != nil {
		return err
	}
	if err := a.Auth.Apply(ctx, req.Header); err != nil {
		return err
	}
	ver := p.cache.clientVersion()
	req.Header.Set("originator", "codex_cli_rs")
	req.Header.Set("User-Agent", fmt.Sprintf("codex_cli_rs/%s (%s; %s) paddock", ver, osName(), runtime.GOARCH))
	req.Header.Set("Accept", "application/json")
	resp, err := p.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("codex usage: HTTP %d", resp.StatusCode)
	}
	return applyCodexUsage(a, resp.Body)
}

// applyCodexUsage keeps what a /wham/usage reply tells of a's windows,
// credits and plan.
func applyCodexUsage(a *Account, body io.Reader) error {
	type window struct {
		UsedPercent       float64 `json:"used_percent"`
		LimitWindowSecs   int     `json:"limit_window_seconds"`
		ResetAt           int64   `json:"reset_at"`
		ResetAfterSeconds int     `json:"reset_after_seconds"`
	}
	var out struct {
		PlanType string `json:"plan_type"`
		// as Codex's /status reads it: {"has_credits":true,
		// "unlimited":false,"balance":"1234.5"}; the balance may come as a
		// number too
		Credits *struct {
			Has       bool `json:"has_credits"`
			Unlimited bool `json:"unlimited"`
			Balance   any  `json:"balance"`
		} `json:"credits"`
		RateLimit struct {
			Primary   *window `json:"primary_window"`
			Secondary *window `json:"secondary_window"`
		} `json:"rate_limit"`
	}
	if err := json.NewDecoder(body).Decode(&out); err != nil {
		return err
	}
	set := func(name string, w *window) {
		if w == nil {
			return
		}
		pw := pool.Window{UsedPercent: w.UsedPercent, Minutes: w.LimitWindowSecs / 60, Kind: pool.KindOf(w.LimitWindowSecs / 60)}
		if w.ResetAt > 0 {
			pw.ResetAt = time.Unix(w.ResetAt, 0)
		} else if w.ResetAfterSeconds > 0 {
			pw.ResetAt = time.Now().Add(time.Duration(w.ResetAfterSeconds) * time.Second).Round(0) // on the wall clock: see pool.onWall
		}
		a.State.SetWindow(name, pw)
	}
	set("primary", out.RateLimit.Primary)
	set("secondary", out.RateLimit.Secondary)
	if c := out.Credits; c != nil {
		bal := ""
		switch b := c.Balance.(type) {
		case string:
			bal = b
		case float64:
			bal = strconv.FormatFloat(b, 'f', -1, 64)
		}
		a.State.SetCredits(pool.GoesOnCredits(c.Has, c.Unlimited, bal))
	}
	if out.PlanType != "" {
		a.SetPlan(out.PlanType)
	}
	return nil
}

// codexIntent says in the Responses body what the request asked beyond
// the model, whichever agent and format it came in: fast serving as the
// service tier (codexBody makes Codex's "fast" the backend's "priority"),
// the effort as reasoning.effort (Claude's max and xhigh kept, which a
// translation from Anthropic's thinking budget would round to high).
func codexIntent(body []byte, r Request) ([]byte, error) {
	if r.Speed == "" && r.Effort == "" {
		return body, nil
	}
	var b map[string]any
	if err := json.Unmarshal(body, &b); err != nil {
		return nil, err
	}
	if r.Speed == SpeedFast {
		b["service_tier"] = "priority"
	}
	if e := codexEffort(r.Effort); e != "" {
		rs, _ := b["reasoning"].(map[string]any)
		if rs == nil {
			rs = map[string]any{}
		}
		rs["effort"] = e
		b["reasoning"] = rs
	}
	return json.Marshal(b)
}

// codexEffort is effort in the ChatGPT backend's words: none, minimal,
// low, medium, high, xhigh, max (Codex's ultra, made max by codexBody).
func codexEffort(e string) string {
	switch e = strings.ToLower(strings.TrimSpace(e)); e {
	case "none", "minimal", "low", "medium", "high", "xhigh", "max", "ultra":
		return e
	}
	return ""
}

// codexBody shapes a Responses body the way the ChatGPT backend accepts it.
func codexBody(in []byte, model string, cache *codexCache, codexClient bool, session string) ([]byte, string, error) {
	var b map[string]any
	if err := json.Unmarshal(in, &b); err != nil {
		return nil, "", err
	}
	for _, k := range []string{"max_output_tokens", "max_completion_tokens", "temperature", "top_p",
		"previous_response_id", "user", "safety_identifier", "prompt_cache_options"} {
		delete(b, k)
	}
	b["model"] = model
	b["store"] = false
	b["stream"] = true
	if _, ok := b["parallel_tool_calls"]; !ok {
		b["parallel_tool_calls"] = true
	}
	if tier, ok := b["service_tier"].(string); ok {
		if tier == "fast" {
			b["service_tier"] = "priority"
		} else if tier != "priority" {
			delete(b, "service_tier")
		}
	}

	codexToolsNotStrict(b)

	var input []any
	switch v := b["input"].(type) {
	case string:
		input = []any{map[string]any{"type": "message", "role": "user", "content": []any{map[string]any{"type": "input_text", "text": v}}}}
	case []any:
		input = v
	}
	input = cleanCodexInput(input)

	// The backend accepts only Codex's own instructions. Another client's
	// instructions ride as the first developer message instead.
	if !codexClient {
		own, _ := b["instructions"].(string)
		if prompt := cache.instructions(model); prompt != "" {
			b["instructions"] = prompt
			if own != "" {
				dev := map[string]any{"type": "message", "role": "developer", "content": []any{map[string]any{"type": "input_text", "text": own}}}
				input = append([]any{dev}, input...)
			}
		}
	}
	b["input"] = input

	effort := ""
	if r, ok := b["reasoning"].(map[string]any); ok {
		effort, _ = r["effort"].(string)
		if effort == "ultra" {
			r["effort"] = "max"
		}
		if cache != nil {
			if e, _ := r["effort"].(string); e != "" {
				if fit := fitEffort(e, cache.levels(model)); fit != e {
					r["effort"] = fit
					effort = fit
				}
			}
		}
		if _, ok := r["summary"]; !ok && effort != "none" {
			r["summary"] = "auto"
		}
	}
	if effort != "none" {
		inc, _ := b["include"].([]any)
		has := false
		for _, x := range inc {
			if x == "reasoning.encrypted_content" {
				has = true
			}
		}
		if !has {
			b["include"] = append(inc, "reasoning.encrypted_content")
		}
	}

	key, _ := b["prompt_cache_key"].(string)
	if key == "" {
		key = session
	}
	if key == "" {
		key = derivedCacheKey(b["instructions"], input)
	}
	b["prompt_cache_key"] = key
	out, err := json.Marshal(b)
	return out, key, err
}

// codexToolsNotStrict says "strict": false on every function tool that
// leaves strict out, namespaces' too, as Codex CLI says it on all of its
// own. Left out, the ChatGPT backend compiles the tool's parameters into a
// grammar and refuses the whole request over one schema it can't take: 400
// "Invalid schema for 'tools[3].parameters': oneOf constraints are not
// supported", or a pattern's lookaround (magpie's codex_strict.go,
// 567ba3a2, 1cf66e4b). A translated request (Claude Code's MCP tools)
// never says it.
func codexToolsNotStrict(b map[string]any) {
	var walk func(ts []any)
	walk = func(ts []any) {
		for _, t := range ts {
			tm, _ := t.(map[string]any)
			switch tm["type"] {
			case "function":
				if _, ok := tm["strict"].(bool); !ok {
					tm["strict"] = false
				}
			case "namespace":
				nested, _ := tm["tools"].([]any)
				walk(nested)
			}
		}
	}
	ts, _ := b["tools"].([]any)
	walk(ts)
}

// cleanCodexInput drops what the backend refuses: item references, ids and
// statuses (store is off), system roles; long call ids are hashed.
func cleanCodexInput(items []any) []any {
	out := items[:0]
	for _, x := range items {
		it, ok := x.(map[string]any)
		if !ok {
			continue
		}
		if it["type"] == "item_reference" {
			continue
		}
		delete(it, "id")
		if t := it["type"]; t == "message" || t == "reasoning" {
			delete(it, "status")
		}
		if it["role"] == "system" {
			it["role"] = "developer"
		}
		if id, ok := it["call_id"].(string); ok && len(id) > 64 {
			sum := sha256.Sum256([]byte(id))
			it["call_id"] = "call_" + hex.EncodeToString(sum[:])[:40]
		}
		out = append(out, it)
	}
	return out
}

func derivedCacheKey(instr any, input []any) string {
	h := sha256.New()
	s, _ := instr.(string)
	h.Write([]byte(s))
	for _, x := range input {
		b, _ := json.Marshal(x)
		h.Write(b)
		if it, ok := x.(map[string]any); ok && it["role"] == "user" {
			break
		}
	}
	sum := h.Sum(nil)
	return fmt.Sprintf("%x-%x-%x-%x-%x", sum[0:4], sum[4:6], sum[6:8], sum[8:10], sum[10:16])
}

// ---- Codex models cache (instructions, versions, model list) ----

type codexModel struct {
	Slug       string `json:"slug"`
	Visibility string `json:"visibility"`
	Base       string `json:"base_instructions"`
	// What the listing says of the model (ModelInfo).
	Window int `json:"context_window"`
	Levels []struct {
		Effort string `json:"effort"`
	} `json:"supported_reasoning_levels"`
	Inputs   []string `json:"input_modalities"`
	Messages struct {
		Template string `json:"instructions_template"`
	} `json:"model_messages"`
}

type codexCache struct {
	path string
	mu   sync.Mutex
	mod  time.Time
	data struct {
		ClientVersion string       `json:"client_version"`
		Models        []codexModel `json:"models"`
	}
}

func (c *codexCache) load() {
	st, err := os.Stat(c.path)
	if err != nil || st.ModTime().Equal(c.mod) {
		return
	}
	b, err := os.ReadFile(c.path)
	if err != nil {
		return
	}
	c.mod = st.ModTime()
	_ = json.Unmarshal(b, &c.data)
}

func (c *codexCache) models() []codexModel {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.load()
	return c.data.Models
}

// levels are the reasoning efforts model lists, none when not known.
func (c *codexCache) levels(model string) []string {
	var out []string
	for _, m := range c.models() {
		if m.Slug != model {
			continue
		}
		for _, l := range m.Levels {
			if l.Effort != "" {
				out = append(out, l.Effort)
			}
		}
	}
	return out
}

// effortOrder ranks the ChatGPT backend's efforts.
var effortOrder = []string{"none", "minimal", "low", "medium", "high", "xhigh", "max"}

// fitEffort is effort fitted to the levels a model lists: the highest
// listed at or below it, else the lowest listed. Sent as asked, Claude
// Code's max (or a Chat agent's minimal) on a model without it was a 400
// "Unsupported value", final, with no other account tried (magpie's
// fitEffort). Unknown levels, or an effort not ranked, leave it be.
func fitEffort(effort string, levels []string) string {
	at := slices.Index(effortOrder, effort)
	if at < 0 || len(levels) == 0 || slices.Contains(levels, effort) {
		return effort
	}
	best, low := "", ""
	for _, l := range levels {
		i := slices.Index(effortOrder, l)
		if i < 0 {
			continue
		}
		if i <= at && (best == "" || i > slices.Index(effortOrder, best)) {
			best = l
		}
		if low == "" || i < slices.Index(effortOrder, low) {
			low = l
		}
	}
	if best != "" {
		return best
	}
	if low != "" {
		return low
	}
	return effort
}

func (c *codexCache) instructions(model string) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.load()
	var fallback string
	for _, m := range c.data.Models {
		s := m.Messages.Template
		if s == "" {
			s = m.Base
		}
		if m.Slug == model {
			return s
		}
		if fallback == "" && m.Visibility == "list" {
			fallback = s
		}
	}
	return fallback
}

func (c *codexCache) clientVersion() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.load()
	if newerVersion(c.data.ClientVersion, codexVersionFloor) {
		return c.data.ClientVersion
	}
	return codexVersionFloor
}

func newerVersion(a, b string) bool {
	pa, pb := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < 3; i++ {
		var x, y int
		if i < len(pa) {
			x, _ = strconv.Atoi(pa[i])
		}
		if i < len(pb) {
			y, _ = strconv.Atoi(pb[i])
		}
		if x != y {
			return x > y
		}
	}
	return false
}

// ---- Codex sign-in (auth.json) ----

type codexAuthFile struct {
	AuthMode    string          `json:"auth_mode"`
	Tokens      *codexTokens    `json:"tokens"`
	LastRefresh string          `json:"last_refresh,omitempty"`
	Rest        json.RawMessage `json:"-"`
}

type codexTokens struct {
	IDToken      string `json:"id_token"`
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	AccountID    string `json:"account_id"`
}

type codexAuth struct {
	home      string
	mu        sync.Mutex
	tokens    codexTokens
	accountID string
	email     string
	plan      string
	expires   time.Time
	client    *http.Client // nil means HTTPClient
}

func loadCodexAuth(home string) (*codexAuth, error) {
	a := &codexAuth{home: home}
	if err := a.reload(); err != nil {
		return nil, err
	}
	return a, nil
}

func (a *codexAuth) path() string { return filepath.Join(a.home, "auth.json") }

// who is the account the sign-in is (CodexWho's identity).
func (a *codexAuth) who() string { return a.accountID + a.email }

// errOtherAccount: the home's auth.json is now another account's sign-in
// (a `codex login` there). It is not used for this one: the provider
// moves the home to that account when it reads the homes again.
var errOtherAccount = errors.New("the ChatGPT sign-in there is another account's now")

// reload reads auth.json again; Codex CLI may have refreshed it.
func (a *codexAuth) reload() error {
	b, err := os.ReadFile(a.path())
	if err != nil {
		return err
	}
	var f codexAuthFile
	if err := json.Unmarshal(b, &f); err != nil {
		return err
	}
	if f.AuthMode == "apikey" || f.Tokens == nil || f.Tokens.AccessToken == "" {
		return errors.New("no ChatGPT sign-in")
	}
	claims := jwtClaims(f.Tokens.IDToken)
	authClaims, _ := claims["https://api.openai.com/auth"].(map[string]any)
	account := f.Tokens.AccountID
	if account == "" {
		account, _ = authClaims["chatgpt_account_id"].(string)
	}
	email, _ := claims["email"].(string)
	if a.who() != "" && account+email != a.who() {
		return errOtherAccount
	}
	a.tokens = *f.Tokens
	a.accountID, a.email = account, email
	a.plan, _ = authClaims["chatgpt_plan_type"].(string)
	if exp, ok := jwtClaims(f.Tokens.AccessToken)["exp"].(float64); ok {
		a.expires = time.Unix(int64(exp), 0)
	}
	return nil
}

func (a *codexAuth) Apply(ctx context.Context, h http.Header) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.expires.IsZero() && time.Until(a.expires) < 5*time.Minute {
		if err := a.reload(); errors.Is(err, errOtherAccount) {
			return err
		}
		if time.Until(a.expires) < 5*time.Minute {
			if err := a.refreshLocked(ctx); err != nil {
				return err
			}
		}
	}
	h.Set("Authorization", "Bearer "+a.tokens.AccessToken)
	if a.accountID != "" {
		h.Set("chatgpt-account-id", a.accountID)
	}
	return nil
}

func (a *codexAuth) Refresh(ctx context.Context) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	old := a.tokens.AccessToken
	err := a.reload()
	if errors.Is(err, errOtherAccount) {
		return err
	}
	if err == nil && a.tokens.AccessToken != old && time.Until(a.expires) > 5*time.Minute {
		return nil // Codex CLI refreshed it already
	}
	return a.refreshLocked(ctx)
}

// refreshLocked trades the refresh token for new tokens and writes them back
// to auth.json, unless Codex CLI rotated the refresh token meanwhile.
func (a *codexAuth) refreshLocked(ctx context.Context) error {
	sent := a.tokens.RefreshToken
	body, _ := json.Marshal(map[string]string{
		"client_id": codexClientID, "grant_type": "refresh_token", "refresh_token": sent, "refresh_reason": "proactive_expiry",
	})
	// Never cancelled midway: a rotated token lost in flight is a lost sign-in.
	rctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(rctx, http.MethodPost, codexRefreshURL, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("originator", "codex_cli_rs")
	client := a.client
	if client == nil {
		client = HTTPClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	var out struct {
		IDToken      string `json:"id_token"`
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
		Error        any    `json:"error"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&out)
	if resp.StatusCode != 200 || out.AccessToken == "" {
		return fmt.Errorf("ChatGPT sign-in refresh failed (%d); run `codex login` again", resp.StatusCode)
	}

	raw, err := os.ReadFile(a.path())
	if err != nil {
		return err
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		return err
	}
	toks, _ := doc["tokens"].(map[string]any)
	if toks == nil || toks["refresh_token"] != sent {
		return a.reload() // someone else refreshed; use theirs
	}
	if out.IDToken != "" {
		toks["id_token"] = out.IDToken
	}
	toks["access_token"] = out.AccessToken
	if out.RefreshToken != "" {
		toks["refresh_token"] = out.RefreshToken
	}
	doc["last_refresh"] = time.Now().UTC().Format(time.RFC3339Nano)
	nb, _ := json.MarshalIndent(doc, "", "  ")
	tmp := a.path() + ".paddock.tmp"
	if err := os.WriteFile(tmp, nb, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, a.path()); err != nil {
		return err
	}
	return a.reload()
}

func jwtClaims(tok string) map[string]any {
	parts := strings.Split(tok, ".")
	if len(parts) < 2 {
		return nil
	}
	b, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil
	}
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	return m
}

// Warm starts the account's windows with one tiny turn on its smallest
// model (magpie's codex_warmup.go).
func (p *CodexProvider) Warm(ctx context.Context, a *Account) error {
	model := ""
	for _, m := range p.Models(ctx) {
		if model == "" || (strings.Contains(m, "mini") && !strings.Contains(model, "mini")) {
			model = m
		}
	}
	if model == "" {
		return fmt.Errorf("codex: no model to warm up with")
	}
	body := []byte(`{"model":"` + model + `","input":"hi","reasoning":{"effort":"low"}}`)
	req, err := p.Build(ctx, a, Request{Model: model, Format: Responses, Body: body})
	if err != nil {
		return err
	}
	resp, err := p.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("codex warm-up: HTTP %d: %s", resp.StatusCode, truncateStr(string(b), 300))
	}
	p.Observe(a, resp)
	return nil
}

// CodexClientID is Codex CLI's own OAuth client, which `codex login` signs
// in with.
const CodexClientID = codexClientID

// CodexClientHeaders are the originator and User-Agent Codex CLI sends.
func CodexClientHeaders(h http.Header) {
	h.Set("originator", "codex_cli_rs")
	h.Set("User-Agent", fmt.Sprintf("codex_cli_rs/%s (%s; %s) paddock", codexVersionFloor, osName(), runtime.GOARCH))
}

// CodexSignIn reads the ChatGPT sign-in in home's auth.json: its email
// and plan; an error means there is none.
func CodexSignIn(home string) (email, plan string, err error) {
	a, err := loadCodexAuth(home)
	if err != nil {
		return "", "", err
	}
	return a.email, a.plan, nil
}
