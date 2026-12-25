// Package claudebridge serves Anthropic Messages requests from any agent
// on a Claude subscription by driving the locally installed, signed-in
// `claude` binary (Claude Code), as magpie's Claude subscription bridge
// does (github.com/yetone/magpie, MIT; internal/gateway/claude_subscription.go
// and internal/claudetui). The approach, ported and cut down:
//
//   - Each conversation gets a Claude Code process run in print mode with
//     stream-json in and out (`claude -p --input-format stream-json
//     --output-format stream-json --include-partial-messages`), no built-in
//     tools (`--tools ""`, denied besides: toolArgs), the caller's
//     instructions as its system prompt, and one MCP server: this
//     package's, over loopback HTTP, offering the calling agent's tools. A
//     request offering Anthropic's web search gets Claude Code's WebSearch
//     too, its results told as the server tool's blocks (search.go).
//   - Claude Code's raw API stream events are relayed as the reply. When the
//     model calls one of the agent's tools, the reply ends with stop_reason
//     tool_use and the run waits inside the MCP tools/call; the agent runs
//     the tool and sends its result in its next request, which is matched
//     to the waiting run by tool_use id and answered there, so the run goes
//     on with the prompt cache it has.
//   - A run offers the tools of the request it started with, deferred ones
//     included (it has no tool search). Claude Code's tool search sends an
//     MCP tool's definition only once its ToolSearch has loaded it: the
//     request bringing a tool a run lacks goes to a new run, told the
//     conversation so far, the ToolSearch result naming the tool as the
//     run calls it.
//   - After a reply that calls no tool the run is kept idle for a while, and
//     a next turn whose last reply is the one it gave goes on in it.
//   - An interactive run kept idle too long, or let go to make room, is
//     suspended: its session's transcript is kept, and the conversation's
//     next turn resumes it (claude --resume) and sends the new message
//     only (suspend.go).
//   - With no run to go on in (a restart, a run ended), a new one is told
//     the conversation so far in one message, as magpie's renderClaudePrompt
//     tells it; the reply says so (ResendHeader, Turn.OnResend).
//   - Claude Code's rate_limit_event carries the account's plan windows,
//     which are handed to the caller (Turn.OnLimits).
//
// Each account is a CLAUDE_CONFIG_DIR ("" for Claude Code's default home).
//
// By default a run is Claude Code's interactive mode, not -p (tui.go, as
// magpie's default): Anthropic counts the interactive mode's `cli`
// entrypoint at about half the plan allowance of -p's `sdk-cli`. The run
// is driven in a terminal and speaks the same stream-json to the bridge,
// so everything above holds for both. Options.Mode "print" keeps -p, and
// a run whose interactive mode fails to start falls back to -p, logged;
// the account stays on -p for that Claude Code version for a while, longer
// each time it fails again (1, 2, 5, then 10 minutes: tuiBackoff), until a
// reply of the interactive mode starts the count again; and RunModeOf says
// what each account's runs actually are, and why.
package claudebridge

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"paddock/internal/claudetui"
	"strings"
	"sync"
	"time"

	"paddock/internal/claudeauth"
	"paddock/internal/translate"
)

// Options configure a Bridge.
type Options struct {
	// Binary is the claude executable; "" finds it (Find).
	Binary string
	// MaxRuns bounds the Claude Code processes running at once (magpie's
	// claudeRoom); 0 means DefaultMaxRuns, from the machine's memory.
	MaxRuns int
	// IdleKeep is how long a run is kept after a reply that calls no tool,
	// for the conversation's next turn; 0 means 55 minutes.
	IdleKeep time.Duration
	// WaitKeep is how long a run waits for the agent's tool results; 0
	// means 30 minutes.
	WaitKeep time.Duration
	// RoomWait is how long a new run waits in line with the line not moving
	// (no run ended, went idle or was let go, nobody ahead took a place)
	// before the bridge is taken as stuck and the request answered busy;
	// 0 means 10 minutes. A line that moves is waited in for as long as the
	// request's client waits.
	RoomWait time.Duration
	// RoomPark is how long a run waiting on the agent's tool results keeps
	// its place while a new run waits for one; 0 means 1 minute (magpie's
	// roomParkLongest). Less than RoomWait, so the new run can have it.
	RoomPark time.Duration
	// SuspendKeep is how long a suspended run's session is kept for its
	// conversation's next turn to resume (suspend.go); 0 means 24 hours.
	SuspendKeep time.Duration
	// StateDir is where the suspended sessions are written as the bridge
	// closes, for the next one (persist.go); "" is claude-bridge in
	// Paddock's home.
	StateDir string
	// Env is added to every run's environment (tests, proxies).
	Env []string
	// Mode is how Claude Code runs: "interactive" (the default; its TUI
	// driven in a terminal) or "print" (claude -p).
	Mode string
	Log  *slog.Logger
}

