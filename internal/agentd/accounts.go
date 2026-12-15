package agentd

// Accounts of direct sessions. A session of Claude Code or Codex on its
// own vendor's model runs direct, on one account's sign-in home
// (Meta.Account): its own login (~/.claude, ~/.codex) or one Paddock
// signed in to (<home>/accounts/<kind>/…). Which one is the gateway's to
// say (gateway direct.go: the pool's ordering, the person's 先用 / 正常 /
// 最后用, the vendor's accounts only), asked when the session starts.
//
// When a turn ends because the account ran out, the gateway is told, and
// the session moves to the next account that can go on: the program is
// started again in that account's home and resumes the same conversation
// (every account home shares the program's conversation folders:
// providers.ShareHistory), with a line in the conversation saying so, and
// a short "continue". With none left the session waits until the first
// one is back and goes on by itself (allowance.go). An account the person
// pinned is never left; one they chose for the next turn is moved to at
// the turn's end.
//
// Claude Code may not let a conversation go on under another sign-in
// (signin.go). When it refuses the first turn after a move, the session
// goes on through the gateway held to the vendor's accounts (/only/<kind>):
// the same program and conversation, and Claude Code then sees the
// gateway, not a sign-in, so it does not refuse again.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"paddock/internal/agentcfg"
	"paddock/internal/netproxy"
	"paddock/internal/providers"
)

// SessionAccount is the account a direct session runs on (Meta.Account).
type SessionAccount struct {
	// Kind is the vendor (claude, codex, antigravity); Key the account at
	// the gateway ("provider/account", "" when it was not reached).
	Kind  string `json:"kind"`
	Key   string `json:"key,omitempty"`
	Label string `json:"label,omitempty"`
	// Home is the sign-in home the program runs on ("" its own default:
	// Own).
	Home string `json:"home,omitempty"`
	Own  bool   `json:"own,omitempty"`
	// Pinned: the person chose this account for the conversation; it is
	// never left for another.
	Pinned bool `json:"pinned,omitempty"`
	// Next is the account the person asked to move to when the running
	// turn ends ("auto" back to the automatic choice).
	Next string `json:"next,omitempty"`
	// Moved: the session came to this account from another one (it was
	// started again on it); cleared once a turn of it went through.
	Moved string `json:"moved,omitempty"`
}

// EventAccountSwitch is a direct session moving to another account, or
// to another way of reaching its model: AccountSwitch.
const EventAccountSwitch = "account_switch"

// AccountSwitch is EventAccountSwitch's data: one line in the
// conversation ("已从 A 换到 B（A 的 5 小时额度用完，16:00 恢复）").
type AccountSwitch struct {
	// From and To are the accounts' names; Route is "gateway" when the
	// session now goes through the gateway, "direct" when it is back on
	// its own vendor; Model the model it runs on then.
	From  string `json:"from,omitempty"`
	To    string `json:"to,omitempty"`
	Route string `json:"route,omitempty"`
	Model string `json:"model,omitempty"`
	// Why: quota (From ran out; Window which one, Until when it is back),
	// person (chosen), back (allowance is back: the best account now),
	// refused (Claude Code would not go on on To's sign-in) or model (a
	// model of another vendor was chosen, or the own one again).
	Why    string    `json:"why"`
	Window string    `json:"window,omitempty"`
	Until  time.Time `json:"until,omitzero"`
}

// directAcct and directPick are the gateway's DirectAccount and
// DirectPick, as read here.
type directAcct struct {
	Provider string    `json:"provider"`
	ID       string    `json:"id"`
	Label    string    `json:"label"`
	Home     string    `json:"home"`
	Own      bool      `json:"own"`
	Used     float64   `json:"used"`
	Reset    time.Time `json:"reset"`
	Usable   bool      `json:"usable"`
	Until    time.Time `json:"until"`
	Why      string    `json:"why"`
}

func (a directAcct) key() string { return a.Provider + "/" + a.ID }

