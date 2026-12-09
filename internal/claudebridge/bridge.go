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
//   - With no run to go on in (a restart, a run let go), a new one is told
//     the conversation so far in one message, as magpie's renderClaudePrompt
//     tells it.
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
// the account stays on -p for that Claude Code version for a while, and
// RunModeOf says what each account's runs actually are, and why.
package claudebridge

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"paddock/internal/netproxy"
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
	// for the conversation's next turn; 0 means 10 minutes.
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
	// Env is added to every run's environment (tests, proxies).
	Env []string
	// Mode is how Claude Code runs: "interactive" (the default; its TUI
	// driven in a terminal) or "print" (claude -p).
	Mode string
	Log  *slog.Logger
}

// Modes of Options.Mode.
const (
	ModeInteractive = "interactive"
	ModePrint       = "print"
)

// tuiDownFor is how long an account whose interactive mode failed to start
// runs -p before the interactive mode is tried again; a new Claude Code
// version is tried at once.
var tuiDownFor = 10 * time.Minute

// Bridge runs Claude Code processes for subscription requests.
type Bridge struct {
	opt   Options
	slots chan struct{}
	freed chan struct{} // closed and replaced when a run ends or goes idle

	mu      sync.Mutex
	runs    map[*run]bool
	byToken map[string]*run
	line    []*int                // requests waiting for a place, first come first
	tuiDown map[string]tuiFailure // account -> its interactive mode failing to start
	modes   map[string]RunMode    // account -> how its latest run ran

	srvOnce sync.Once
	srvErr  error
	addr    string
}

// New returns a bridge.
func New(opt Options) *Bridge {
	if opt.MaxRuns <= 0 {
		opt.MaxRuns = DefaultMaxRuns()
	}
	if opt.IdleKeep <= 0 {
		opt.IdleKeep = 10 * time.Minute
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
	if opt.Log == nil {
		opt.Log = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	return &Bridge{opt: opt, slots: make(chan struct{}, opt.MaxRuns), freed: make(chan struct{}),
		runs: map[*run]bool{}, byToken: map[string]*run{}, tuiDown: map[string]tuiFailure{}, modes: map[string]RunMode{}}
}

// SetLog sets the bridge's log; call it before the bridge serves.
func (b *Bridge) SetLog(l *slog.Logger) {
	if l != nil {
		b.opt.Log = l
	}
}

// Find locates the claude binary: $PADDOCK_CLAUDE_BIN, PATH, then where
// the native installer and npm put it.
func Find() (string, error) {
	if p := os.Getenv("PADDOCK_CLAUDE_BIN"); p != "" {
		return p, nil
	}
	if p, err := exec.LookPath("claude"); err == nil {
		return p, nil
	}
	home, _ := os.UserHomeDir()
	for _, p := range []string{
		filepath.Join(home, ".local", "bin", "claude"),
		filepath.Join(home, ".claude", "local", "claude"),
		"/opt/homebrew/bin/claude", "/usr/local/bin/claude",
	} {
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
			return p, nil
		}
	}
	return "", errors.New("claude (Claude Code) is not installed")
}

func (b *Bridge) binary() (string, error) {
	if b.opt.Binary != "" {
		return b.opt.Binary, nil
	}
	return Find()
}

// Limit is one plan window as Claude Code tells it.
type Limit struct {
	Kind     string // five_hour, seven_day, seven_day_opus, ...
	Used     float64
	ResetsAt time.Time
	Status   string // allowed | allowed_warning | rejected | ""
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
	OnLimits func([]Limit)
	// OnNotice receives what Claude Code tells of the turn beside it (a
	// system notification: "Fast mode disabled · Out of usage credits").
	OnNotice func(string)
}

// runModel is the --model a turn runs: its 1M variant when asked.
func (t Turn) runModel() string {
	if t.Long && !strings.HasSuffix(t.Model, "[1m]") {
		return t.Model + "[1m]"
	}
	return t.Model
}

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

// ---- runs ----

const (
	stBusy = iota
	stWaiting
	stIdle
	stDead
)

type toolUse struct {
	idx     int
	id      string
	name    string // the agent's name
	partial strings.Builder
	input   json.RawMessage
	done    bool
	taken   bool
}

type mcpCall struct {
	name  string
	args  json.RawMessage
	use   string // the tool_use id Claude Code says the call is for, "" when it says none
	id    string // the tool call it was matched to
	at    time.Time
	reply chan toolResult
}

type toolResult struct {
	content []map[string]any
	isError bool
}

type event struct {
	kind  string // stream | result | rejected | own
	raw   json.RawMessage
	own   ownResult // kind own: the result of a call Claude Code ran itself
	typ   string    // stream event type
	err   bool
	text  string
	reset time.Time
}

type run struct {
	b         *Bridge
	dir       string
	model     string // as run: with [1m] for the 1M variant
	effort    string
	fast      bool
	sysHash   string
	toolsHash string
	web       string // the request's web search tool, "" for none: the run has Claude Code's WebSearch
	token     string
	tmp       string
	tools     []map[string]any  // for tools/list
	names     map[string]string // bridged name -> the agent's
	defs      map[string]string // bridged name -> its definition's hash

	proc   process
	tui    bool          // the interactive mode, not -p
	listed chan struct{} // closed once Claude Code has listed the tools
	lonce  sync.Once
	events chan event
	dead   chan struct{}
	stderr *tail

	mu       sync.Mutex
	state    int
	uses     []*toolUse      // the current message's tool calls
	ownIDs   map[string]bool // Claude Code's own calls (WebSearch) whose results are to come
	lastIDs  map[string]bool
	calls    []*mcpCall
	results  map[string]toolResult
	reply    string // the last reply's text, for the next turn to find
	timer    *time.Timer
	onLimits func([]Limit)
	onNotice func(string)
	started  time.Time
	parked   time.Time // when it last came to wait (stWaiting, stIdle)
	session  string    // the Paddock session it serves (Caller), for Drop
}

// Serve answers one turn. A turn whose interactive run stalls on a call
// of the agent's tool (run.stalled) is run again, once, as -p, told the
// conversation so far; the account runs -p for a while (tuiDown).
func (b *Bridge) Serve(ctx context.Context, t Turn) *Reply {
	rep, r := b.serve(ctx, t)
	if rep != nil {
		return rep
	}
	r.kill()
	bin, _ := b.binary()
	version := b.version(bin)
	b.mu.Lock()
	b.tuiDown[t.ConfigDir] = tuiFailure{version: version, until: time.Now().Add(tuiDownFor), why: whyStalled}
	b.mu.Unlock()
	b.opt.Log.Warn("claude bridge: the interactive mode stalled on a tool call; the turn runs again as claude -p", "account", accountName(t.ConfigDir),
		"version", version, "for", tuiDownFor)
	r, err := b.start(ctx, t)
	if err != nil {
		return errorReply(statusOf(err.Error(), 502), err.Error(), time.Time{})
	}
	if err := r.send(firstPrompt(t.Req)); err != nil {
		r.kill()
		return errorReply(502, "claude: "+err.Error(), time.Time{})
	}
	if rep := b.stream(ctx, r, t); rep != nil {
		return rep
	}
	r.kill()
	return errorReply(502, "claude: the run stalled on a tool call", time.Time{})
}

// serve answers a turn in a run; a nil reply when that run stalled.
func (b *Bridge) serve(ctx context.Context, t Turn) (*Reply, *run) {
	if r, results, extra := b.findWaiting(t); r != nil {
		b.opt.Log.Debug("claude bridge: tool results go on in their run", "results", len(results))
		r.resume(results, extra)
		return b.stream(ctx, r, t), r
	}
	if r, msgs := b.findIdle(t); r != nil {
		b.opt.Log.Debug("claude bridge: next turn goes on in its run")
		if err := r.send(userBlocks(msgs)); err == nil {
			return b.stream(ctx, r, t), r
		}
		r.kill()
	}
	r, err := b.start(ctx, t)
	if err != nil {
		return errorReply(statusOf(err.Error(), 502), err.Error(), time.Time{}), nil
	}
	if err := r.send(firstPrompt(t.Req)); err != nil {
		r.kill()
		return errorReply(502, "claude: "+err.Error(), time.Time{}), nil
	}
	return b.stream(ctx, r, t), r
}

func (b *Bridge) findWaiting(t Turn) (*run, map[string]toolResult, []translate.Block) {
	n := len(t.Req.Messages)
	if n == 0 || t.Req.Messages[n-1].Role != "user" {
		return nil, nil, nil
	}
	results := map[string]toolResult{}
	var extra []translate.Block
	for _, blk := range t.Req.Messages[n-1].Content {
		switch blk.Type {
		case "tool_result":
			results[blk.ToolUseID] = resultOf(blk)
		case "text", "image":
			extra = append(extra, blk)
		}
	}
	if len(results) == 0 {
		return nil, nil, nil
	}
	var moved []*run
	defer func() {
		for _, r := range moved {
			r.kill()
		}
	}()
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
		if ok && (r.dir != t.ConfigDir || !r.offers(t.Req.Tools) || r.web != webSearchTool(t.Req.Tools)) {
			// the conversation moved to another account (this one used up
			// or failing), or the agent has tools now that this run can't
			// call (Claude Code sends a deferred tool once its ToolSearch
			// has loaded it, in the request with that result): a new run
			// is told it all, with every tool, and this run's wait is over
			moved = append(moved, r)
			ok = false
		}
		if ok {
			r.state = stBusy
			r.stopTimer()
		}
		r.mu.Unlock()
		if ok {
			return r, results, extra
		}
	}
	return nil, nil, nil
}