// Modes of Options.Mode.
const (
	ModeInteractive = claudetui.ModeInteractive
	ModePrint       = claudetui.ModePrint
)

// Bridge runs Claude Code processes for subscription requests.
type Bridge struct {
	opt   Options
	slots chan struct{}
	freed chan struct{} // closed and replaced when a run ends or goes idle

	mu          sync.Mutex
	runs        map[*run]bool
	byToken     map[string]*run
	recentStops [128]runStop
	nextStop    int
	line        []*int // requests waiting for a place, first come first
	// account -> its interactive mode failing to start, or stalling, and how
	// its latest run ran
	tui *claudetui.Backoff
	// account -> the question its Claude Code waits on (question.go)
	asking map[string]*asked
	// session -> its latest turn that ran -p where the interactive mode
	// was to run (question.go: PrintedFor)
	printed   map[string]Printed
	suspended map[string]*suspended // session -> an ended run's, to resume
	ended     map[string]*suspended // session -> a waiting run's that ended, to branch (ended.go)

	loadOnce sync.Once // the suspensions of the last start taken up (persist.go)
	srvOnce  sync.Once
	srvErr   error
	addr     string
}

// New returns a bridge.
func New(opt Options) *Bridge {
	if opt.MaxRuns <= 0 {
		opt.MaxRuns = DefaultMaxRuns()
	}
	if opt.IdleKeep <= 0 {
		opt.IdleKeep = 55 * time.Minute
	}
	if opt.WaitKeep <= 0 {
		opt.WaitKeep = 30 * time.Minute
	}
	if opt.RoomWait <= 0 {
		opt.RoomWait = 10 * time.Minute
	}
	if opt.RoomPark <= 0 {
		opt.RoomPark = time.Minute
	}
	if opt.SuspendKeep <= 0 {
		opt.SuspendKeep = defaultSuspended
	}
	if opt.Log == nil {
		opt.Log = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	return &Bridge{opt: opt, slots: make(chan struct{}, opt.MaxRuns), freed: make(chan struct{}),
		runs: map[*run]bool{}, byToken: map[string]*run{}, tui: claudetui.NewBackoff(""), asking: map[string]*asked{}, printed: map[string]Printed{},
		suspended: map[string]*suspended{}, ended: map[string]*suspended{}}
}

// SetLog sets the bridge's log; call it before the bridge serves.
func (b *Bridge) SetLog(l *slog.Logger) {
	if l != nil {
		b.opt.Log = l
	}
}

func (b *Bridge) binary() (string, error) {
	if b.opt.Binary != "" {
		return b.opt.Binary, nil
	}
	return claudeauth.Find()
}

// Turn is one request.
type Turn struct {
	ConfigDir string // CLAUDE_CONFIG_DIR; "" is Claude Code's default home
	Model     string
	Req       translate.MsgRequest
	// Effort is the reasoning effort asked (low | medium | high | xhigh |
	// max); "" reads it from Req.Thinking's budget.
	Effort string
	// Long runs the model's 1M-context variant (--model '<model>[1m]',
	// code.claude.com/docs/en/model-config): the caller has settled that
	// the account's plan has it.
	Long bool
	// Fast runs in fast mode (--settings '{"fastMode":true}',
	// code.claude.com/docs/en/fast-mode).
	Fast bool
	// OnLimits receives the plan windows Claude Code reports.
	OnLimits func([]claudeauth.Limit)
	// OnNotice receives what Claude Code tells of the turn beside it (a
	// system notification: "Fast mode disabled · Out of usage credits").
	OnNotice func(string)
	// OnResend is told why, when the turn's run is told the conversation
	// so far in one message again (its run gone, a suspended session not
	// resumed, a -p retry): the turn costs the account the whole
	// conversation's tokens. The reply's ResendHeader says it too.
	OnResend func(why string)

	print string // why the turn runs as -p whatever else holds (Serve's second try)
}

// runModel is the --model a turn runs: its 1M variant when asked.
func (t Turn) runModel() string {
	if t.Long && !strings.HasSuffix(t.Model, "[1m]") {
		return t.Model + "[1m]"
	}
	return t.Model
}

// thinkOff says the turn turned thinking off (--thinking disabled), as
// Claude Code's auto mode classifier and small asks do: a run at Claude
// Code's own default would think first (magpie's ThinkOff).
func (t Turn) thinkOff() bool { return t.Req.Thinking != nil && t.Req.Thinking.Type == "disabled" }

// effort is the --effort a turn runs at.
func (t Turn) effort() string {
	if t.Effort != "" {
		return t.Effort
	}
	return effortOf(t.Req.Thinking)
}

// Reply is the bridge's answer: an Anthropic SSE stream on 200, else an
// Anthropic error body.
type Reply struct {
	Status int
	Header http.Header
	Body   io.ReadCloser
}

// Serve answers one turn. A turn whose interactive run stalls on a call
// of the agent's tool (run.stalled) is run again, once, as -p, told the
// conversation so far; the account runs -p for a while (tuiFailed). So is
// a turn whose image the interactive mode didn't take, or whose message it
// didn't take: that turn alone (its conversation goes on in the -p run;
// the account's next turns are interactive). A turn that meets a question
// Claude Code asks fails at once (question.go). A turn served by -p where
// the interactive mode was to run is kept for PrintedFor.
func (b *Bridge) Serve(ctx context.Context, t Turn) *Reply {
	rep, r := b.serve(ctx, t)
	if rep != nil {
		b.notePrinted(callerOf(ctx).Session, r, rep)
		return rep
	}
	r.kill()
	bin, _ := b.binary()
	version := b.version(bin)
	switch r.retry {
	case whyImages:
		// this turn only: the account's next turns with images paste them
		t.print = whyImages
		b.opt.Log.Warn("claude bridge: the interactive mode didn't take an image; the turn runs again as claude -p", "account", accountName(t.ConfigDir),
			"version", version)
	case whyUntaken:
		// this turn only: its conversation goes on in the -p run
		t.print = whyUntaken
		b.opt.Log.Warn("claude bridge: the interactive mode didn't take the message; the turn runs again as claude -p", "account", accountName(t.ConfigDir),
			"version", version)
	default:
		d := b.tuiFailed(t.ConfigDir, version, whyStalled)
		b.opt.Log.Warn("claude bridge: the interactive mode stalled on a tool call; the turn runs again as claude -p", append([]any{"account", accountName(t.ConfigDir),
			"version", version, "for", d}, r.stallInfo()...)...)
	}
	prompt := firstPrompt(t.Req)
	why := "interactive retry: " + r.retry
	r, err := b.start(ctx, t, nil, prompt, why)
	if err != nil {
		return replyFor(err)
	}
	if err := r.send(prompt); err != nil {
		r.kill()
		return errorReply(502, "claude: "+err.Error(), time.Time{})
	}
	if rep := b.stream(ctx, r, t); rep != nil {
		b.notePrinted(callerOf(ctx).Session, r, rep)
		return b.resent(t, rep, "the turn runs again as claude -p ("+retryWhy(r.retry)+")")
	}
	r.kill()
	return errorReply(502, "claude: the run stalled on a tool call", time.Time{})
}

// serve answers a turn in a run; a nil reply when that run stalled.
func (b *Bridge) serve(ctx context.Context, t Turn) (*Reply, *run) {
	b.loadSuspended()
	if r, results, extra := b.findWaiting(t); r != nil {
		b.opt.Log.Debug("claude bridge: tool results go on in their run", "results", len(results))
		words, notes := userWords(extra)
		err := r.queueWords(ctx, words)
		if err == nil {
			r.resume(results, notes)
			return b.stream(ctx, r, t), r
		}
		// a new run is told the conversation, the user's words in it
		b.opt.Log.Warn("claude bridge: the run didn't take a message sent while it worked; a new run is told the conversation", "account", accountName(r.dir), "err", err)
		r.kill()
		nr, err := b.start(ctx, t, nil, firstPrompt(t.Req), resendUnqueued)
		if err != nil {
			return replyFor(err), nil
		}
		return b.told(ctx, t, nr, resendUnqueued)
	}
	why, retired := resendNoRun, ""
	if lastResults(t) {
		// no run waits on them: those that do but can't take them end, and
		// the results branch off the session of one that waited (ended.go)
		retired = b.retireWaiting(t)
		if s, msgs := b.findEnded(t); s != nil {
			blocks := userBlocks(msgs)
			r, err := b.start(ctx, t, s, blocks, branchReason)
			switch {
			case err != nil:
				b.addSuspended(s) // the copy is dropped
				return replyFor(err), nil
			case r.resumed:
				b.opt.Log.Debug("claude bridge: tool results go on in the session of the run that waited on them")
				if err := r.send(blocks); err == nil {
					if rep := b.stream(ctx, r, t); !b.unresumed(r, rep) {
						return rep, r
					}
				}
				r.kill()
			default:
				return b.told(ctx, t, r, resendUnresumed)
			}
		}
	}
	b.awaitFinishing(t)
	r, msgs := b.findIdle(t)
	if r == nil {
		// an interactive run that can't take the turn's effort (no tap) is
		// suspended, so the turn resumes its session at that effort and
		// isn't told the conversation again
		b.suspendForEffort(t)
	}
	if r != nil {
		b.opt.Log.Debug("claude bridge: next turn goes on in its run")
		err := r.setEffort(t.effort())
		if err != nil {
			b.opt.Log.Info("claude bridge: the run couldn't be told the turn's effort; a new run is told the conversation", "err", err)
		} else if err = r.send(userBlocks(msgs)); err == nil {
			return b.stream(ctx, r, t), r
		}
		b.mu.Lock()
		b.recordStopLocked(r.session, "the run couldn't be told the effort")
		b.mu.Unlock()
		r.kill()
		why = resendRunGone
	} else if s, msgs := b.findSuspended(t); s != nil {
		// the new message only, in the session resumed
		blocks := userBlocks(msgs)
		r, err := b.start(ctx, t, s, blocks, resendUnresumed)
		switch {
		case err != nil:
			b.addSuspended(s) // for a turn that finds room
			return replyFor(err), nil
		case r.resumed:
			b.opt.Log.Debug("claude bridge: next turn resumes its suspended session")
			if err := r.send(blocks); err == nil {
				if rep := b.stream(ctx, r, t); !b.unresumed(r, rep) {
					return rep, r
				}
			}
			r.kill()
			why = resendUnresumed
		default:
			// started fresh: it is told it all
			why = resendUnresumed
			return b.told(ctx, t, r, why)
		}
	} else if lastResults(t) {
		why = resendNoWaiting
	}
	if retired != "" {
		why = retired
	} else if why == resendNoRun || why == resendNoWaiting {
		why = b.startReason(t, callerOf(ctx).Session, why)
	}
	r, err := b.start(ctx, t, nil, firstPrompt(t.Req), why)
	if err != nil {
		return replyFor(err), nil
	}
	r.mu.Lock()
	r.oneOff = isOneOff(t)
	r.mu.Unlock()
	return b.told(ctx, t, r, why)
}

// unresumed says a -p run started resuming a session ended at once, the
// session not found: the turn goes to a new run told it all. An
// interactive run's resume fails as it starts (startTUI).
func (b *Bridge) unresumed(r *run, rep *Reply) bool {
	if rep == nil || rep.Status == 200 || r.tui || !r.resumed || !strings.Contains(r.stderr.String(), "No conversation found") {
		return false
	}
	rep.Body.Close()
	b.opt.Log.Info("claude bridge: the -p session couldn't be resumed; a new run is told the conversation", "account", accountName(r.dir))
	return true
}

// told tells a new run t's conversation so far and streams its reply.
func (b *Bridge) told(ctx context.Context, t Turn, r *run, why string) (*Reply, *run) {
	if err := r.send(firstPrompt(t.Req)); err != nil {
		r.kill()
		return errorReply(502, "claude: "+err.Error(), time.Time{}), nil
	}
	rep := b.stream(ctx, r, t)
	if rep == nil {
		return nil, r // Serve runs it again, and says so
	}
	return b.resent(t, rep, why), r
}

// afterAssistant returns the latest assistant reply and the messages after it.
func afterAssistant(msgs []translate.Message) ([]translate.Block, []translate.Message) {
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Role == "assistant" {
			return msgs[i].Content, msgs[i+1:]
		}
	}
	return nil, msgs
}