type directPick struct {
	Kind       string       `json:"kind"`
	Accounts   []directAcct `json:"accounts"`
	Next       string       `json:"next"`
	Until      time.Time    `json:"until"`
	AutoSwitch *bool        `json:"auto_switch"` // nil from a gateway before 0.0.22: on
}

func (p directPick) find(key string) (directAcct, bool) {
	for _, a := range p.Accounts {
		if a.key() == key {
			return a, true
		}
	}
	return directAcct{}, false
}

// autoSwitch: the person lets direct sessions of the vendor move to the
// next account (the Quotas page's 用完自动换下一个; on unless turned off).
func (p directPick) autoSwitch() bool { return p.AutoSwitch == nil || *p.AutoSwitch }

// askDirect is the gateway's pick of kind's accounts for model; avoid are
// accounts not to take now.
var askDirect = func(base, kind, model string, avoid ...string) (directPick, bool) {
	var p directPick
	if base == "" {
		return p, false
	}
	q := url.Values{"kind": {kind}}
	if model != "" {
		q.Set("model", model)
	}
	for _, a := range avoid {
		q.Add("avoid", a)
	}
	ok := gatewayCall(context.Background(), "GET", base, "/paddock/direct?"+q.Encode(), &p)
	return p, ok
}

// gatewayPost sends body as JSON to the gateway at base, like gatewayCall.
var gatewayPost = func(base, path string, body any) bool {
	if base == "" {
		return false
	}
	b, _ := json.Marshal(body)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "POST", base+path, bytes.NewReader(b))
	if err != nil {
		return false
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := netproxy.Local.Do(req)
	if err != nil {
		return false
	}
	resp.Body.Close()
	return resp.StatusCode == http.StatusOK
}

// accountFor is the account a new direct session of agent on model
// starts on: pin (a "provider/account" key the person chose), else the
// gateway's next. The vendor's own login when the gateway cannot be
// asked, and for a vendor whose program keeps one login per machine
// (Antigravity: not switched, shown).
func (m *Manager) accountFor(agent, model, pin string) *SessionAccount {
	kind := accountKind(agent)
	if kind == "" || m.wiredByPaddock(agent) {
		return nil
	}
	own := &SessionAccount{Kind: kind, Own: true}
	p, ok := askDirect(m.opts.Gateway, kind, model)
	if !ok || len(p.Accounts) == 0 {
		return own
	}
	if agentcfg.SwitchKind(agent) == "" && providers.ProgramHomeOf(agentcfg.CanonicalID(agent)) == nil {
		for _, a := range p.Accounts {
			if a.Own {
				return accountOf(kind, a)
			}
		}
		return own
	}
	if pin != "" {
		if a, ok := p.find(pin); ok {
			sa := accountOf(kind, a)
			sa.Pinned = true
			return sa
		}
	}
	if a, ok := p.find(p.Next); ok {
		return accountOf(kind, a)
	}
	// None can go on now: the first back (the turn will wait for it).
	return accountOf(kind, p.Accounts[0])
}

func accountOf(kind string, a directAcct) *SessionAccount {
	sa := &SessionAccount{Kind: kind, Key: a.key(), Label: a.Label, Own: a.Own}
	if !a.Own {
		sa.Home = a.Home
	}
	return sa
}

// accountEnv puts meta's account into the environment of its program: the
// account's sign-in home (its conversation folders shared first). The
// own login needs nothing: the program's default home is its own.
func (m *Manager) accountEnv(meta Meta, env map[string]string) {
	a := meta.Account
	if a == nil || a.Home == "" || meta.Gateway || !IsLocalNode(meta.Node) {
		return
	}
	v := homeVar(a.Kind)
	if v == "" {
		return
	}
	if err := providers.ShareHistory(a.Kind, a.Home, providers.DefaultHome(a.Kind)); err != nil {
		m.log.Warn("sharing an account's conversations", "session", meta.ID, "home", a.Home, "err", err)
	}
	env[v] = a.Home
}