func (b *Bridge) findIdle(t Turn) (*run, []translate.Message) {
	msgs := t.Req.Messages
	last := -1
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Role == "assistant" {
			last = i
			break
		}
	}
	if last < 0 || last == len(msgs)-1 {
		return nil, nil
	}
	for _, m := range msgs[last+1:] {
		for _, blk := range m.Content {
			if blk.Type == "tool_result" {
				return nil, nil
			}
		}
	}
	said := replyText(msgs[last].Content)
	sys, tools := hashOf(systemText(t.Req)), toolsKey(t.Req.Tools)
	img := hasImage(userBlocks(msgs[last+1:]))
	b.mu.Lock()
	defer b.mu.Unlock()
	for r := range b.runs {
		r.mu.Lock()
		ok := r.state == stIdle && r.dir == t.ConfigDir && r.model == t.runModel() && r.effort == t.effort() && r.fast == t.Fast && r.sysHash == sys &&
			r.toolsHash == tools && r.web == webSearchTool(t.Req.Tools) && said != "" && r.reply == said && !(r.tui && img)
		if ok {
			r.state = stBusy
			r.stopTimer()
		}
		r.mu.Unlock()
		if ok {
			return r, msgs[last+1:]
		}
	}
	return nil, nil
}

func replyText(c []translate.Block) string {
	var sb strings.Builder
	for _, b := range c {
		if b.Type == "text" {
			sb.WriteString(b.Text)
		}
	}
	return strings.TrimSpace(sb.String())
}

// room takes a place for a new process: a free one, else an idle run's,
// else that of a run waiting on tool results for RoomPark or longer, else
// it waits in line for one (magpie's claudeRoom), first come first served,
// for as long as ctx (the request's client) waits. Only a line that hasn't
// moved for RoomWait (no run ended, went idle or could be let go, nobody
// took a place) is answered busy: the bridge is stuck. A conversation whose
// run was let go goes on in a new run told it all, its tool results too
// should they come after all: a client stopped mid-call (a conversation
// stopped, a sub agent let go) never sends them, and its run would hold
// its place for WaitKeep.
func (b *Bridge) room(ctx context.Context) (func(), error) {
	take := func() func() {
		select {
		case b.slots <- struct{}{}:
			var once sync.Once
			return func() { once.Do(func() { <-b.slots; b.nudge() }) }
		default:
			return nil
		}
	}
	b.mu.Lock()
	empty := len(b.line) == 0
	b.mu.Unlock()
	if empty {
		if rel := take(); rel != nil {
			return rel, nil
		}
	}
	me := new(int)
	b.mu.Lock()
	b.line = append(b.line, me)
	ahead := len(b.line) - 1
	b.mu.Unlock()
	defer func() {
		b.mu.Lock()
		b.line = slices.DeleteFunc(b.line, func(p *int) bool { return p == me })
		b.mu.Unlock()
		b.nudge() // the next in line may go
	}()
	b.opt.Log.Info("claude bridge: every place is taken; the request waits in line", "most", b.opt.MaxRuns, "ahead", ahead)
	if q := callerOf(ctx).Queued; q != nil {
		done := q()
		defer done()
	}
	stuck := time.NewTimer(b.opt.RoomWait)
	defer stuck.Stop()
	for {
		b.mu.Lock()
		head := b.line[0] == me
		freed := b.freed
		b.mu.Unlock()
		if head {
			if rel := take(); rel != nil {
				return rel, nil
			}
			b.letGo()
		}
		select {
		case <-freed:
			stuck.Reset(b.opt.RoomWait)
		case <-time.After(200 * time.Millisecond):
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-stuck.C:
			b.opt.Log.Warn("claude bridge: the line for a place hasn't moved; answering busy", "most", b.opt.MaxRuns, "for", b.opt.RoomWait)
			return nil, fmt.Errorf("%d Claude Code processes are running, as many as may run at once; none ended or could be let go within %s", b.opt.MaxRuns, b.opt.RoomWait)
		}
	}
}

func (b *Bridge) nudge() {
	b.mu.Lock()
	close(b.freed)
	b.freed = make(chan struct{})
	b.mu.Unlock()
}

// letGo ends one run for room: the one idle longest, else the one waiting
// longest on tool results, if for RoomPark or longer. It lets none go while
// one it let go is still ending, so asks waiting together end no more runs
// than they need (magpie's leaving). The run is marked ended under the
// locks findIdle and findWaiting take a run under, so one taken for a turn
// meanwhile is never the one let go.
func (b *Bridge) letGo() {
	b.mu.Lock()
	var idle, parked *run
	var idleAt, parkedAt time.Time
	for r := range b.runs {
		r.mu.Lock()
		state, at := r.state, r.parked
		r.mu.Unlock()
		switch {
		case state == stDead:
			b.mu.Unlock()
			return // ending already: its place comes free
		case state == stIdle && (idle == nil || at.Before(idleAt)):
			idle, idleAt = r, at
		case state == stWaiting && time.Since(at) >= b.opt.RoomPark && (parked == nil || at.Before(parkedAt)):
			parked, parkedAt = r, at
		}
	}
	r := idle
	if r == nil {
		r = parked
	}
	if r != nil {
		r.mu.Lock()
		r.state = stDead
		r.stopTimer()
		r.mu.Unlock()
	}
	b.mu.Unlock()
	if r == nil {
		return
	}
	if r == parked {
		b.opt.Log.Info("claude bridge: a run waiting on tool results is let go to make room; its conversation goes on in a new run told it all",
			"account", accountName(r.dir), "waited", time.Since(parkedAt).Round(time.Second), "most", b.opt.MaxRuns)
	}
	r.proc.Kill()
}