func lastResults(t Turn) bool {
	_, tail := afterAssistant(t.Req.Messages)
	for _, m := range tail {
		for _, blk := range m.Content {
			if isTailResult(m, blk) {
				return true
			}
		}
	}
	return false
}

// retryWhy is a run's retry reason as told.
func retryWhy(why string) string {
	switch why {
	case whyImages:
		return "the interactive mode didn't take an image"
	case whyUntaken:
		return "the interactive mode didn't take the message"
	}
	return "the interactive mode stalled on a tool call"
}

func (b *Bridge) findWaiting(t Turn) (*run, map[string]toolResult, []translate.Block) {
	_, tail := afterAssistant(t.Req.Messages)
	results := map[string]toolResult{}
	var extra []translate.Block
	for _, m := range tail {
		for _, blk := range m.Content {
			if isTailResult(m, blk) {
				results[blk.ToolUseID] = resultOf(blk)
				continue
			}
			extra = appendTailBlock(extra, m.Role, blk)
		}
	}
	if len(results) == 0 {
		return nil, nil, nil
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	for r := range b.runs {
		r.mu.Lock()
		ok := r.state == stWaiting
		if ok {
			ok = false
			for id := range results {
				if r.lastIDs[id] {
					ok = true
				}
			}
		}
		// a tool the request brings that the run lacks (loaded by Claude
		// Code's ToolSearch mid-call) is added to the run, which is told
		// with the call's answer (mcp.go), rather than moved to a new run
		ok = ok && r.dir == t.ConfigDir && r.web == webSearchTool(t.Req.Tools)
		if ok {
			r.state = stBusy
			r.stopTimer()
			if r.addTools(t.Req.Tools) {
				r.toolsChanged, r.toolsHash = true, toolsKey(t.Req.Tools)
			}
		}
		r.mu.Unlock()
		if ok {
			return r, results, extra
		}
	}
	return nil, nil, nil
}

// nextTurn is the conversation's last reply and the messages after it,
// when they are a next turn (no tool results); said is "" when not.
func nextTurn(t Turn) (said string, after []translate.Message) {
	if lastResults(t) {
		return "", nil
	}
	reply, tail := afterReply(t.Req.Messages)
	for _, m := range tail {
		var content []translate.Block
		for _, blk := range m.Content {
			content = appendTailBlock(content, m.Role, blk)
		}
		if len(content) > 0 {
			after = append(after, translate.Message{Role: "user", Content: content})
		}
	}
	return replyText(reply), after
}

// newImages says the turn's new messages have an image an interactive run
// can't be pasted: they go to a -p run.
func (b *Bridge) newImages(t Turn, after []translate.Message) bool {
	blocks := userBlocks(after)
	if !hasImage(blocks) {
		return false
	}
	return imagesPrint(blocks)
}

// findSuspended takes the suspended session t's conversation goes on in,
// with the messages to send it: a -p session for a turn that would be
// -p's, an interactive one for the interactive mode's.
func (b *Bridge) findSuspended(t Turn) (*suspended, []translate.Message) {
	said, after := nextTurn(t)
	if said == "" {
		return nil, nil
	}
	print := !b.interactive() || t.print != "" || b.newImages(t, after)
	s := b.takeSuspended(t, said, print)
	if s == nil {
		return nil, nil
	}
	return s, after
}

// finishWait bounds awaitFinishing.
var finishWait = 2 * time.Second

// awaitFinishing waits, for finishWait at most, for runs of the turn's
// account whose reply has ended on the wire but that are not yet parked:
// the turn after it should go on in that run, not start a new one.
func (b *Bridge) awaitFinishing(t Turn) {
	for end := time.Now().Add(finishWait); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		found := false
		b.mu.Lock()
		for r := range b.runs {
			r.mu.Lock()
			if r.finishing && r.dir == t.ConfigDir && r.model == t.runModel() {
				found = true
			}
			r.mu.Unlock()
		}
		b.mu.Unlock()
		if !found {
			return
		}
	}
}