// homeVar is the variable that names kind's sign-in home.
func homeVar(kind string) string {
	switch kind {
	case "claude":
		return "CLAUDE_CONFIG_DIR"
	case "codex":
		return "CODEX_HOME"
	}
	if h := providers.ProgramHomeKind(kind); h != nil {
		return h.Variable()
	}
	return ""
}

// accountKind is the kind of the accounts a direct session of agent runs
// on: its vendor's (claude, codex, antigravity), or the kind of the
// program's saved accounts (providers.ProgramHomes: home-kimi, grok…);
// "" for a program that has neither.
func accountKind(agent string) string {
	if k := agentcfg.Vendor(agent); k != "" {
		return k
	}
	if h := providers.ProgramHomeOf(agentcfg.CanonicalID(agent)); h != nil {
		return h.Kind
	}
	return ""
}

// movesAccount: a running conversation of agent moves to another account
// (the program started again in that account's home, resuming it):
// Claude Code and Codex. A program of providers.ProgramHomes is not moved
// (docs/AGENTS.md, 各程序的账号): its new conversations start on the next
// account, and one that ran out waits for its own.
func movesAccount(agent string) bool { return agentcfg.SwitchKind(agent) != "" }

// wiredByPaddock: Paddock pointed the program's own config at the gateway
// (`paddock use`): its sessions go there, and the program's other homes
// would not carry that config, so it runs on its own home only.
func (m *Manager) wiredByPaddock(agent string) bool {
	if providers.ProgramHomeOf(agentcfg.CanonicalID(agent)) == nil {
		return false
	}
	man, _ := agentcfg.LoadManifest(agentcfg.System(), agentcfg.CanonicalID(agent))
	return man != nil
}

// directRanOut handles a direct session's turn that ended for want of
// allowance (o): the gateway is told, and the session moves to the next
// account (to, the move to make once the turn has ended) or waits for
// the first one back (wait). Both nil: nothing for Paddock to do (not a
// direct session on an account; the person turned moving off and the
// vendor told no time).
func (s *Session) directRanOut(o *Outage) (to *directAcct, wait *AllowanceWait) {
	meta := s.Meta()
	a := meta.Account
	if a == nil || meta.Gateway || a.Kind == "" || !IsLocalNode(meta.Node) {
		return nil, nil
	}
	base := s.m.opts.Gateway
	gatewayPost(base, "/paddock/direct/spent", map[string]any{"kind": a.Kind, "account": a.Key, "home": a.Home, "model": meta.Model, "until": o.Until})
	p, ok := askDirect(base, a.Kind, meta.Model, a.Key)
	if ok && !a.Pinned && movesAccount(meta.Agent) && p.autoSwitch() {
		if n, found := p.find(p.Next); found && n.key() != a.Key {
			return &n, nil
		}
	}
	note := ""
	if !movesAccount(meta.Agent) {
		if n, found := p.find(p.Next); ok && found && n.key() != a.Key && n.Usable {
			// the program cannot take this conversation to another account:
			// it waits for this one; a new conversation starts on the next
			note = "This program cannot move a conversation to another account: it goes on when this account is back. New conversations start on " + n.Label + "."
		}
	}
	until := o.Until
	if a.Pinned || !p.autoSwitch() || !movesAccount(meta.Agent) {
		if cur, found := p.find(a.Key); found && !cur.Until.IsZero() && (until.IsZero() || cur.Until.Before(until)) {
			until = cur.Until
		}
	} else if !p.Until.IsZero() {
		until = p.Until
	}
	if until.IsZero() || until.Before(time.Now()) {
		until = time.Now().Add(allowanceFallback)
	}
	w := &AllowanceWait{Model: meta.Model, Until: until, Message: strings.TrimSpace(o.Reason + " " + note)}
	for _, x := range p.Accounts {
		if !x.Usable {
			w.Resting = append(w.Resting, AllowanceRest{Provider: x.Provider, Account: x.Label, Why: "used_up", Until: x.Until})
		}
	}
	return nil, w
}