func randomToken() string {
	b := make([]byte, 24)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func hashOf(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:8])
}

// toolsKey is the hash of the agent's tools a run offers, in any order.
func toolsKey(tools []translate.Tool) string {
	var keys []string
	for _, tl := range agentTools(tools) {
		keys = append(keys, bridgeName(tl.Name)+"="+toolHash(tl))
	}
	slices.Sort(keys)
	return hashOf(strings.Join(keys, "\n"))
}

func toolHash(tl translate.Tool) string {
	b, _ := json.Marshal(translate.Tool{Name: tl.Name, Description: tl.Description, InputSchema: tl.InputSchema})
	return hashOf(string(b))
}

// deferredPlaceholder is the tool Claude Code sends, deferred, to keep its
// tool search on before any tool is loaded: "never call this tool".
const deferredPlaceholder = "DeferredToolPlaceholder"

// agentTools are the tools a run offers: the agent's own (server tools,
// web search, are Anthropic's), deferred ones included, since a run has no
// tool search and takes every tool it is given.
func agentTools(tools []translate.Tool) []translate.Tool {
	var out []translate.Tool
	for _, tl := range tools {
		if tl.Type != "" && tl.Type != "custom" {
			continue
		}
		if tl.DeferLoading && tl.Name == deferredPlaceholder {
			continue
		}
		out = append(out, tl)
	}
	return out
}

// offers reports whether the run offers each of these tools as they are.
func (r *run) offers(tools []translate.Tool) bool {
	for _, tl := range agentTools(tools) {
		if r.defs[tl.Name] != toolHash(tl) {
			return false
		}
	}
	return true
}

// cleanEnv is the environment a run gets: the gateway's, without what
// would point Claude Code elsewhere (back at the gateway, at an API key,
// another account), plus the account's config directory.
func cleanEnv(base, extra []string, dir string) []string {
	out := make([]string, 0, len(base)+8)
	for _, e := range base {
		k, _, _ := strings.Cut(e, "=")
		switch k {
		case "CLAUDE_CONFIG_DIR", "CLAUDE_SECURESTORAGE_CONFIG_DIR", "CLAUDE_CODE_OAUTH_TOKEN", "ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN",
			"ANTHROPIC_BASE_URL", "ANTHROPIC_MODEL", "ANTHROPIC_SMALL_FAST_MODEL", "ANTHROPIC_DEFAULT_OPUS_MODEL",
			"ANTHROPIC_DEFAULT_SONNET_MODEL", "ANTHROPIC_DEFAULT_HAIKU_MODEL", "CLAUDE_CODE_SUBAGENT_MODEL",
			"CLAUDE_CODE_ENTRYPOINT", "CLAUDECODE", "CLAUDE_CODE_USE_BEDROCK", "CLAUDE_CODE_USE_VERTEX",
			"CLAUDE_CODE_SSE_PORT", "MCP_TOOL_TIMEOUT", "MCP_TIMEOUT",
			// what a Claude Code above marks its children with: a child
			// session keeps no transcript (magpie's childEnv)
			"CLAUDE_CODE_CHILD_SESSION", "CLAUDE_CODE_SESSION_ID", "CLAUDE_CODE_SESSION_ATTENDED",
			"CLAUDE_CODE_EXECPATH", "CLAUDE_PID", "CLAUDE_EFFORT":
			continue
		}
		if strings.HasPrefix(k, "CLAUDE_CODE_MESSAGING_") {
			continue
		}
		out = append(out, e)
	}
	if dir != "" {
		out = append(out, "CLAUDE_CONFIG_DIR="+dir)
	}
	out = append(out, "DISABLE_AUTOUPDATER=1", "MCP_TOOL_TIMEOUT=86400000", "MCP_TIMEOUT=60000",
		"MAX_MCP_OUTPUT_TOKENS=1000000", "CLAUDE_CODE_DISABLE_TERMINAL_TITLE=1", "CLAUDE_CODE_DISABLE_GIT_INSTRUCTIONS=1",
		// wait on the agent's tool for as long as it takes: the interactive
		// mode otherwise moves a call past 120s to the background and its
		// model goes on without the result (magpie's claudeToolWaitVars)
		"CLAUDE_CODE_MCP_AUTO_BACKGROUND_MS=0", "CLAUDE_CODE_MCP_TOOL_IDLE_TIMEOUT=0")
	if os.Geteuid() == 0 {
		// Claude Code refuses --dangerously-skip-permissions as root unless
		// told it is sandboxed (magpie's claudeCLI.asRoot)
		out = append(out, "IS_SANDBOX=1")
	}
	// This machine's proxy setting, read at each run; extra (a provider's
	// own proxy) comes after it and wins.
	out = netproxy.Apply(out)
	return append(out, extra...)
}

func effortOf(t *translate.Thinking) string {
	if t == nil || t.Type == "disabled" {
		return ""
	}
	switch {
	case t.BudgetTokens == 0:
		return ""
	case t.BudgetTokens <= 4096:
		return "low"
	case t.BudgetTokens <= 16384:
		return "medium"
	case t.BudgetTokens <= 32768:
		return "high"
	case t.BudgetTokens <= 65536:
		return "xhigh"
	}
	return "max"
}

// runSettings is the --settings a run gets: deep links left alone, and
// fast mode when the turn asks it.
func runSettings(fast bool) string {
	s := map[string]any{"disableDeepLinkRegistration": "disable"}
	if fast {
		s["fastMode"] = true
	}
	b, _ := json.Marshal(s)
	return string(b)
}

// builtins are Claude Code's own tools that touch the computer or act for
// the agent: a run never runs one. The agent's tools are its own (offered
// over MCP, run by the agent, through its approvals and in its folder); a
// run is given none of Claude Code's (--tools), may use none it is not
// allowed (--permission-mode dontAsk: denied, never asked or skipped), and
// is denied these by name besides, should a Claude Code ever give one
// regardless of --tools.
var builtins = []string{"Bash", "BashOutput", "KillShell", "KillBash", "PowerShell", "Monitor", "Edit", "MultiEdit", "Write",
	"Read", "Glob", "Grep", "LS", "NotebookEdit", "NotebookRead", "LSP", "WebFetch", ownSearch, "Agent", "Task", "TaskOutput",
	"TaskStop", "TodoWrite", "Skill", "SlashCommand", "EnterPlanMode", "ExitPlanMode", "EnterWorktree", "ExitWorktree",
	"AskUserQuestion", "CronCreate", "CronDelete", "CronList", "ListMcpResourcesTool", "ReadMcpResourceTool"}

