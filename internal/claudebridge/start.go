package claudebridge

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"paddock/internal/claudetui"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"paddock/internal/netproxy"
	"paddock/internal/proc"
	"paddock/internal/translate"
)

// How a run is started: its tools, environment, flags and process.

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

// addTools has the run offer these tools as they are, beside those it
// offers; it says whether it offers any it didn't. r.mu is held, or the
// run isn't known yet.
func (r *run) addTools(tools []translate.Tool) bool {
	changed := false
	for _, tl := range agentTools(tools) {
		h := toolHash(tl)
		if r.defs[tl.Name] == h {
			continue
		}
		if !changed {
			r.tools = slices.Clone(r.tools) // tools/list may be telling the old ones
		}
		changed = true
		def := map[string]any{"description": tl.Description, "inputSchema": objectSchema(tl.InputSchema)}
		if _, had := r.defs[tl.Name]; had {
			// offered before, defined otherwise now: in its place
			for i, old := range r.tools {
				if bn, _ := old["name"].(string); r.names[bn] == tl.Name {
					def["name"] = bn
					r.tools[i] = def
				}
			}
			r.defs[tl.Name] = h
			continue
		}
		bn := offeredName(tl.Name)
		if _, taken := r.names[bn]; taken {
			bn = bridgeName(tl.Name) // the agent has both X and mcp__paddock__X
		}
		def["name"] = bn
		r.names[bn] = tl.Name
		r.defs[tl.Name] = h
		r.tools = append(r.tools, def)
	}
	return changed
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
			// set below: a value of the gateway's own would undo them
			"DISABLE_AUTO_COMPACT", "CLAUDE_CODE_DISABLE_AUTO_MEMORY", "ENABLE_CLAUDEAI_MCP_SERVERS", "CLAUDE_CODE_DISABLE_ARTIFACT",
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
		"CLAUDE_CODE_MCP_AUTO_BACKGROUND_MS=0", "CLAUDE_CODE_MCP_TOOL_IDLE_TIMEOUT=0",
		// what would rewrite a run's prompt behind the agent's back (magpie's
		// cleanClaudeEnvTTL): Claude Code compacting the conversation itself,
		// a memory one run wrote in the shared work folder put in every
		// run's system prompt, the account's claude.ai MCP servers' tools,
		// and the Artifact tool's scratchpad named in the environment
		"DISABLE_AUTO_COMPACT=1", "CLAUDE_CODE_DISABLE_AUTO_MEMORY=1", "ENABLE_CLAUDEAI_MCP_SERVERS=0", "CLAUDE_CODE_DISABLE_ARTIFACT=1")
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

