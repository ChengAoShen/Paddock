package claude

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"paddock/internal/claudetui"
	"paddock/internal/config"
	hideproc "paddock/internal/proc"
)

// How a session's Claude Code runs (Launch.RunMode, the program's setting
// 运行方式): Save mode (省额度), its real interactive mode (tui.go), or
// Compatible mode (兼容), -p's stream-json. "" decides by the account:
// a subscription's sign-in runs Save mode; an API key, or Paddock's
// gateway (ANTHROPIC_API_KEY, ANTHROPIC_AUTH_TOKEN, ANTHROPIC_BASE_URL),
// runs Compatible mode, as a request billed by its tokens costs the same
// whichever entrypoint sends it.
const (
	RunSave   = "save"
	RunCompat = "compat"
)

// lines tuiChild writes beside Claude Code's own
const (
	// fallbackLine asks the session to run a message's turn as -p:
	// {"type": fallbackLine, "why": ..., "line": <the user line>}
	fallbackLine = "paddock_fallback"
	// fallbackNotice tells why something ran as -p: {"type": "system",
	// "subtype": fallbackNotice, "why": ...}
	fallbackNotice = "paddock_fallback_notice"
)

// compatTitle is the conversation's line when a turn ran in Compatible
// mode where Save mode was to run; its description is the reason.
const compatTitle = "Used Compatible mode this time"

// backoffs keeps Save mode's failures by account, in Paddock's home, for
// every session's driver (one process each) to read.
var (
	backoffMu  sync.Mutex
	backoffFor = map[string]*claudetui.Backoff{}
)

// BackoffFile is where Save mode's failures and the latest run modes are
// kept, by account (its Claude config folder; "" the default one).
func BackoffFile() string { return filepath.Join(config.Home(), "claude-run-modes.json") }

func (o Options) backoff() *claudetui.Backoff {
	path := o.StateFile
	if path == "" {
		path = BackoffFile()
	}
	backoffMu.Lock()
	defer backoffMu.Unlock()
	b := backoffFor[path]
	if b == nil {
		b = claudetui.NewBackoff(path)
		backoffFor[path] = b
	}
	return b
}

// env is the child's environment.
func (s *session) env() []string {
	return append(append(os.Environ(), "CLAUDE_CODE_FORWARD_SUBAGENT_TEXT=1"), s.a.opts.Env...)
}

// account is the Claude config folder the session runs under ("" the
// default).
func account(env []string) string {
	dir := ""
	for _, e := range env {
		if v, ok := strings.CutPrefix(e, "CLAUDE_CONFIG_DIR="); ok {
			dir = v
		}
	}
	return dir
}

// billedByToken says the session's requests are billed by their tokens:
// an API key, or Paddock's gateway.
func billedByToken(env []string) bool {
	vals := map[string]string{}
	for _, e := range env {
		k, v, _ := strings.Cut(e, "=")
		vals[k] = v
	}
	for _, k := range []string{"ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN", "ANTHROPIC_BASE_URL"} {
		if strings.TrimSpace(vals[k]) != "" {
			return true
		}
	}
	return false
}

// saveMode says whether the session's next start is Save mode, and when
// it is not though it was to be, why (told in the conversation).
func (s *session) saveMode(env []string) (bool, string) {
	mode := s.a.opts.RunMode
	if mode == "" {
		s.mu.Lock()
		mode = s.runMode
		s.mu.Unlock()
	}
	if mode == RunCompat || billedByToken(env) {
		return false, ""
	}
	s.mu.Lock()
	rewind := s.fork != "" || s.resumeAt != ""
	s.mu.Unlock()
	if rewind {
		return false, whyRewind
	}
	if g := givenSettings(s.args()); g != nil && g["disableAllHooks"] == true {
		return false, whyHooksOff
	}
	if why := s.a.opts.backoff().Resting(account(env), claudetui.Version(s.a.opts.bin(), env)); why != "" {
		return false, whyTUIResting
	}
	return true, ""
}

// whyRewind: Claude Code cuts a conversation (--resume-session-at) only
// in print mode.
const whyRewind = "a rewound or forked conversation starts in Compatible mode"