// toolArgs are a run's tool flags: the agent's tools (Paddock's MCP server)
// and, with web, Claude Code's WebSearch (search.go), and nothing else.
func toolArgs(web bool) []string {
	own, allowed := "", "mcp__paddock"
	var denied []string
	for _, n := range builtins {
		if web && n == ownSearch {
			continue
		}
		denied = append(denied, n)
	}
	if web {
		own, allowed = ownSearch, allowed+","+ownSearch
	}
	return []string{"--tools", own, "--permission-mode", "dontAsk", "--allowedTools", allowed,
		"--disallowedTools", strings.Join(denied, ",")}
}

func (b *Bridge) start(ctx context.Context, t Turn) (*run, error) {
	bin, err := b.binary()
	if err != nil {
		return nil, err
	}
	addr, err := b.server()
	if err != nil {
		return nil, err
	}
	release, err := b.room(ctx)
	if err != nil {
		return nil, err
	}
	ok := false
	defer func() {
		if !ok {
			release()
		}
	}()
	tmp, err := tempDir("")
	if err != nil {
		return nil, err
	}
	r := &run{b: b, dir: t.ConfigDir, model: t.runModel(), effort: t.effort(), fast: t.Fast, token: randomToken(), tmp: tmp,
		sysHash: hashOf(systemText(t.Req)), toolsHash: toolsKey(t.Req.Tools), web: webSearchTool(t.Req.Tools),
		names: map[string]string{}, defs: map[string]string{}, events: make(chan event, 4096), dead: make(chan struct{}), listed: make(chan struct{}),
		stderr: &tail{}, results: map[string]toolResult{}, lastIDs: map[string]bool{}, ownIDs: map[string]bool{}, started: time.Now(),
		onLimits: t.OnLimits, onNotice: t.OnNotice}
	for _, tl := range agentTools(t.Req.Tools) {
		bn := offeredName(tl.Name)
		if _, taken := r.names[bn]; taken {
			bn = bridgeName(tl.Name) // the agent has both X and mcp__paddock__X
		}
		r.names[bn] = tl.Name
		r.defs[tl.Name] = toolHash(tl)
		r.tools = append(r.tools, map[string]any{"name": bn, "description": tl.Description, "inputSchema": objectSchema(tl.InputSchema)})
	}
	// the run's instructions, with a word on the folder it runs in when
	// that isn't the agent's (cwdNote): written as the run is started
	sysPath := filepath.Join(tmp, "system.md")
	user := clientWorkDir(t.Req)
	writeSystem := func(cwd string) error {
		return os.WriteFile(sysPath, []byte(systemText(t.Req)+cwdNote(cwd, user)), 0o600)
	}
	own, err := workDir()
	if err == nil {
		err = writeSystem(own)
	}
	if err != nil {
		os.RemoveAll(tmp)
		return nil, err
	}
	mcp, _ := json.Marshal(map[string]any{"mcpServers": map[string]any{
		"paddock": map[string]any{"type": "http", "url": "http://" + addr + "/mcp/" + r.token},
	}})
	args := []string{"-p", "--output-format", "stream-json", "--input-format", "stream-json",
		"--include-partial-messages", "--verbose", "--model", r.model,
		"--strict-mcp-config", "--mcp-config", string(mcp),
		"--setting-sources", "", "--settings", runSettings(t.Fast),
		"--no-session-persistence", "--system-prompt-file", sysPath}
	args = append(args, toolArgs(r.web != "")...)
	if r.effort != "" {
		args = append(args, "--effort", r.effort)
	}
	env := cleanEnv(os.Environ(), b.opt.Env, t.ConfigDir)
	// the run takes MCP calls (tools/list) as soon as it starts
	b.mu.Lock()
	b.runs[r] = true
	b.byToken[r.token] = r
	b.mu.Unlock()
	unregister := func() {
		b.mu.Lock()
		delete(b.runs, r)
		delete(b.byToken, r.token)
		b.mu.Unlock()
	}
	var p process
	version := b.version(bin)
	why := b.printWhy(t, version)
	if why == "" {
		tp, err := startTUI(ctx, bin, args, env, t.ConfigDir, r.listed, r.stderr)
		switch {
		case err == nil:
			p, r.tui = tp, true
			m := RunMode{Mode: ModeInteractive, Streaming: tp.streaming, Version: version}
			if !tp.streaming {
				m.Why = whyNoTap
			}
			b.setMode(t.ConfigDir, m)
		case ctx.Err() != nil:
			unregister()
			os.RemoveAll(tmp)
			return nil, ctx.Err()
		default:
			why = "the interactive mode didn't start: " + firstLine(err.Error())
			b.mu.Lock()
			b.tuiDown[t.ConfigDir] = tuiFailure{version: version, until: time.Now().Add(tuiDownFor), why: why}
			b.mu.Unlock()
			b.opt.Log.Warn("claude bridge: the interactive mode didn't start; running claude -p", "account", accountName(t.ConfigDir),
				"version", version, "for", tuiDownFor, "err", err)
		}
	} else if b.interactive() {
		b.opt.Log.Debug("claude bridge: this run is claude -p", "why", why)
	}
	if p == nil && why != whyImages {
		// a turn with images says nothing of how the account's runs go
		b.setMode(t.ConfigDir, RunMode{Mode: ModePrint, Why: why, Version: version})
	}
	if p == nil {
		// in the agent's own folder when it names one here, so the run's
		// model is told the folder the agent's tools run in (clientWorkDir);
		// the run reads nothing there (no settings, CLAUDE.md or git
		// status: --setting-sources "", CLAUDE_CODE_DISABLE_GIT_INSTRUCTIONS)
		// and has no tool of Claude Code's to touch it with (toolArgs).
		// Else in Paddock's work folder, empty, never this run's own
		// (its instructions are there)
		work := user
		if work == "" {
			work = own
		}
		err := writeSystem(work)
		var pp *printProc
		if err == nil {
			pp, err = startPrint(bin, args, env, work, r.stderr)
		}
		if err != nil {
			unregister()
			os.RemoveAll(tmp)
			return nil, err
		}
		p = pp
	}
	ok = true
	r.mu.Lock()
	r.proc = p
	r.mu.Unlock()
	go func() {
		r.read(p.Stdout())
		_ = p.Wait()
		r.mu.Lock()
		r.state = stDead
		r.stopTimer()
		r.mu.Unlock()
		close(r.dead)
		unregister()
		os.RemoveAll(tmp)
		release()
	}()
	mode := ModePrint
	if r.tui {
		mode = ModeInteractive
	}
	b.opt.Log.Info("claude bridge: run started", "model", t.Model, "account", accountName(t.ConfigDir), "tools", len(r.tools), "mode", mode)
	return r, nil
}

func (b *Bridge) interactive() bool { return b.opt.Mode != ModePrint }

// printWhy is why a new run for t is -p, "" when it is the interactive
// mode's: print mode chosen, the account's interactive mode failing to
// start on this Claude Code version a moment ago, or an image to send (the
// interactive mode would paste it as a file, which isn't ported; magpie
// sends such a turn to -p too when its paste isn't taken).
func (b *Bridge) printWhy(t Turn, version string) string {
	if !b.interactive() {
		return whyPrintChosen
	}
	b.mu.Lock()
	down := b.tuiDown[t.ConfigDir]
	b.mu.Unlock()
	if down.version == version && time.Now().Before(down.until) {
		return down.why
	}
	if hasImage(firstPrompt(t.Req)) {
		return whyImages
	}
	return ""
}