// directTurned tells the gateway that a turn of a direct session on an
// account ended, so it reads that account's usage (gateway usagewhen.go:
// at most once per few minutes an account). Not waited on.
func (s *Session) directTurned() {
	meta := s.Meta()
	a := meta.Account
	if a == nil || meta.Gateway || a.Kind == "" || !IsLocalNode(meta.Node) {
		return
	}
	go gatewayPost(s.m.opts.Gateway, "/paddock/direct/turned", map[string]any{"kind": a.Kind, "account": a.Key, "home": a.Home})
}

// windowOf names the window an outage's words are about: "5h", "week".
func windowOf(text string) string {
	t := strings.ToLower(text)
	switch {
	case strings.Contains(t, "week") || strings.Contains(t, "seven_day") || strings.Contains(t, "7-day"):
		return "week"
	case strings.Contains(t, "5-hour") || strings.Contains(t, "5 hour") || strings.Contains(t, "five_hour") || strings.Contains(t, "5h"):
		return "5h"
	}
	return ""
}

// errNotLive: the session stopped meanwhile.
var errNotLive = errors.New("the session is not running")

// moveSession starts session id's program again with its meta changed
// (another account, another way to its model) and the same conversation
// resumed; sw is told in the conversation, and then, when goOn, a short
// "continue" is sent. What waited in the queue waits again.
func (m *Manager) moveSession(id string, change func(*Meta), sw AccountSwitch, goOn bool) error {
	s := m.get(id)
	if s == nil {
		return errNotLive
	}
	s.mu.Lock()
	queue := slices.Clone(s.queue)
	s.queue = nil
	s.mu.Unlock()
	s.stop()
	meta, err := m.store.Load(id)
	if err != nil {
		return err
	}
	change(&meta)
	meta.Allowance = nil
	if err := m.store.Save(meta); err != nil {
		return err
	}
	if _, err := m.Resume(context.Background(), id); err != nil {
		return err
	}
	ns := m.get(id)
	if ns == nil {
		return errNotLive
	}
	ns.publish(EventAccountSwitch, sw)
	for _, p := range queue {
		_ = ns.enqueue(p, false)
	}
	if goOn {
		_ = ns.enqueue(PromptRecord{Text: AccountContinue, Origin: OriginAllowance}, true)
	}
	return nil
}

// AccountContinue is what Paddock sends the agent after moving it to
// another account: the conversation goes on where it stopped.
const AccountContinue = "The conversation moved to another account. Continue where you left off."

// switchAccount moves session id to account to (a pick's account), for
// why; goOn sends the "continue".
func (m *Manager) switchAccount(id string, to directAcct, why string, o *Outage, goOn bool) error {
	s := m.get(id)
	if s == nil {
		return errNotLive
	}
	meta := s.Meta()
	from := meta.Account
	sw := AccountSwitch{To: to.Label, Why: why, Model: meta.Model}
	if from != nil {
		sw.From = from.Label
		if from.Own && sw.From == "" {
			sw.From = "own"
		}
	}
	if o != nil {
		sw.Until, sw.Window = o.Until, windowOf(o.Reason)
	}
	pinned := from != nil && from.Pinned && why == "person"
	return m.moveSession(id, func(meta *Meta) {
		kind := accountKind(meta.Agent)
		na := accountOf(kind, to)
		na.Pinned = pinned
		if from != nil {
			na.Moved = from.Key
		}
		meta.Account = na
		meta.SignIn = signInAt(na.Home, meta)
	}, sw, goOn)
}

// signInAt is who the home is signed in as (Claude Code: the identity its
// conversations are held to), for meta; meta's own when unknown.
func signInAt(home string, meta *Meta) *SignIn {
	if meta.SignIn == nil {
		return nil
	}
	if in := readSignIn(home); in != nil {
		return in
	}
	return meta.SignIn
}