// suspendForEffort suspends the idle run that holds t's conversation in
// all but its effort, which the run can't take: Claude Code's own level
// can't be told to an interactive run that loads no tap (takesEffort).
// The session is then resumed at the new effort (findSuspended).
func (b *Bridge) suspendForEffort(t Turn) bool {
	said, after := nextTurn(t)
	if after == nil || said == "" {
		return false
	}
	sys, tools := hashOf(systemText(t.Req)), toolsKey(t.Req.Tools)
	b.mu.Lock()
	var found *run
	var s *suspended
	for r := range b.runs {
		r.mu.Lock()
		if r.state == stIdle && r.tui && r.dir == t.ConfigDir && r.model == t.runModel() && !r.takesEffort(t.effort()) && r.thinkOff == t.thinkOff() &&
			r.fast == t.Fast && r.sysHash == sys && r.toolsHash == tools && r.web == webSearchTool(t.Req.Tools) && r.reply == said {
			if s = r.suspensionLocked(); s != nil {
				r.state = stDead
				r.stopTimer()
				b.recordStopLocked(r.session, "effort changed")
				found = r
			}
		}
		r.mu.Unlock()
		if found != nil {
			break
		}
	}
	b.mu.Unlock()
	if found == nil {
		return false
	}
	b.addSuspended(s)
	if found.proc != nil {
		found.proc.Kill()
	}
	return true
}