// whyHooksOff: Save mode's approvals are hooks, and the program's settings
// turn hooks off.
const whyHooksOff = "the program's settings turn hooks off, and Save mode's approvals are hooks"

// tuiWorked is Save mode giving a reply: the account's failures are
// forgotten.
func (o Options) tuiWorked(s *session) {
	s.mu.Lock()
	first := !s.tuiReplied
	s.tuiReplied = true
	s.mu.Unlock()
	if first {
		o.backoff().Worked(account(s.env()))
	}
}

// tuiFailed keeps that Save mode failed for the session's account, logs
// it, and tells the conversation that this turn runs in Compatible mode.
func (s *session) tuiFailed(why, detail string) {
	env := s.env()
	version := claudetui.Version(s.a.opts.bin(), env)
	d := s.a.opts.backoff().Failed(account(env), version, why)
	fmt.Fprintf(s.stderr(), "claude: Save mode failed (%s): %s; Compatible mode for %s\n", why, detail, d)
	s.compatNotice(why)
}

// compatNotice tells the conversation a turn runs in Compatible mode, and
// why.
func (s *session) compatNotice(why string) {
	s.notice("info", compatTitle, "reason: "+why)
}

func (s *session) stderr() interface{ Write([]byte) (int, error) } {
	if s.a.opts.Stderr != nil {
		return s.a.opts.Stderr
	}
	return os.Stderr
}

// ran keeps how the session's account's latest run ran, for the page.
func (s *session) ran(mode, why string) {
	env := s.env()
	if billedByToken(env) {
		// an API key or the gateway: no sign-in's run to record, and
		// recording it under the default key would hide that sign-in's
		return
	}
	s.a.opts.backoff().Ran(account(env), claudetui.RunMode{Mode: mode, Why: why, Version: claudetui.Version(s.a.opts.bin(), env)})
}

// probeCommands asks a -p Claude Code, which asks nothing of the model, for
// its commands and models (its initialize reply), which the interactive
// mode doesn't tell; the "/" menu and the model choice show them.
func (s *session) probeCommands(env []string) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	resp, err := probeInitialize(ctx, s.a.opts.bin(), append(append([]string{}, s.a.opts.Args...),
		"-p", "--input-format", "stream-json", "--output-format", "stream-json", "--verbose",
		"--strict-mcp-config", "--settings", `{"disableAllHooks":true}`, "--no-session-persistence"), env, s.cwd)
	if err != nil {
		return
	}
	s.noteCommandInfo(resp)
	var r struct {
		Commands []struct {
			Name string `json:"name"`
		} `json:"commands"`
	}
	_ = json.Unmarshal(resp, &r)
	names := make([]string, 0, len(r.Commands))
	for _, c := range r.Commands {
		names = append(names, c.Name)
	}
	s.commandsChanged(names)
}

// probeInitialize starts Claude Code with args, sends initialize, and
// returns its reply, then ends it: no message is sent, so the model is
// asked nothing.
func probeInitialize(ctx context.Context, bin string, args, env []string, dir string) (json.RawMessage, error) {
	cmd := hideproc.Hide(exec.CommandContext(ctx, bin, args...))
	cmd.Dir, cmd.Env = dir, env
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	defer func() {
		_ = in.Close()
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	}()
	if _, err := in.Write([]byte(`{"type":"control_request","request_id":"probe","request":{"subtype":"initialize"}}` + "\n")); err != nil {
		return nil, err
	}
	sc := bufio.NewScanner(out)
	sc.Buffer(make([]byte, 64<<10), 16<<20)
	for sc.Scan() {
		var l struct {
			Type     string `json:"type"`
			Response struct {
				RequestID string          `json:"request_id"`
				Subtype   string          `json:"subtype"`
				Response  json.RawMessage `json:"response"`
			} `json:"response"`
		}
		if json.Unmarshal(sc.Bytes(), &l) == nil && l.Type == "control_response" && l.Response.RequestID == "probe" {
			if l.Response.Subtype != "success" {
				return nil, fmt.Errorf("initialize: %s", l.Response.Subtype)
			}
			return l.Response.Response, nil
		}
	}
	return nil, fmt.Errorf("no initialize reply")
}