// cwdNote is what a run's instructions add when the folder it runs in
// (cwd) isn't the agent's (user, "" when unknown): Claude Code tells the
// model its own folder as the working directory, and the agent's tools,
// which the model calls, run in the agent's.
func cwdNote(cwd, user string) string {
	if cwd == user {
		return ""
	}
	n := "\n\nThe working directory your environment names (" + cwd + ") is a scratch folder of the program that runs you, not the user's project: never use its path or read files from it."
	if user != "" {
		n += " The user's project folder, where your tools run, is " + user + "."
	}
	return n
}

// firstLine is s up to its first line break, cut to 200 bytes.
func firstLine(s string) string {
	s, _, _ = strings.Cut(strings.TrimSpace(s), "\n")
	if len(s) > 200 {
		s = s[:200]
	}
	return s
}

func hasImage(blocks []map[string]any) bool {
	for _, b := range blocks {
		if b["type"] != "text" {
			return true
		}
	}
	return false
}

// printProc is a claude -p process.
type printProc struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	stdout io.Reader
}

func startPrint(bin string, args, env []string, dir string, stderr io.Writer) (*printProc, error) {
	cmd := exec.Command(bin, args...)
	cmd.Dir, cmd.Env, cmd.Stderr = dir, env, stderr
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start claude: %w", err)
	}
	return &printProc{cmd: cmd, stdin: stdin, stdout: stdout}, nil
}

func (p *printProc) Write(b []byte) (int, error) { return p.stdin.Write(b) }
func (p *printProc) Close() error                { return p.stdin.Close() }
func (p *printProc) Stdout() io.Reader           { return p.stdout }
func (p *printProc) Wait() error                 { return p.cmd.Wait() }
func (p *printProc) Kill()                       { _ = p.cmd.Process.Kill() }

func accountName(dir string) string {
	if dir == "" {
		return "default"
	}
	return dir
}

// send writes one user message to the run.
func (r *run) send(content []map[string]any) error {
	line, err := json.Marshal(map[string]any{"type": "user", "message": map[string]any{"role": "user", "content": content}})
	if err != nil {
		return err
	}
	_, err = r.proc.Write(append(line, '\n'))
	return err
}

func (r *run) kill() {
	r.mu.Lock()
	r.state = stDead
	r.stopTimer()
	r.mu.Unlock()
	if r.proc != nil {
		r.proc.Kill()
	}
}

func (r *run) stopTimer() {
	if r.timer != nil {
		r.timer.Stop()
		r.timer = nil
	}
}

// park keeps the run for what comes next, for d at most.
func (r *run) park(state int, d time.Duration) {
	r.mu.Lock()
	if r.state == stDead {
		r.mu.Unlock()
		return
	}
	r.state = state
	r.parked = time.Now()
	r.stopTimer()
	r.timer = time.AfterFunc(d, r.kill)
	r.mu.Unlock()
	if state == stIdle {
		r.b.nudge() // an ask waiting for room may let it go
	}
}

// read parses Claude Code's stdout until it closes.
func (r *run) read(stdout io.Reader) {
	defer close(r.events)
	br := bufio.NewReaderSize(stdout, 1<<20)
	for {
		line, err := br.ReadBytes('\n')
		if len(bytes.TrimSpace(line)) > 0 {
			r.line(line)
		}
		if err != nil {
			return
		}
	}
}

func (r *run) line(line []byte) {
	var l struct {
		Type   string          `json:"type"`
		Event  json.RawMessage `json:"event"`
		Parent *string         `json:"parent_tool_use_id"`
		Info   json.RawMessage `json:"rate_limit_info"`
		IsErr  bool            `json:"is_error"`
		Result string          `json:"result"`
		Sub    string          `json:"subtype"`
		Errors []string        `json:"errors"`
	}
	if json.Unmarshal(line, &l) != nil {
		return
	}
	switch l.Type {
	case "user":
		// the result of a call Claude Code ran itself (its WebSearch): the
		// agent's tools are answered over MCP, never told here
		if l.Parent != nil && *l.Parent != "" {
			return
		}
		for _, res := range ownResults(line) {
			r.mu.Lock()
			mine := r.ownIDs[res.id]
			delete(r.ownIDs, res.id)
			r.mu.Unlock()
			if mine {
				r.events <- event{kind: "own", own: res}
			}
		}
	case "stream_event":
		if l.Parent != nil && *l.Parent != "" {
			return
		}
		var ev struct {
			Type  string           `json:"type"`
			Index int              `json:"index"`
			Block *translate.Block `json:"content_block"`
			Delta *translate.Delta `json:"delta"`
		}
		if json.Unmarshal(l.Event, &ev) != nil {
			return
		}
		r.track(ev.Type, ev.Index, ev.Block, ev.Delta)
		r.events <- event{kind: "stream", raw: l.Event, typ: ev.Type}
	case "rate_limit_event":
		ls := ParseLimits(l.Info)
		r.mu.Lock()
		f := r.onLimits
		r.mu.Unlock()
		if f != nil && len(ls) > 0 {
			f(ls)
		}
		var info struct {
			Status   string `json:"status"`
			ResetsAt int64  `json:"resetsAt"`
		}
		if json.Unmarshal(l.Info, &info) == nil && info.Status == "rejected" {
			r.events <- event{kind: "rejected", reset: time.Unix(info.ResetsAt, 0)}
		}
	case "system":
		if l.Sub != "notification" {
			return
		}
		// Claude Code tells a fast-mode turn retried at standard speed this
		// way ("Fast mode disabled · Out of usage credits",
		// code.claude.com/docs/en/fast-mode); which field carries the words
		// isn't documented, so the likely ones are read
		var n map[string]any
		_ = json.Unmarshal(line, &n)
		text := ""
		for _, k := range []string{"text", "message", "notification", "content", "title"} {
			if s, ok := n[k].(string); ok && strings.TrimSpace(s) != "" {
				text = strings.TrimSpace(s)
				break
			}
		}
		r.mu.Lock()
		f := r.onNotice
		r.mu.Unlock()
		if f != nil && text != "" {
			f(text)
		}
	case "result":
		text := l.Result
		if text == "" && len(l.Errors) > 0 {
			text = strings.Join(l.Errors, "; ")
		}
		if text == "" {
			text = l.Sub
		}
		r.events <- event{kind: "result", err: l.IsErr, text: text}
	}
}

// track follows the tool calls of the message being streamed, so the MCP
// calls Claude Code makes for them can be matched to their ids.
func (r *run) track(typ string, idx int, blk *translate.Block, d *translate.Delta) {
	r.mu.Lock()
	defer r.mu.Unlock()
	switch typ {
	case "message_start":
		r.uses = nil
	case "content_block_start":
		if blk != nil && blk.Type == "tool_use" && blk.Name == ownSearch {
			r.ownIDs[blk.ID] = true // Claude Code's to run, not the agent's
		} else if blk != nil && blk.Type == "tool_use" {
			name := blk.Name
			if bn, ok := strings.CutPrefix(name, mcpPrefix); ok {
				if orig, ok := r.names[bn]; ok {
					name = orig
				}
			}
			r.uses = append(r.uses, &toolUse{idx: idx, id: blk.ID, name: name})
		}
	case "content_block_delta":
		if d != nil && d.Type == "input_json_delta" {
			for _, u := range r.uses {
				if u.idx == idx && !u.done {
					u.partial.WriteString(d.PartialJSON)
				}
			}
		}
	case "content_block_stop":
		for _, u := range r.uses {
			if u.idx == idx && !u.done {
				u.done = true
				u.input = json.RawMessage(u.partial.String())
				if len(bytes.TrimSpace(u.input)) == 0 {
					u.input = json.RawMessage("{}")
				}
			}
		}
		r.matchLocked()
	}
}