// afterTurn makes the move a turn's end called for: to (the account ran
// out) or the person's Next. Run once the turn has ended, off the turn's
// goroutine (the move stops the program).
func (s *Session) afterTurn(to *directAcct, o *Outage) {
	id := s.Meta().ID
	if to == nil && s.bypassAfterTurn() { // programquirks.go
		return
	}
	s.mu.Lock()
	model := s.routeModel
	s.routeModel = ""
	if model != "" && to == nil {
		s.moving = true
	}
	s.mu.Unlock()
	if model != "" && to == nil {
		go func() {
			if err := s.m.routeTo(id, model); err != nil {
				s.m.log.Warn("moving to the model chosen", "session", id, "err", err)
				s.mu.Lock()
				s.moving = false
				s.mu.Unlock()
				s.poke()
			}
		}()
		return
	}
	if to != nil {
		go func() {
			if err := s.m.switchAccount(id, *to, "quota", o, true); err != nil {
				s.m.log.Warn("moving to another account", "session", id, "err", err)
				s.mu.Lock()
				s.moving = false
				s.mu.Unlock()
				s.poke()
			}
		}()
		return
	}
	meta := s.Meta()
	if meta.Account == nil || meta.Account.Next == "" {
		return
	}
	next := meta.Account.Next
	s.mu.Lock()
	s.changeAccountLocked(func(a *SessionAccount) { a.Next = "" })
	s.moving = next != "auto"
	s.mu.Unlock()
	go s.m.applyNext(id, next)
}

// applyNext moves session id the way the person chose for the next turn:
// to account key, or back to the automatic choice ("auto").
func (m *Manager) applyNext(id, key string) {
	s := m.get(id)
	if s == nil {
		return
	}
	moved := false
	defer func() {
		if !moved { // still this session: what waited goes on
			s.mu.Lock()
			s.moving = false
			s.mu.Unlock()
			s.poke()
		}
	}()
	meta := s.Meta()
	a := meta.Account
	if a == nil {
		return
	}
	if key == "auto" {
		s.mu.Lock()
		s.changeAccountLocked(func(a *SessionAccount) { a.Pinned = false })
		s.mu.Unlock()
		s.save()
		return
	}
	if key == a.Key {
		s.mu.Lock()
		s.changeAccountLocked(func(a *SessionAccount) { a.Pinned = true })
		s.mu.Unlock()
		s.save()
		return
	}
	p, _ := askDirect(m.opts.Gateway, a.Kind, meta.Model)
	to, ok := p.find(key)
	if !ok {
		s.publish(EventNotice, map[string]string{"message": "The account chosen for the next turn is gone: " + key})
		return
	}
	s.mu.Lock()
	s.changeAccountLocked(func(a *SessionAccount) { a.Pinned = true })
	s.mu.Unlock()
	moved = true
	if err := m.switchAccount(id, to, "person", nil, false); err != nil {
		m.log.Warn("moving to the account chosen", "session", id, "err", err)
	}
}

// backOnAllowance runs when a direct session's wait is over: it goes on
// on the best account now (moved there when that is another), else as
// it was. It reports whether it moved the session (then it has sent the
// "continue" itself).
func (s *Session) backOnAllowance() bool {
	meta := s.Meta()
	a := meta.Account
	if a == nil || a.Pinned || meta.Gateway || agentcfg.SwitchKind(meta.Agent) == "" {
		return false
	}
	p, ok := askDirect(s.m.opts.Gateway, a.Kind, meta.Model)
	if !ok || p.Next == "" || p.Next == a.Key || !p.autoSwitch() {
		return false
	}
	to, _ := p.find(p.Next)
	id := meta.ID
	go func() {
		if err := s.m.switchAccount(id, to, "back", nil, true); err != nil {
			s.m.log.Warn("moving to an account back in allowance", "session", id, "err", err)
		}
	}()
	return true
}