func (b *Bridge) findIdle(t Turn) (*run, []translate.Message) {
	said, after := nextTurn(t)
	if after == nil {
		return nil, nil
	}
	sys, tools := hashOf(systemText(t.Req)), toolsKey(t.Req.Tools)
	img := b.newImages(t, after)
	// a -p run started for one turn's sake (an image, a message the
	// interactive mode didn't take) doesn't keep the conversation: a turn
	// that needs no -p ends it and goes to the interactive mode (told the
	// conversation so far once, rather than every turn costing -p's rate)
	back := b.interactive() && t.print == "" && !img
	var gone *run
	b.mu.Lock()
	defer func() {
		b.mu.Unlock()
		if gone != nil {
			gone.proc.Kill()
		}
	}()
	for r := range b.runs {
		r.mu.Lock()
		ok := r.state == stIdle && r.dir == t.ConfigDir && r.model == t.runModel() && r.takesEffort(t.effort()) && r.thinkOff == t.thinkOff() && r.fast == t.Fast && r.sysHash == sys &&
			r.toolsHash == tools && r.web == webSearchTool(t.Req.Tools) && said != "" && r.reply == said && !(r.tui && img)
		if ok && !r.tui && r.printOnce && back {
			r.state = stDead
			r.stopTimer()
			b.recordStopLocked(r.session, "back to the interactive mode after a -p turn")
			gone = r
			r.mu.Unlock()
			return nil, nil
		}
		if ok {
			r.state = stBusy
			r.stopTimer()
		}
		r.mu.Unlock()
		if ok {
			return r, after
		}
	}
	return nil, nil
}