// matchLocked pairs MCP calls with the tool calls they run, and answers
// those whose results are in.
func (r *run) matchLocked() {
	for _, c := range r.calls {
		if c.id != "" {
			continue
		}
		var pick *toolUse
		for _, u := range r.uses {
			if c.use != "" {
				// Claude Code said which call it is
				if u.done && !u.taken && u.id == c.use {
					pick = u
					break
				}
				continue
			}
			if u.done && !u.taken && u.name == c.name {
				if jsonEqual(u.input, c.args) {
					pick = u
					break
				}
				if pick == nil {
					pick = u
				}
			}
		}
		if pick != nil {
			pick.taken = true
			c.id = pick.id
		}
	}
	kept := r.calls[:0]
	for _, c := range r.calls {
		if res, ok := r.results[c.id]; ok && c.id != "" {
			delete(r.results, c.id)
			c.reply <- res
			continue
		}
		kept = append(kept, c)
	}
	r.calls = kept
}

func jsonEqual(a, b json.RawMessage) bool {
	var x, y any
	if json.Unmarshal(a, &x) != nil || json.Unmarshal(b, &y) != nil {
		return false
	}
	xb, _ := json.Marshal(x)
	yb, _ := json.Marshal(y)
	return bytes.Equal(xb, yb)
}

// call is an MCP tools/call (for tool_use id use, "" when Claude Code
// says none): it waits for the agent's result.
func (r *run) call(ctx context.Context, name string, args json.RawMessage, use string) (toolResult, error) {
	offered := name
	if orig, ok := r.names[name]; ok {
		name = orig
	}
	if len(args) == 0 || string(args) == "null" {
		args = json.RawMessage("{}")
	}
	c := &mcpCall{name: name, args: args, use: use, at: time.Now(), reply: make(chan toolResult, 1)}
	r.mu.Lock()
	r.calls = append(r.calls, c)
	r.matchLocked()
	matched := c.id != ""
	p, tui := r.proc.(*tuiProc)
	r.mu.Unlock()
	if tui && !matched {
		// its message may not come until the call is answered (whole.go)
		p.called(use, offered, args)
	}
	select {
	case res := <-c.reply:
		return res, nil
	case <-r.dead:
		return toolResult{}, errors.New("run ended")
	case <-ctx.Done():
		return toolResult{}, ctx.Err()
	}
}

// resume hands the agent's tool results to the waiting run.
func (r *run) resume(results map[string]toolResult, extra []translate.Block) {
	r.mu.Lock()
	defer r.mu.Unlock()
	// the user's words sent beside the results go with the last of them,
	// marked as the user's (magpie: "The user's words beside tool results")
	if len(extra) > 0 {
		var lastID string
		for _, u := range r.uses {
			if _, ok := results[u.id]; ok {
				lastID = u.id
			}
		}
		if res, ok := results[lastID]; ok {
			for _, blk := range extra {
				switch blk.Type {
				case "text":
					res.content = append(res.content, map[string]any{"type": "text", "text": "[user message]\n" + blk.Text})
				case "image":
					if im := mcpImage(blk.Source); im != nil {
						res.content = append(res.content, im)
					}
				}
			}
			results[lastID] = res
		}
	}
	for id, res := range results {
		r.results[id] = res
	}
	r.matchLocked()
}

// callStall is how long an interactive run may hold a call of the agent's
// tool that no reply has told the agent of: Claude Code waits on it, and
// only the agent can answer it, so the turn would wait for ever.
var callStall = 10 * time.Second

// stalled says whether the run waits on such a call.
func (r *run) stalled() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, c := range r.calls {
		if c.id == "" && time.Since(c.at) >= callStall {
			return true
		}
	}
	return false
}

// stream relays the run's next message as the reply; nil when the run, an
// interactive one, stalled before it began (stalled): the caller runs the
// turn again as -p.
func (b *Bridge) stream(ctx context.Context, r *run, t Turn) *Reply {
	r.mu.Lock()
	if t.OnLimits != nil {
		r.onLimits = t.OnLimits
	}
	r.onNotice = t.OnNotice // this turn's: an earlier turn's request is over
	if c := callerOf(ctx); c.Session != "" {
		r.session = c.Session
	}
	r.mu.Unlock()
	var rejected time.Time
	var first event
	var early []event // what Claude Code's own calls found, told before this reply began
	var check <-chan time.Time
	if r.tui {
		tk := time.NewTicker(time.Second)
		defer tk.Stop()
		check = tk.C
	}
	for {
		select {
		case <-check:
			if r.stalled() {
				return nil
			}
			continue
		case ev, ok := <-r.events:
			if !ok {
				msg := "Claude Code ended without a reply"
				if s := strings.TrimSpace(r.stderr.String()); s != "" {
					msg += ": " + s
				}
				return errorReply(statusOf(msg, 502), msg, rejected)
			}
			switch ev.kind {
			case "rejected":
				rejected = ev.reset
				continue
			case "own":
				early = append(early, ev)
				continue
			case "result":
				if ev.err || !rejected.IsZero() {
					r.kill()
					st := statusOf(ev.text, 502)
					if !rejected.IsZero() {
						st = 429
					}
					return errorReply(st, "claude: "+ev.text, rejected)
				}
				r.kill()
				return errorReply(502, "Claude Code finished the turn without a message", time.Time{})
			}
			if ev.typ != "message_start" {
				continue
			}
			first = ev
		case <-ctx.Done():
			r.kill()
			return errorReply(499, "client went away", time.Time{})
		}
		break
	}
	pr, pw := io.Pipe()
	go b.pump(ctx, r, first, early, forcedSearch(t.Req), pw)
	h := http.Header{}
	h.Set("Content-Type", "text/event-stream")
	return &Reply{Status: 200, Header: h, Body: pr}
}

