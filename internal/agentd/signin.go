package agentd

import (
	"encoding/json"
	"os"
	"sync"
	"time"

	"paddock/internal/acp"
	"paddock/internal/agentcfg"
	"paddock/internal/claudeauth"
)

// Who a Claude Code session began on. Claude Code (2.1.333 on) keeps in a
// conversation the account and organization it began under and will not
// send a turn of it from another sign-in, and every Claude Code session
// Paddock runs uses the default home's sign-in (~/.claude): a /login to
// another account anywhere on the machine leaves its running and resumed
// sessions unable to go on. So each session records who it began as; a
// session resumed under another sign-in waits before sending anything,
// and a turn Claude Code refuses keeps its prompt, held, while the user
// chooses (sign back in and retry, Claude Code's own interface in the
// terminal, or a copy of the conversation).
//
// Through the gateway (a custom base URL) Claude Code was not seen to
// refuse (a print-mode run with a stub server, keys and logins changed
// between turns, 2.1.339): there the difference is told, not waited on.

// SignIn is who a Claude Code home is signed in as: identity only, never
// a token.
type SignIn struct {
	Email   string `json:"email,omitempty"`
	Account string `json:"account,omitempty"` // the account's id
	Org     string `json:"org,omitempty"`     // the organization's id
	OrgName string `json:"org_name,omitempty"`
}

// Same: a and b are one account of one organization.
func (a *SignIn) Same(b *SignIn) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Account == b.Account && a.Org == b.Org
}

// EventAccount says a Claude Code session's sign-in is not the one it
// began on: AccountEvent.
const EventAccount = "account"

// AccountEvent is EventAccount's data. State is "changed" (resumed or
// listed under another sign-in) or "refused" (Claude Code would not send
// a turn); Held: the session's prompts wait for the user (Retry, which is
// resuming the queue, sends them).
type AccountEvent struct {
	State     string  `json:"state"`
	Message   string  `json:"message,omitempty"`
	StartedAs *SignIn `json:"started_as,omitempty"`
	Now       *SignIn `json:"now,omitempty"`
	Held      bool    `json:"held,omitempty"`
	Prompt    string  `json:"prompt,omitempty"` // the refused prompt's id, held in the queue
}

// claudeCode: agent a runs Claude Code (its adapter or Paddock's driver).
func claudeCode(a Agent) bool { return a.ID == "claude" || a.Native == "claude" }

// signInCache keeps the default home's sign-in for a few seconds: it is
// read for every session listed.
type signInCache struct {
	mu  sync.Mutex
	at  time.Time
	val *SignIn
}

const signInFresh = 3 * time.Second

// currentSignIn is who Claude Code's default home is signed in as now;
// nil when not signed in (or unreadable).
func (m *Manager) currentSignIn() *SignIn {
	c := &m.signIns
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.at.IsZero() && time.Since(c.at) < signInFresh {
		return c.val
	}
	read := m.opts.SignIn
	if read == nil {
		read = readClaudeSignIn
	}
	c.val, c.at = read(), time.Now()
	return c.val
}

// readClaudeSignIn reads the default home's identity (its state file's
// oauthAccount), as the gateway does for its Claude accounts.
func readClaudeSignIn() *SignIn { return readSignIn("") }

// readSignIn is who Claude Code's home is signed in as ("" its default
// home); nil when not signed in (or unreadable).
var readSignIn = func(home string) *SignIn {
	in, err := claudeauth.ReadInfo(home)
	if err != nil {
		return nil
	}
	return &SignIn{Email: in.Email, Account: in.Account, Org: in.Org, OrgName: in.OrgName}
}

// signInNow is who the home meta's program runs on is signed in as now:
// its account's home (a direct session on an account Paddock signed in
// to), else the default home.
func (m *Manager) signInNow(meta Meta) *SignIn {
	if a := meta.Account; a != nil && a.Home != "" && !meta.Gateway {
		return readSignIn(a.Home)
	}
	return m.currentSignIn()
}

// withSignInNow fills meta.SignInNow when the default home is signed in
// as someone else than the session began as.
func (m *Manager) withSignInNow(meta Meta) Meta {
	if meta.SignIn == nil {
		return meta
	}
	if now := m.signInNow(meta); now != nil && !now.Same(meta.SignIn) {
		meta.SignInNow = now
	}
	return meta
}

// adoptSignIn makes the current sign-in the one meta goes on with: the
// user chose it (in Claude Code's own interface, or by sending again).
func (m *Manager) adoptSignIn(meta *Meta) {
	if meta.SignIn == nil {
		return
	}
	if now := m.signInNow(*meta); now != nil {
		meta.SignIn = now
	}
	meta.SignInNow = nil
}

// checkSignIn is run as a Claude Code session resumes: under another
// sign-in than it began on, a direct session's prompts wait (Claude Code
// would refuse them) and a session through the gateway is told.
func (s *Session) checkSignIn() {
	s.mu.Lock()
	meta := s.meta
	s.mu.Unlock()
	if meta.SignIn == nil {
		return
	}
	now := s.m.signInNow(meta)
	if now == nil || now.Same(meta.SignIn) {
		return
	}
	held := !meta.Gateway
	if held {
		s.mu.Lock()
		s.signInHold = true
		s.publishQueueLocked()
		s.mu.Unlock()
	}
	s.publish(EventAccount, AccountEvent{State: "changed", StartedAs: meta.SignIn, Now: now, Held: held})
}

// refused handles a turn Claude Code would not send: nothing reached the
// model, so p goes back to the front of the queue, held, marked as sent
// before (the conversation has it already), and the user is told.
func (s *Session) refused(p PromptRecord, err error) {
	p.Retry = true
	s.mu.Lock()
	s.meta.Turns--
	s.queue = append([]PromptRecord{p}, s.queue...)
	s.signInHold, s.paused = true, true
	meta := s.meta
	s.publishQueueLocked()
	s.mu.Unlock()
	s.publish(EventAccount, AccountEvent{State: "refused", Message: err.Error(), StartedAs: meta.SignIn, Now: s.m.signInNow(meta),
		Held: true, Prompt: p.ID})
}

// refusal: err is Claude Code refusing the turn for the sign-in.
func refusal(err error) bool { return err != nil && acp.ErrorKind(err) == acp.ErrorKindAccount }

// userClaudeDefaultMode reads the one key permissions.defaultMode of the
// person's own Claude Code settings ("" when unset or "default"). Nothing
// else of the file is read into memory.
func userClaudeDefaultMode() string {
	b, err := os.ReadFile(agentcfg.Find("claude").Files(agentcfg.System()).Config)
	if err != nil {
		return ""
	}
	var v struct {
		Permissions struct {
			DefaultMode string `json:"defaultMode"`
		} `json:"permissions"`
	}
	if json.Unmarshal(b, &v) != nil || v.Permissions.DefaultMode == "default" {
		return ""
	}
	return v.Permissions.DefaultMode
}