// refusedAfterMove handles Claude Code refusing the first turn after the
// session moved to another account (it holds a conversation to the
// sign-in it began on): the session goes on through the gateway, held to
// the vendor's accounts, with the refused prompt sent again. It reports
// whether it did.
func (s *Session) refusedAfterMove(p PromptRecord) bool {
	meta := s.Meta()
	a := meta.Account
	kind := agentcfg.SwitchKind(meta.Agent)
	if a == nil || a.Moved == "" || meta.Gateway || kind == "" || s.m.opts.Gateway == "" {
		return false
	}
	id := meta.ID
	sw := AccountSwitch{From: a.Label, Route: "gateway", Why: "refused", Model: meta.Model}
	s.mu.Lock()
	s.meta.Turns--
	s.moving = true
	s.mu.Unlock()
	go func() {
		err := s.m.moveSession(id, func(meta *Meta) {
			meta.Gateway, meta.Only = true, kind
		}, sw, false)
		if err != nil {
			s.m.log.Warn("going on through the gateway", "session", id, "err", err)
			return
		}
		if ns := s.m.get(id); ns != nil {
			p.Retry = false
			_ = ns.enqueue(p, true)
		}
	}()
	return true
}

// changeAccountLocked changes the session's account on a copy: a Meta
// taken before (to save, to send) keeps the account as it was then. The
// caller holds s.mu.
func (s *Session) changeAccountLocked(f func(a *SessionAccount)) {
	if s.meta.Account == nil {
		return
	}
	a := *s.meta.Account
	f(&a)
	s.meta.Account = &a
}

// turnWent clears Moved once a turn on the new account went through.
func (s *Session) turnWent() {
	s.mu.Lock()
	if a := s.meta.Account; a != nil && a.Moved != "" {
		s.changeAccountLocked(func(a *SessionAccount) { a.Moved = "" })
	}
	s.mu.Unlock()
}

// routeChange says how choosing model moves session meta: "gateway"
// (a direct session given another vendor's model or a group), "direct"
// (a session through the gateway given its program's own model), or ""
// (the model is taken in place, as before). Only programs Paddock starts
// on the gateway itself, with a vendor of their own.
func routeChange(meta Meta, model string) string {
	if agentcfg.Vendor(meta.Agent) == "" || !agentcfg.LaunchWired(meta.Agent) || !IsLocalNode(meta.Node) {
		return ""
	}
	switch {
	case !meta.Gateway && agentcfg.Borrowed(meta.Agent, model):
		return "gateway"
	case meta.Gateway && agentcfg.OwnRef(meta.Agent, model):
		return "direct"
	}
	return ""
}

// routeByModel moves the session when model is reached another way
// (routeChange): now when it is idle, when its turn ends when it is
// running. handled: the model is not set in place.
func (s *Session) routeByModel(model string) (Meta, bool, error) {
	meta := s.Meta()
	if routeChange(meta, model) == "" {
		return Meta{}, false, nil
	}
	s.mu.Lock()
	busy := s.running || s.meta.Status == StatusRunning || s.meta.Status == StatusWaiting
	if busy {
		s.routeModel = model
	}
	s.mu.Unlock()
	if busy {
		return s.Meta(), true, nil
	}
	if err := s.m.routeTo(meta.ID, model); err != nil {
		return Meta{}, true, err
	}
	m, err := s.m.Session(meta.ID)
	return m, true, err
}