// pump relays the run's message as the reply. A message that ends calling
// only Claude Code's own tools (its WebSearch, search.go) doesn't end the
// reply: its calls are left out, what they found is told as the server
// tool's blocks, and the message after goes on in the same reply, its
// blocks numbered on and its usage added.
func (b *Bridge) pump(ctx context.Context, r *run, first event, early []event, forced bool, pw *io.PipeWriter) {
	stop := ""
	var said strings.Builder
	out := 0                          // the reply's next block index
	idx := map[int]int{}              // this message's block index -> the reply's
	own := map[int]*strings.Builder{} // this message's own calls, by index: their input
	ownIDs := map[int]string{}        // and their ids
	queries := map[string]string{}    // own call id -> its input
	told := map[string]bool{}         // own calls whose results were told
	client := false                   // this message calls one of the agent's tools
	inside := false                   // a message ended on own calls: the reply goes on
	searched, searches := false, 0    // own calls made, results told
	var start map[string]any          // this message's usage, as its message_start told it
	prior := map[string]float64{}     // the usage of the messages before it in this reply
	merged := false
	send := func(typ string, v any) error {
		_, err := fmt.Fprintf(pw, "event: %s\ndata: %s\n\n", typ, mustJSON(v))
		return err
	}
	write := func(ev event) error {
		raw := ev.raw
		if ev.typ == "content_block_start" {
			raw = r.rename(raw)
		}
		_, err := fmt.Fprintf(pw, "event: %s\ndata: %s\n\n", ev.typ, raw)
		return err
	}
	// whole tells a block of the reply's own: a server tool's call (its
	// input in one delta, as Anthropic streams it) or result
	whole := func(cb map[string]any) error {
		input, isUse := cb["input"]
		if isUse {
			c := map[string]any{}
			for k, v := range cb {
				c[k] = v
			}
			c["input"] = map[string]any{}
			cb = c
		}
		err := send("content_block_start", map[string]any{"type": "content_block_start", "index": out, "content_block": cb})
		if isUse && err == nil {
			err = send("content_block_delta", map[string]any{"type": "content_block_delta", "index": out,
				"delta": map[string]any{"type": "input_json_delta", "partial_json": string(mustJSON(input))}})
		}
		if err == nil {
			err = send("content_block_stop", map[string]any{"type": "content_block_stop", "index": out})
		}
		out++
		return err
	}
	tell := func(res ownResult) error {
		var in struct {
			Query string `json:"query"`
		}
		_ = json.Unmarshal([]byte(queries[res.id]), &in)
		use, result := searchBlocks(r.web, in.Query, res)
		searches++
		told[res.id] = true
		if err := whole(use); err != nil {
			return err
		}
		return whole(result)
	}
	// end ends a reply whose last message Claude Code never finished
	end := func() error {
		if err := send("message_delta", map[string]any{"type": "message_delta",
			"delta": map[string]any{"stop_reason": translate.StopEndTurn, "stop_sequence": nil}, "usage": summed(prior, nil, searches)}); err != nil {
			return err
		}
		return send("message_stop", map[string]any{"type": "message_stop"})
	}
	if err := write(first); err != nil {
		r.kill()
		return
	}
	start = messageUsage(first.raw)
	for _, ev := range early {
		if err := tell(ev.own); err != nil {
			r.kill()
			return
		}
	}
	var backlog []event // events read ahead while waiting for an own call's result
	for {
		var ev event
		ok := true
		if len(backlog) > 0 {
			ev, backlog = backlog[0], backlog[1:]
		} else {
			select {
			case ev, ok = <-r.events:
			case <-ctx.Done():
				r.kill()
				pw.CloseWithError(ctx.Err())
				return
			}
		}
		if ok && ev.kind == "stream" && ev.typ == "message_start" && inside {
			// the interactive mode may tell the message after an own call
			// before that call's result (the tap is read ahead of the
			// transcript): the result goes first, as it came
			backlog = append([]event{ev}, backlog...)
			wait := time.NewTimer(3 * time.Second)
		ahead:
			for len(untold(queries, told)) > 0 {
				select {
				case e, more := <-r.events:
					if !more {
						break ahead
					}
					if e.kind == "own" {
						if err := tell(e.own); err != nil {
							wait.Stop()
							r.kill()
							return
						}
						continue
					}
					backlog = append(backlog, e)
				case <-wait.C:
					break ahead
				case <-ctx.Done():
					break ahead
				}
			}
			wait.Stop()
			ev, backlog = backlog[0], backlog[1:]
		}
		if !ok {
			msg := "Claude Code ended mid-reply"
			if s := strings.TrimSpace(r.stderr.String()); s != "" {
				msg += ": " + s
			}
			fmt.Fprintf(pw, "event: error\ndata: %s\n\n", mustJSON(map[string]any{"type": "error", "error": map[string]string{"type": "api_error", "message": msg}}))
			pw.Close()
			return
		}
		switch ev.kind {
		case "own":
			if err := tell(ev.own); err != nil {
				r.kill()
				return
			}
			continue
		case "result":
			if !inside {
				continue
			}
			// Claude Code ended the turn after its own call, before another
			// message: the reply ends here
			if ev.err {
				_ = send("error", map[string]any{"type": "error", "error": map[string]string{"type": "api_error", "message": "claude: " + ev.text}})
				pw.Close()
				r.kill()
				return
			}
			_ = end()
			r.mu.Lock()
			r.reply = strings.TrimSpace(said.String())
			r.mu.Unlock()
			pw.Close()
			r.park(stIdle, b.opt.IdleKeep)
			return
		case "stream":
		default:
			continue
		}
		var at struct {
			Index int `json:"index"`
		}
		_ = json.Unmarshal(ev.raw, &at)
		switch ev.typ {
		case "message_start":
			if inside {
				// the message after Claude Code's own call: the same reply
				inside, idx, own, ownIDs, client = false, map[int]int{}, map[int]*strings.Builder{}, map[int]string{}, false
				start = messageUsage(ev.raw)
			}
			continue
		case "content_block_start":
			var s struct {
				Block struct {
					Type string `json:"type"`
					ID   string `json:"id"`
					Name string `json:"name"`
				} `json:"content_block"`
			}
			_ = json.Unmarshal(ev.raw, &s)
			if s.Block.Type == "tool_use" && s.Block.Name == ownSearch {
				own[at.Index], ownIDs[at.Index] = &strings.Builder{}, s.Block.ID
				searched = true
				continue
			}
			if s.Block.Type == "tool_use" {
				client = true
			}
			idx[at.Index] = out
			out++
		case "content_block_delta":
			if in := own[at.Index]; in != nil {
				var d struct {
					Delta translate.Delta `json:"delta"`
				}
				_ = json.Unmarshal(ev.raw, &d)
				in.WriteString(d.Delta.PartialJSON)
				continue
			}
			var d struct {
				Delta translate.Delta `json:"delta"`
			}
			if json.Unmarshal(ev.raw, &d) == nil && d.Delta.Type == "text_delta" {
				said.WriteString(d.Delta.Text)
			}
		case "content_block_stop":
			if in := own[at.Index]; in != nil {
				queries[ownIDs[at.Index]] = in.String()
				continue
			}
		case "message_delta":
			var d struct {
				Delta struct {
					StopReason string `json:"stop_reason"`
				} `json:"delta"`
				Usage map[string]any `json:"usage"`
			}
			_ = json.Unmarshal(ev.raw, &d)
			final := overlay(start, d.Usage)
			if d.Delta.StopReason == translate.StopToolUse && len(own) > 0 && !client {
				// Claude Code runs its own call and goes on: not the end
				addUsage(prior, final)
				inside, merged = true, true
				continue
			}
			if d.Delta.StopReason != "" {
				stop = d.Delta.StopReason
			}
			if forced && !searched {
				// the agent asked a search and none could be made (the
				// account's Claude Code offered no WebSearch): say so, as
				// Anthropic does, rather than answer as if it had searched
				id := "srvtoolu_" + randomToken()[:24]
				if err := whole(map[string]any{"type": "server_tool_use", "id": id, "name": r.web, "input": map[string]any{"query": ""}}); err != nil {
					r.kill()
					return
				}
				if err := whole(searchError(id)); err != nil {
					r.kill()
					return
				}
				b.opt.Log.Warn("claude bridge: a web search was asked and the run made none", "account", accountName(r.dir))
			}
			if merged || searches > 0 {
				var m map[string]any
				_ = json.Unmarshal(ev.raw, &m)
				m["usage"] = summed(prior, final, searches)
				ev.raw = mustJSON(m)
			}
		case "message_stop":
			if inside {
				continue
			}
		}
		if n, ok := idx[at.Index]; ok && n != at.Index && strings.HasPrefix(ev.typ, "content_block_") {
			var m map[string]any
			if json.Unmarshal(ev.raw, &m) == nil {
				m["index"] = n
				ev.raw = mustJSON(m)
			}
		}
		if err := write(ev); err != nil {
			r.kill()
			return
		}
		if ev.typ != "message_stop" {
			continue
		}
		if stop == translate.StopToolUse {
			r.mu.Lock()
			r.lastIDs = map[string]bool{}
			for _, u := range r.uses {
				r.lastIDs[u.id] = true
			}
			r.mu.Unlock()
			pw.Close()
			r.park(stWaiting, b.opt.WaitKeep)
			return
		}
		// the turn is over: Claude Code's result line follows
		wait := time.NewTimer(10 * time.Second)
	drain:
		for {
			select {
			case ev, ok := <-r.events:
				if !ok || ev.kind == "result" {
					break drain
				}
			case <-wait.C:
				break drain
			}
		}
		wait.Stop()
		r.mu.Lock()
		r.reply = strings.TrimSpace(said.String())
		r.mu.Unlock()
		pw.Close()
		r.park(stIdle, b.opt.IdleKeep)
		return
	}
}