// start starts a run for t, ready for prompt (its first message): with
// resume, Claude Code's interactive mode resumes that suspended session
// (r.resumed); when it can't, the run starts fresh, and the session is
// dropped.
func (b *Bridge) start(ctx context.Context, t Turn, resume *suspended, prompt []map[string]any, reason string) (*run, error) {
	if q, ok := b.askingFor(t.ConfigDir, callerOf(ctx).Session); ok && b.interactive() {
		// the account's Claude Code waits on the person (question.go): no
		// other process asks it again, and no -p run goes round it
		return nil, &questionErr{q}
	}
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
	resumeID := ""
	if resume != nil {
		resumeID = resume.sid
	}
	dropResume := func() {
		if resume != nil && resumeID == "" {
			resume.drop()
		}
	}
	tmp, err := tempDir("")
	if err != nil {
		return nil, err
	}
	r := &run{b: b, dir: t.ConfigDir, model: t.runModel(), effort: t.effort(), ownEffort: t.effort(), thinkOff: t.thinkOff(), fast: t.Fast, token: randomToken(), tmp: tmp,
		sysHash: hashOf(systemText(t.Req)), toolsHash: toolsKey(t.Req.Tools), web: webSearchTool(t.Req.Tools),
		names: map[string]string{}, defs: map[string]string{}, events: make(chan event, 4096), dead: make(chan struct{}), listed: make(chan struct{}),
		stderr: &tail{}, results: map[string]toolResult{}, lastIDs: map[string]bool{}, ownIDs: map[string]bool{}, started: time.Now(),
		onLimits: t.OnLimits, onNotice: t.OnNotice}
	r.addTools(t.Req.Tools)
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
	// the MCP server's address holds the run's token: in a file only this
	// user reads, not on the command line any user's ps shows
	mcp, _ := json.Marshal(map[string]any{"mcpServers": map[string]any{
		"paddock": map[string]any{"type": "http", "url": "http://" + addr + "/mcp/" + r.token},
	}})
	mcpPath := filepath.Join(tmp, "mcp.json")
	if err := os.WriteFile(mcpPath, mcp, 0o600); err != nil {
		os.RemoveAll(tmp)
		return nil, err
	}
	args := []string{"-p", "--output-format", "stream-json", "--input-format", "stream-json",
		"--include-partial-messages", "--verbose", "--model", r.model,
		"--strict-mcp-config", "--mcp-config", mcpPath,
		"--setting-sources", "", "--settings", runSettings(t.Fast),
		"--system-prompt-file", sysPath}
	args = append(args, toolArgs(r.web != "")...)
	if r.effort != "" {
		args = append(args, "--effort", r.effort)
	}
	if r.thinkOff {
		args = append(args, "--thinking", "disabled")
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
	why := b.printWhy(t, version, prompt)
	if resume != nil && resume.print != (why != "") {
		// a -p session is resumed by -p alone, an interactive one by the
		// interactive mode
		resumeID = ""
	}
	if why == "" {
		tp, err := startTUI(ctx, bin, args, env, t.ConfigDir, tmp, r.listed, r.stderr, resumeID)
		if qe := claudetui.AsQuestion(err); qe != nil && tp != nil {
			// the person's to answer: the process is kept for it, with
			// its place and folder, until it ends (question.go)
			unregister()
			if resumeID != "" {
				b.addSuspended(resume) // the next turn may resume it yet
			}
			ok = true
			q := b.hold(t.ConfigDir, callerOf(ctx).Session, tp.Driver, qe.Text, func() {
				tp.askedDone()
				os.RemoveAll(tmp)
				release()
			})
			return nil, &questionErr{q}
		}
		if err != nil && resumeID != "" && ctx.Err() == nil {
			b.opt.Log.Info("claude bridge: the suspended session couldn't be resumed; a new run is told the conversation", "account",
				accountName(t.ConfigDir), "err", firstLine(err.Error()))
			resumeID = ""
			dropResume()
			tp, err = startTUI(ctx, bin, args, env, t.ConfigDir, tmp, r.listed, r.stderr, "")
		}
		switch {
		case err == nil:
			p, r.tui, r.resumed = tp, true, resumeID != ""
			m := RunMode{Mode: ModeInteractive, Streaming: tp.streaming, Version: version}
			if !tp.streaming {
				m.Why = whyNoTap
			}
			b.setMode(t.ConfigDir, m)
		case ctx.Err() != nil:
			unregister()
			os.RemoveAll(tmp)
			if resumeID != "" {
				b.addSuspended(resume) // the next turn may resume it yet
			}
			return nil, ctx.Err()
		default:
			why = "the interactive mode didn't start: " + firstLine(err.Error())
			d := b.tuiFailed(t.ConfigDir, version, why)
			b.opt.Log.Warn("claude bridge: the interactive mode didn't start; running claude -p", "account", accountName(t.ConfigDir),
				"version", version, "for", d, "err", err)
		}
	} else if b.interactive() {
		b.opt.Log.Debug("claude bridge: this run is claude -p", "why", why)
	}
	if p == nil && (resume == nil || !resume.print) {
		resumeID = ""
	}
	dropResume()
	if p == nil && why != whyImages && why != whyImageKind && why != whyUntaken {
		// a turn with images, or whose message wasn't taken, says nothing
		// of how the account's runs go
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
		sid := resumeID
		if sid == "" {
			sid = newSessionID()
		}
		if err == nil {
			pp, err = startPrint(bin, args, env, work, t.ConfigDir, sid, resumeID != "", r.stderr)
		}
		if err != nil {
			unregister()
			os.RemoveAll(tmp)
			if resumeID != "" {
				b.addSuspended(resume) // the next turn may resume it yet
			}
			return nil, err
		}
		p, r.resumed, r.printWhy = pp, resumeID != "", why
		r.printOnce = why == whyImages || why == whyImageKind || why == whyUntaken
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
		// the folder goes before the run leaves the bridge's list: Close
		// (which lists the runs) must not return with one still there
		os.RemoveAll(tmp)
		unregister()
		release()
	}()
	mode := ModePrint
	if r.tui {
		mode = ModeInteractive
	}
	if r.resumed && resume.ids == nil {
		reason = "resumed suspended session"
	}
	b.opt.Log.Info("claude bridge: run started", "session", callerOf(ctx).Session, "reason", reason,
		"model", t.Model, "account", accountName(t.ConfigDir), "tools", len(r.tools), "mode", mode)
	return r, nil
}

func (b *Bridge) interactive() bool { return b.opt.Mode != ModePrint }

// printWhy is why a new run for t is -p, "" when it is the interactive
// mode's: print mode chosen, the account's interactive mode failing to
// start or stalling on this Claude Code version a moment ago, or an image
// the interactive mode can't be pasted (imagesPrint).
func (b *Bridge) printWhy(t Turn, version string, prompt []map[string]any) string {
	if !b.interactive() {
		return whyPrintChosen
	}
	if t.print != "" {
		return t.print
	}
	if why := b.tuiResting(t.ConfigDir, version); why != "" {
		return why
	}
	if imagesPrint(prompt) {
		return whyImageKind
	}
	return ""
}

// imagesPrint says a message with these blocks goes to -p: it has an image
// the interactive mode can't be pasted (one by URL, or of a type its
// prompt doesn't take). Such a turn's run is -p; the conversation's next
// turn that has none goes back to the interactive mode (findIdle). An
// image that could be pasted and wasn't sends only its own turn to -p
// (Serve): the account's next image is pasted again.
func imagesPrint(blocks []map[string]any) bool {
	if !hasImage(blocks) {
		return false
	}
	for _, blk := range blocks {
		if blk["type"] == "text" {
			continue
		}
		src, _ := blk["source"].(map[string]any)
		mt, _ := src["media_type"].(string)
		if blk["type"] != "image" || src["type"] != "base64" || claudetui.ImageTypes[mt] == "" {
			return true
		}
	}
	return false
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
	job    *proc.Job
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	stdout io.Reader
	// its session, kept by Claude Code in projects; keep: suspended, its
	// files kept as it ends (suspend.go, ended.go)
	sid, projects string
	keep          atomic.Bool
}

// startPrint starts claude -p in session sid, resumed when resume says so.
func startPrint(bin string, args, env []string, dir, configDir, sid string, resume bool, stderr io.Writer) (*printProc, error) {
	flag := "--session-id"
	if resume {
		flag = "--resume"
	}
	args = append(slices.Clone(args), flag, sid)
	cmd := proc.Hide(exec.Command(bin, args...))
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
	return &printProc{cmd: cmd, job: proc.TrackProcess(cmd.Process.Pid), stdin: stdin, stdout: stdout, sid: sid,
		projects: filepath.Join(configHome(configDir), "projects")}, nil
}

func (p *printProc) Write(b []byte) (int, error) { return p.stdin.Write(b) }
func (p *printProc) Close() error                { return p.stdin.Close() }
func (p *printProc) Stdout() io.Reader           { return p.stdout }
func (p *printProc) Wait() error {
	defer p.job.Close()
	err := p.cmd.Wait()
	if !p.keep.Load() {
		// its own files alone: it may run in the agent's project folder
		removeSession(p.projects, p.sid)
	}
	return err
}
func (p *printProc) Kill() { p.job.KillProcess(p.cmd.Process) }

func accountName(dir string) string {
	if dir == "" {
		return "default"
	}
	return dir
}