// routeTo starts session id's program again on model, the other way:
// through the gateway for another vendor's model (the account its
// business), direct for its own (on the account chosen now). The same
// conversation is resumed; a line says so.
func (m *Manager) routeTo(id, model string) error {
	s := m.get(id)
	if s == nil {
		return errNotLive
	}
	meta := s.Meta()
	way := routeChange(meta, model)
	if way == "" {
		return nil
	}
	sw := AccountSwitch{Route: way, Why: "model", Model: model}
	var na *SessionAccount
	if way == "direct" {
		own := agentcfg.OwnModel(meta.Agent, model)
		na = m.accountFor(meta.Agent, own, "")
		if na != nil {
			sw.To = na.Label
			na.Moved = "gateway" // Claude Code may hold the conversation to the sign-in it began on
		}
		sw.Model = own
	} else if a := meta.Account; a != nil {
		sw.From = a.Label
	}
	return m.moveSession(id, func(meta *Meta) {
		if way == "gateway" {
			meta.Gateway, meta.Only, meta.Model, meta.Account = true, "", model, nil
			return
		}
		meta.Gateway, meta.Only, meta.Model, meta.Account = false, "", agentcfg.OwnModel(meta.Agent, model), na
		if na != nil {
			meta.SignIn = signInAt(na.Home, meta)
		}
	}, sw, false)
}

// SetAccount is the person's choice of account for session id: key (a
// "provider/account" of the session's vendor) from the next turn on, or
// "auto". An idle session moves now; a running one when its turn ends.
func (m *Manager) SetAccount(ctx context.Context, id, key string) (Meta, error) {
	if r := m.remote(id); r != nil {
		return Meta{}, badRequest(errors.New("the account of a session on another machine is chosen there"))
	}
	s, err := m.mustLive(id)
	if err != nil {
		return Meta{}, err
	}
	meta := s.Meta()
	if meta.Account == nil || meta.Gateway {
		return Meta{}, badRequest(errors.New("only a direct session runs on one account"))
	}
	if key == "" {
		return Meta{}, badRequest(errors.New(`account is a "provider/account" or "auto"`))
	}
	if key != "auto" && providers.ProgramHomeOf(agentcfg.CanonicalID(meta.Agent)) != nil && !movesAccount(meta.Agent) {
		return Meta{}, badRequest(fmt.Errorf("%s cannot move a conversation to another account: start a new conversation on it", s.agent.Name))
	}
	if key != "auto" && agentcfg.SwitchKind(meta.Agent) == "" {
		return Meta{}, badRequest(fmt.Errorf("%s keeps one sign-in per machine: it cannot move to another account", s.agent.Name))
	}
	s.mu.Lock()
	busy := s.meta.Status == StatusRunning || s.meta.Status == StatusWaiting
	if busy {
		s.changeAccountLocked(func(a *SessionAccount) { a.Next = key })
	}
	s.mu.Unlock()
	if busy {
		s.save()
		return s.Meta(), nil
	}
	m.applyNext(id, key)
	return m.Session(id)
}

// observeLimits passes what a program told of its account's windows (a
// built-in driver's rate_limits update) to the gateway: its fallback when
// the vendor's usage endpoint tells nothing.
func (s *Session) observeLimits(raw json.RawMessage) {
	meta := s.Meta()
	a := meta.Account
	if a == nil || meta.Gateway {
		return
	}
	var u struct {
		Limits []struct {
			Name     string  `json:"name"`
			Minutes  int     `json:"minutes"`
			Used     float64 `json:"usedPercent"`
			ResetsAt int64   `json:"resetsAt"`
			Status   string  `json:"status"`
		} `json:"limits"`
	}
	if json.Unmarshal(raw, &u) != nil || len(u.Limits) == 0 {
		return
	}
	var ws []map[string]any
	for _, l := range u.Limits {
		w := map[string]any{"name": l.Name, "minutes": l.Minutes, "used_percent": l.Used, "rejected": l.Status == "rejected"}
		if l.ResetsAt > 0 {
			w["resets_at"] = time.Unix(l.ResetsAt, 0).UTC()
		}
		ws = append(ws, w)
	}
	go gatewayPost(s.m.opts.Gateway, "/paddock/direct/observed", map[string]any{"kind": a.Kind, "account": a.Key, "home": a.Home, "windows": ws})
}