const mcpPrefix = "mcp__paddock__"

// rename gives a tool call the agent's own name.
func (r *run) rename(raw json.RawMessage) json.RawMessage {
	var m map[string]any
	if json.Unmarshal(raw, &m) != nil {
		return raw
	}
	cb, _ := m["content_block"].(map[string]any)
	if cb == nil || cb["type"] != "tool_use" {
		return raw
	}
	name, _ := cb["name"].(string)
	if bn, ok := strings.CutPrefix(name, mcpPrefix); ok {
		if orig, ok := r.names[bn]; ok {
			cb["name"] = orig
		} else {
			cb["name"] = bn
		}
	}
	b, err := json.Marshal(m)
	if err != nil {
		return raw
	}
	return b
}

func mustJSON(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}

// statusOf reads an HTTP status from what Claude Code said of a failure.
func statusOf(text string, def int) int {
	t := strings.ToLower(text)
	switch {
	case strings.Contains(t, "prompt is too long"):
		return 400
	case strings.Contains(t, "rate limit") || strings.Contains(t, "usage limit") || strings.Contains(t, "limit reached") ||
		strings.Contains(t, "hit your") || strings.Contains(t, " 429"):
		return 429
	case strings.Contains(t, "/login") || strings.Contains(t, "not logged in") || strings.Contains(t, "invalid api key") ||
		strings.Contains(t, "oauth") || strings.Contains(t, " 401") || strings.Contains(t, "authentication"):
		return 401
	case strings.Contains(t, "overloaded") || strings.Contains(t, " 529"):
		return 529
	case strings.Contains(t, "as many as may run"):
		return 503
	case strings.Contains(t, "not installed") || strings.Contains(t, "executable file not found"):
		return 503
	}
	return def
}

func errorReply(status int, msg string, reset time.Time) *Reply {
	h := http.Header{}
	h.Set("Content-Type", "application/json")
	if !reset.IsZero() && reset.After(time.Now()) {
		h.Set("anthropic-ratelimit-unified-status", "rejected")
		h.Set("anthropic-ratelimit-unified-reset", strconv.FormatInt(reset.Unix(), 10))
		h.Set("Retry-After", strconv.Itoa(int(time.Until(reset).Seconds())+1))
	}
	typ := "api_error"
	switch status {
	case 400:
		typ = "invalid_request_error"
	case 401:
		typ = "authentication_error"
	case 429:
		typ = "rate_limit_error"
	case 529:
		typ = "overloaded_error"
	}
	body := mustJSON(map[string]any{"type": "error", "error": map[string]string{"type": typ, "message": msg}})
	return &Reply{Status: status, Header: h, Body: io.NopCloser(bytes.NewReader(body))}
}

// tail keeps the last few KB a process wrote.
type tail struct {
	mu  sync.Mutex
	buf []byte
}

func (t *tail) Write(p []byte) (int, error) {
	t.mu.Lock()
	t.buf = append(t.buf, p...)
	if len(t.buf) > 4096 {
		t.buf = t.buf[len(t.buf)-4096:]
	}
	t.mu.Unlock()
	return len(p), nil
}

func (t *tail) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return string(t.buf)
}

// ---- the MCP server Claude Code calls the agent's tools through ----

func (b *Bridge) server() (string, error) {
	b.srvOnce.Do(func() {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			b.srvErr = err
			return
		}
		b.addr = ln.Addr().String()
		mux := http.NewServeMux()
		mux.HandleFunc("/mcp/{token}", b.mcp)
		go func() { _ = (&http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}).Serve(ln) }()
	})
	return b.addr, b.srvErr
}

func (b *Bridge) mcp(w http.ResponseWriter, req *http.Request) {
	b.mu.Lock()
	r := b.byToken[req.PathValue("token")]
	b.mu.Unlock()
	if r == nil {
		http.Error(w, "no such run", http.StatusNotFound)
		return
	}
	if req.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	var msg struct {
		ID     json.RawMessage `json:"id"`
		Method string          `json:"method"`
		Params json.RawMessage `json:"params"`
	}
	if err := json.NewDecoder(io.LimitReader(req.Body, 64<<20)).Decode(&msg); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if len(msg.ID) == 0 { // a notification
		w.WriteHeader(http.StatusAccepted)
		return
	}
	var result any
	var rpcErr map[string]any
	switch msg.Method {
	case "initialize":
		var p struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		_ = json.Unmarshal(msg.Params, &p)
		if p.ProtocolVersion == "" {
			p.ProtocolVersion = "2025-06-18"
		}
		result = map[string]any{"protocolVersion": p.ProtocolVersion, "capabilities": map[string]any{"tools": map[string]any{}},
			"serverInfo": map[string]any{"name": "paddock", "version": "1"}}
	case "ping":
		result = map[string]any{}
	case "tools/list":
		r.lonce.Do(func() { close(r.listed) })
		tools := r.tools
		if tools == nil {
			tools = []map[string]any{}
		}
		result = map[string]any{"tools": tools}
	case "tools/call":
		var p struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
			Meta      struct {
				Use string `json:"claudecode/toolUseId"`
			} `json:"_meta"`
		}
		_ = json.Unmarshal(msg.Params, &p)
		res, err := r.call(req.Context(), p.Name, p.Arguments, p.Meta.Use)
		if err != nil {
			rpcErr = map[string]any{"code": -32000, "message": err.Error()}
			break
		}
		content := res.content
		if len(content) == 0 {
			content = []map[string]any{{"type": "text", "text": ""}}
		}
		result = map[string]any{"content": content, "isError": res.isError}
	default:
		rpcErr = map[string]any{"code": -32601, "message": "method not found: " + msg.Method}
	}
	out := map[string]any{"jsonrpc": "2.0", "id": msg.ID}
	if rpcErr != nil {
		out["error"] = rpcErr
	} else {
		out["result"] = result
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(out)
}
