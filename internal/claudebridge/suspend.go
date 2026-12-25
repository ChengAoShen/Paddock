package claudebridge

import (
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Suspending and resuming (省额度): an interactive run kept idle past
// Options.IdleKeep, or let go to make room, is ended, but its session's
// transcript is kept, with what the run was (account, model, effort,
// instructions, tools and its last reply). The conversation's next turn,
// should it match as findIdle matches a live run, starts Claude Code with
// --resume on that session and is sent the new message only, not the
// conversation so far: the account is spared the tokens of telling it all
// again. A suspension is kept for Options.SuspendKeep, then its transcript
// is removed.
//
// A turn told the conversation so far in one message (a full resend) when
// it has a conversation says so: Turn.OnResend and the reply's
// ResendHeader carry why, so the caller can show it.

// ResendHeader is set on a reply whose turn told Claude Code the whole
// conversation again; its value is why.
const ResendHeader = "X-Paddock-Resend"

// Why a turn with a conversation told it all again.
const (
	resendNoRun      = "no run kept the conversation"
	resendNoWaiting  = "no run waits on the tool results"
	resendUnresumed  = "the suspended session couldn't be resumed"
	resendRunGone    = "the run that kept the conversation is gone"
	resendUnqueued   = "the run didn't take a message sent while it worked"
	maxSuspended     = 64
	defaultSuspended = 24 * time.Hour
)

// suspended is an ended interactive run whose session can be resumed.
type suspended struct {
	sid, projects string
	dir           string
	model, effort string
	fast          bool
	thinkOff      bool
	sysHash       string
	toolsHash     string
	web           string
	reply         string
	at            time.Time
	timer         *time.Timer
	// a waiting run's (ended.go): the calls it waited on, the conversation
	// its reply answered, and whether it is a -p session; branch: a copy
	// cut for one run, dropped when that run can't take it
	ids    map[string]bool
	hist   string
	print  bool
	branch bool
	oneOff bool // a one-off ask's (shelveOneOff)
}

// drop removes the session's files: a -p session's alone, as it may be in
// the agent's own project folder, whose other sessions are the person's.
func (s *suspended) drop() {
	if s.print {
		removeSession(s.projects, s.sid)
		return
	}
	dropSessionFiles(s.projects, s.sid)
}

// removeSession removes a session's files and nothing else.
func removeSession(projects, sid string) {
	if sid == "" || strings.ContainsAny(sid, `/\*?[`) {
		return
	}
	m, _ := filepath.Glob(filepath.Join(projects, "*", sid+"*"))
	for _, f := range m {
		_ = os.RemoveAll(f)
	}
}

// suspensionLocked is what to keep of r as it ends idle, nil when it can't
// be resumed: r.mu is held. Its session's files are then kept as it ends.
func (r *run) suspensionLocked() *suspended {
	if r.state != stIdle || r.reply == "" {
		return nil
	}
	sid, projects, keep := r.sessionLocked()
	if sid == "" {
		return nil
	}
	keep()
	return &suspended{sid: sid, projects: projects, dir: r.dir, model: r.model, effort: r.effort, fast: r.fast, thinkOff: r.thinkOff,
		sysHash: r.sysHash, toolsHash: r.toolsHash, web: r.web, reply: r.reply, at: time.Now(), print: !r.tui}
}

// One-off asks (magpie's shelveOneOff): a request with no tools and no
// reply yet is mostly asked once and never followed (a title, a summary,
// a classifier's verdict), and a run kept idle for it held a place for
// IdleKeep for nothing. Its run ends once it has answered, its session
// suspended, so a conversation that does go on (one whose client offers no
// tools) resumes it rather than being told it all; at most oneOffMost such
// suspensions are kept, the oldest let go first.
const oneOffMost = 16

// isOneOff says t is a one-off ask.
func isOneOff(t Turn) bool {
	return !hasHistory(t) && len(agentTools(t.Req.Tools)) == 0 && webSearchTool(t.Req.Tools) == ""
}

// shelveOneOff ends r, a one-off ask's run that has answered, suspending
// it; false when it isn't one, or can't be suspended (it is kept idle).
func (r *run) shelveOneOff() bool {
	r.b.mu.Lock()
	r.mu.Lock()
	if !r.oneOff || r.state == stDead {
		r.mu.Unlock()
		r.b.mu.Unlock()
		return false
	}
	r.oneOff = false
	r.state = stIdle
	s := r.suspensionLocked()
	if s == nil {
		r.mu.Unlock()
		r.b.mu.Unlock()
		return false
	}
	s.oneOff = true
	r.state = stDead
	r.stopTimer()
	r.b.recordStopLocked(r.session, "one-off ask answered")
	r.mu.Unlock()
	r.b.mu.Unlock()
	r.b.addSuspended(s)
	r.proc.Kill()
	return true
}

// idleOut ends a run kept idle too long, suspending it.
func (r *run) idleOut() {
	r.b.mu.Lock()
	r.mu.Lock()
	if r.state != stIdle {
		r.mu.Unlock()
		r.b.mu.Unlock()
		return
	}
	s := r.suspensionLocked()
	r.state = stDead
	r.stopTimer()
	r.b.recordStopLocked(r.session, "idle expired")
	r.mu.Unlock()
	r.b.mu.Unlock()
	r.b.addSuspended(s)
	if r.proc != nil {
		r.proc.Kill()
	}
}

// addSuspended keeps s for SuspendKeep, the oldest let go past
// maxSuspended.
func (b *Bridge) addSuspended(s *suspended) {
	if s == nil || sessionFile(s.projects, s.sid) == "" {
		return
	}
	if s.branch {
		s.drop() // a copy for one run, which never took it
		return
	}
	var drop []*suspended
	b.mu.Lock()
	if old := b.suspended[s.sid]; old != nil && old.timer != nil {
		old.timer.Stop()
	}
	b.suspended[s.sid] = s
	// for what is left of SuspendKeep: one taken up from the last start
	// (persist.go) was suspended a while ago
	s.timer = time.AfterFunc(max(b.opt.SuspendKeep-time.Since(s.at), time.Second), func() { b.expire(s) })
	for oneOffs := 0; ; oneOffs = 0 {
		var oldest *suspended
		for _, o := range b.suspended {
			if o.oneOff {
				oneOffs++
				if oldest == nil || o.at.Before(oldest.at) {
					oldest = o
				}
			}
		}
		if oneOffs <= oneOffMost {
			break
		}
		oldest.timer.Stop()
		delete(b.suspended, oldest.sid)
		drop = append(drop, oldest)
	}
	for len(b.suspended) > maxSuspended {
		var oldest *suspended
		for _, o := range b.suspended {
			if oldest == nil || o.at.Before(oldest.at) {
				oldest = o
			}
		}
		oldest.timer.Stop()
		delete(b.suspended, oldest.sid)
		drop = append(drop, oldest)
	}
	b.mu.Unlock()
	for _, o := range drop {
		o.drop()
	}
	b.opt.Log.Debug("claude bridge: run suspended; its conversation resumes in its session", "account", accountName(s.dir))
}

func (b *Bridge) expire(s *suspended) {
	b.mu.Lock()
	mine := b.suspended[s.sid] == s
	if mine {
		delete(b.suspended, s.sid)
	}
	b.mu.Unlock()
	if mine {
		s.drop()
	}
}

// takeSuspended takes the suspension t's conversation goes on in, as
// findIdle takes a live run; said is the conversation's last reply. Its
// effort is any: the session is resumed at the turn's.
func (b *Bridge) takeSuspended(t Turn, said string, print bool) *suspended {
	if said == "" {
		return nil
	}
	sys, tools, web := hashOf(systemText(t.Req)), toolsKey(t.Req.Tools), webSearchTool(t.Req.Tools)
	b.mu.Lock()
	defer b.mu.Unlock()
	for sid, s := range b.suspended {
		if s.dir == t.ConfigDir && s.model == t.runModel() && s.thinkOff == t.thinkOff() && s.fast == t.Fast && s.sysHash == sys &&
			s.toolsHash == tools && s.web == web && s.reply == said && s.print == print {
			delete(b.suspended, sid)
			s.timer.Stop()
			return s
		}
	}
	return nil
}

// dropSuspended removes every suspension's transcript (Close).
func (b *Bridge) dropSuspended() {
	b.mu.Lock()
	all := b.suspended
	b.suspended = map[string]*suspended{}
	b.mu.Unlock()
	for _, s := range all {
		s.timer.Stop()
		s.drop()
	}
}

// hasHistory says the request has a conversation before its last message.
func hasHistory(t Turn) bool {
	for _, m := range t.Req.Messages {
		if m.Role == "assistant" {
			return true
		}
	}
	return false
}

// resent tells that t's run is told the conversation so far again: in the
// log, to t.OnResend and on the reply (ResendHeader).
func (b *Bridge) resent(t Turn, rep *Reply, why string) *Reply {
	if why == "" || !hasHistory(t) {
		return rep
	}
	b.opt.Log.Info("claude bridge: the conversation is told again in full", "account", accountName(t.ConfigDir), "why", why)
	if t.OnResend != nil {
		t.OnResend(why)
	}
	if rep != nil && rep.Status == 200 {
		if rep.Header == nil {
			rep.Header = map[string][]string{}
		}
		rep.Header.Set(ResendHeader, why)
	}
	return rep
}

// sessionFile is the transcript of a session, "" when there is none.
func sessionFile(projects, sid string) string {
	m, _ := filepath.Glob(filepath.Join(projects, "*", sid+".jsonl"))
	if len(m) == 0 {
		return ""
	}
	return m[0]
}

// sessionSize is how much of a session's transcript is written.
func sessionSize(projects, sid string) int64 {
	if f := sessionFile(projects, sid); f != "" {
		if fi, err := os.Stat(f); err == nil {
			return fi.Size()
		}
	}
	return 0
}