// replyText is a reply's words as a run's reply is kept to be found
// (replyWords).
func replyText(c []translate.Block) string {
	var sb strings.Builder
	for _, b := range c {
		if b.Type == "text" {
			sb.WriteString(b.Text)
		}
	}
	return replyWords(sb.String())
}

// replyWords is a reply's text with no whitespace: an agent echoes a reply
// spaced and split as it likes (magpie's messageWords), and it is the
// run's reply all the same.
func replyWords(s string) string { return strings.Join(strings.Fields(s), "") }

// noResponse is the assistant message Claude Code adds to a conversation
// itself after a turn its user cancelled (magpie's localResumeReply): no
// run gave it, so the reply before it is the run's last.
const noResponse = "No response requested."

func localReply(m translate.Message) bool {
	return m.Role == "assistant" && len(m.Content) == 1 && m.Content[0].Type == "text" && strings.TrimSpace(m.Content[0].Text) == noResponse
}

// afterReply is afterAssistant past Claude Code's local replies: the
// latest reply a run gave and the messages after it, the cancelled turn
// among them (magpie's pastLocalReply).
func afterReply(msgs []translate.Message) ([]translate.Block, []translate.Message) {
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Role == "assistant" && !localReply(msgs[i]) {
			return msgs[i].Content, msgs[i+1:]
		}
	}
	return nil, msgs
}
