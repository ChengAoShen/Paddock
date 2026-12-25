package claudebridge

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"paddock/internal/claudetui"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Claude Code's interactive mode, driven as a person at a keyboard drives
// it. Anthropic counts a request by its entrypoint: the interactive mode's
// "cli", where -p's is "sdk-cli", which costs about twice as much of the
// plan's allowance (anthropics/claude-code#97074). Ported from magpie's
// claude-tui-helper (internal/claudetui, github.com/yetone/magpie, MIT),
// cut down and run in-process: tuiProc stands where the -p process stands,
// taking the same stream-json user lines on its input and telling the
// same stream-json on its output, so a run goes on as a -p run does.
//
//   - Claude Code runs in a pseudo-terminal (term.go) with the -p run's
//     model, tools, MCP server, settings, effort and system prompt, its
//     permission prompts kept and only Paddock's MCP tools (and the
//     run's WebSearch) allowed (interactiveArgs), under a session id of
//     the run's own.
//   - It is ready once its prompt shows and it has listed the tools of the
//     run's MCP server; the trust question (asked of Paddock's own work
//     folder) and the first-run screens are answered as a person would.
//   - Each user message is typed into the prompt in parts Claude Code takes
//     as typed (bracketed pastes) and sent with Enter; an image goes as
//     the path of a file it is written to, which the prompt takes as the
//     image ("[Image #1]"), or the turn runs again as -p.
//   - Replies stream from the tap (tap.go) where Claude Code loads it, and
//     are told a whole message at a time from the session's transcript
//     where it doesn't (whole.go: Claude Code 2.1.339 and later ignore
//     BUN_OPTIONS). The transcript (<config>/projects/*/<session>.jsonl)
//     also says when a message was taken, when a turn ended
//     (turn_duration) and when it failed (a <synthetic> API error).
//   - Without the tap, a call of the agent's tool the transcript doesn't
//     show in time tells itself (whole.go): Claude Code may write the
//     message calling it only once the call is answered; a call of a
//     message left out for that tells itself as it is made.

// process is a run's Claude Code: stream-json in (Write) and out (Stdout).
type process interface {
	io.WriteCloser
	Stdout() io.Reader
	Wait() error
	Kill()
}

type tuiProc struct {
	*claudetui.Driver
	sid      string
	projects string
	// keep: the session is suspended (suspend.go), its files kept as the
	// run ends; skip: how much of its transcript an earlier run wrote
	keep atomic.Bool
	skip int64
	// asked: the question Claude Code showed in place of its prompt as a
	// message was to be typed (take)
	asked atomic.Pointer[claudetui.QuestionError]
	tap   *tap
	// streaming: the tap is on, and replies stream as Anthropic sends
	// them; without it each is told whole from the transcript (whole.go)
	streaming bool
	whole     *wholeMsg
	model     string
	// the agent's calls Claude Code made (called), those tail holds until
	// they are told, the ids of those that told themselves and of every
	// call the client was shown, the calls of left-out messages not shown
	// yet (their input as written), and the usage of left-out messages
	// (whole.go)
	calls   chan heldCall
	held    []heldCall
	told    map[string]bool
	given   map[string]bool
	written map[string]json.RawMessage
	owed    map[string]float64
	errs    io.Writer

	inR  *io.PipeReader
	inW  *io.PipeWriter
	outR *io.PipeReader
	outW *io.PipeWriter

	outMu sync.Mutex
	done  chan struct{}
}

func (p *tuiProc) Write(b []byte) (int, error) { return p.inW.Write(b) }
func (p *tuiProc) Close() error                { return p.inW.Close() }
func (p *tuiProc) Stdout() io.Reader           { return p.outR }
func (p *tuiProc) Wait() error                 { <-p.done; return p.T.Exit() }
func (p *tuiProc) Kill()                       { go p.T.Stop() }

// interactiveArgs are -p arguments made the interactive mode's (magpie's
// interactiveArgs): without what only -p takes, permission prompts kept
// and Paddock's MCP tools allowed (with WebSearch when the run has it),
// where -p denies what it doesn't allow (--permission-mode dontAsk).
func interactiveArgs(pargs []string, sid string) []string {
	var out []string
	for i := 0; i < len(pargs); i++ {
		switch pargs[i] {
		case "-p", "--print", "--verbose", "--include-partial-messages", "--dangerously-skip-permissions",
			"--no-session-persistence", "--replay-user-messages":
			continue
		case "--output-format", "--input-format", "--permission-mode", "--allowedTools":
			i++
			continue
		}
		out = append(out, pargs[i])
	}
	allowed := "mcp__paddock"
	for i := 0; i+1 < len(pargs); i++ {
		if pargs[i] == "--tools" && pargs[i+1] != "" {
			allowed += "," + pargs[i+1] // Claude Code's own tools the run has (WebSearch)
		}
	}
	return append(out, "--permission-mode", "default", "--allowedTools", allowed, "--no-chrome", "--session-id", sid)
}

// resumeArgs are interactiveArgs resuming session sid rather than
// starting it.
func resumeArgs(args []string, sid string) []string { return claudetui.ResumeArgs(args, sid) }

// tuiEnv is env for a Claude Code in a terminal: without the tap's from a
// run above, with extra (the tap's).
func tuiEnv(env, extra []string) []string { return claudetui.Env(env, extra, tapEnv, guardEnv) }

// newSessionID is a session id of a run's own.
func newSessionID() string { return claudetui.NewSessionID() }

// configHome is the folder Claude Code keeps its state in for dir.
func configHome(dir string) string { return claudetui.ConfigHome(dir) }

// workDir is the folder interactive runs work in: one of Paddock's own,
// the same for every run, so Claude Code asks to trust it once per account
// and keeps one entry for it (magpie's claudeWorkDir, #4830).
func workDir() (string, error) {
	base, err := os.UserCacheDir()
	if err != nil {
		base = os.TempDir()
	}
	dir := filepath.Join(base, "paddock", "claude-work")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	return dir, nil
}

// startTUI starts Claude Code's interactive mode with the -p run's
// arguments, and returns once it is ready for a message. It never becomes
// a -p run itself: an error is the caller's to fall back on. With resume,
// it resumes that session (suspend.go), its transcript read from where
// the earlier run left it; it then keeps the session's files when it
// fails to start, for the caller to drop. A question Claude Code asks
// before its prompt (a *claudetui.QuestionError) is returned with the
// process, which is kept as it is for the person (question.go): the
// caller holds it, and drops it (askedDone) once it has ended.
func startTUI(ctx context.Context, bin string, pargs, env []string, configDir, images string, listed <-chan struct{}, errs io.Writer, resume string) (*tuiProc, error) {
	dir, err := workDir()
	if err != nil {
		return nil, err
	}
	tp, tenv := newTap()
	if tp == nil {
		return nil, errors.New("the tap that streams Claude Code's replies could not be written")
	}
	p := &tuiProc{sid: newSessionID(), projects: filepath.Join(configHome(configDir), "projects"), tap: tp,
		errs: errs, done: make(chan struct{}), calls: make(chan heldCall, 64),
		told: map[string]bool{}, given: map[string]bool{}, written: map[string]json.RawMessage{}, owed: map[string]float64{}}
	for i := 0; i+1 < len(pargs); i++ {
		if pargs[i] == "--model" {
			p.model = pargs[i+1]
		}
	}
	args := interactiveArgs(pargs, p.sid)
	if resume != "" {
		p.sid = resume
		p.skip = sessionSize(p.projects, resume)
		p.keep.Store(true) // until it is ready: the caller drops what fails
		args = resumeArgs(args, resume)
	}
	tp.out = p
	t, err := claudetui.StartTerm(bin, args, tuiEnv(env, tenv), dir)
	if err != nil {
		tp.drop()
		return nil, fmt.Errorf("Claude Code's interactive mode could not start: %w", err)
	}
	p.Driver = claudetui.NewDriver(t, listed, images)
	if err := p.Ready(ctx); err != nil {
		if claudetui.AsQuestion(err) != nil && ctx.Err() == nil {
			return p, err
		}
		t.Stop()
		tp.drop()
		p.dropSession()
		return nil, err
	}
	p.keep.Store(false)
	tp.read()
	p.streaming = tp.on
	p.inR, p.inW = io.Pipe()
	p.outR, p.outW = io.Pipe()
	go p.take()
	go func() {
		p.tail()
		tp.drop()
		p.dropSession()
		p.outW.Close()
		close(p.done)
	}()
	return p, nil
}

// askedDone drops what a process returned for a question (startTUI)
// leaves, once it has ended.
func (p *tuiProc) askedDone() {
	p.tap.drop()
	p.dropSession()
}

// dropSession removes what Claude Code kept of the run's session, unless
// the run is suspended (keep): its next turn resumes it (suspend.go),
// and the bridge drops it once that is past. The work folder is Paddock's
// alone, so a session in its project folder a day old was left by a
// Paddock that ended without removing it.
func (p *tuiProc) dropSession() {
	if p.keep.Load() {
		return
	}
	dropSessionFiles(p.projects, p.sid)
}

// dropSessionFiles removes a session's files, and those of sessions a day
// old beside it.
func dropSessionFiles(projects, sid string) {
	if sid == "" || strings.ContainsAny(sid, `/\*?[`) {
		return
	}
	m, _ := filepath.Glob(filepath.Join(projects, "*", sid+"*"))
	for _, f := range m {
		_ = os.RemoveAll(f)
	}
	if len(m) == 0 {
		return
	}
	left, _ := filepath.Glob(filepath.Join(filepath.Dir(m[0]), "*.jsonl"))
	for _, f := range left {
		if fi, err := os.Stat(f); err == nil && time.Since(fi.ModTime()) > 24*time.Hour {
			_ = os.Remove(f)
		}
	}
}

func (p *tuiProc) emit(v any) {
	b, _ := json.Marshal(v)
	p.outMu.Lock()
	defer p.outMu.Unlock()
	_, _ = p.outW.Write(append(b, '\n'))
}

func (p *tuiProc) fail(why string) {
	fmt.Fprintf(p.errs, "%s\n", why)
	p.emit(map[string]any{"type": "result", "subtype": "error_during_execution", "is_error": true, "result": why})
}

// ---- typing a message ----

// take types each user message the bridge sends, in order.
func (p *tuiProc) take() {
	sc := bufio.NewScanner(p.inR)
	sc.Buffer(make([]byte, 64<<10), 256<<20)
	for sc.Scan() {
		var m struct {
			Type    string `json:"type"`
			Message struct {
				Content []claudetui.UserBlock `json:"content"`
			} `json:"message"`
		}
		if json.Unmarshal(sc.Bytes(), &m) != nil || m.Type != "user" {
			continue
		}
		pieces, err := p.Pieces(m.Message.Content)
		if err == nil {
			err = p.Send(pieces)
		}
		p.DropImages()
		if q := claudetui.AsQuestion(err); q != nil {
			// the person's: the process is kept as it is, for the bridge
			// to hold (stream); what else is sent goes nowhere
			p.asked.Store(q)
			p.fail(err.Error())
			p.inR.Close()
			return
		}
		if err != nil {
			p.fail(err.Error())
			p.T.Stop()
			return
		}
	}
}

// ---- reading the answers ----

// findAll is how often tail looks for the transcript in every project
// folder, not only where the last run's was (claudetui.FindTranscript).
const findAll = time.Second

// tail reads the session's transcript as Claude Code writes it, and the
// tap meanwhile, and tells the bridge what they say, until Claude Code
// ends.
func (p *tuiProc) tail() {
	var f *os.File
	defer func() {
		if f != nil {
			f.Close()
		}
	}()
	var rd *bufio.Reader
	var part []byte
	failed := false
	var looked time.Time
	for {
		if f == nil {
			all := time.Since(looked) >= findAll
			if all {
				looked = time.Now()
			}
			if path := claudetui.FindTranscript(p.projects, p.sid, all); path != "" {
				if f, _ = os.Open(path); f != nil {
					if p.skip > 0 {
						// a resumed session: what the earlier run wrote was told
						_, _ = f.Seek(p.skip, io.SeekStart)
					}
					rd = bufio.NewReaderSize(f, 1<<20)
				}
			}
		}
		for rd != nil {
			line, err := rd.ReadBytes('\n')
			part = append(part, line...)
			if err != nil {
				break
			}
			failed = p.row(part, failed)
			part = nil
		}
		p.wholeQuiet()
		for more := true; more; {
			select {
			case c := <-p.calls:
				p.held = append(p.held, c)
			default:
				more = false
			}
		}
		p.tellCalls()
		p.tap.read()
		wait := 50 * time.Millisecond
		if p.tap.going(false) || p.whole != nil {
			wait = tapPoll
		}
		select {
		case <-p.T.Exited():
			// what it wrote last
			for rd != nil {
				line, err := rd.ReadBytes('\n')
				part = append(part, line...)
				if err != nil {
					break
				}
				failed = p.row(part, failed)
				part = nil
			}
			p.endWhole()
			p.tap.settle()
			return
		case <-time.After(wait):
		}
	}
}

// row tells what a transcript row says (magpie's translator): a message
// typed in reached it; an API error (a <synthetic> message) is the turn's
// error result, with its allowance; turn_duration ends the turn.
func (p *tuiProc) row(b []byte, failed bool) bool {
	var r struct {
		Type        string          `json:"type"`
		Subtype     string          `json:"subtype"`
		IsSidechain bool            `json:"isSidechain"`
		IsMeta      bool            `json:"isMeta"`
		IsAPIError  bool            `json:"isApiErrorMessage"`
		Message     json.RawMessage `json:"message"`
		// what Claude Code's own tool gave, beside its result
		ToolUseResult json.RawMessage `json:"toolUseResult"`
		APIParams     struct {
			RateLimitInfo json.RawMessage `json:"rate_limit_info"`
		} `json:"apiErrorParams"`
	}
	if json.Unmarshal(b, &r) != nil || r.IsSidechain {
		return failed
	}
	switch r.Type {
	case "user", "system":
		// a message told whole has all its rows by now
		p.endWhole()
	}
	switch r.Type {
	case "user":
		if !r.IsMeta && claudetui.IsPrompt(r.Message) {
			p.Sent.Add()
			return false
		}
		// a result of Claude Code's own call (its WebSearch), as -p tells
		// it (magpie's translator); the bridge tells only its own calls'
		if len(r.ToolUseResult) > 0 && string(r.ToolUseResult) != "null" {
			p.emit(map[string]any{"type": "user", "message": r.Message, "tool_use_result": r.ToolUseResult})
		}
	case "assistant":
		var m struct {
			ID      string `json:"id"`
			Model   string `json:"model"`
			Content []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"content"`
		}
		_ = json.Unmarshal(r.Message, &m)
		if m.Model != "<synthetic>" {
			if m.ID != "" && !p.tap.before(m.ID) {
				// no stream came for it: told whole
				p.wholeRow(r.Message)
			}
			return failed
		}
		p.endWhole()
		if !r.IsAPIError {
			return failed
		}
		var text strings.Builder
		for _, c := range m.Content {
			if c.Type == "text" {
				text.WriteString(c.Text)
			}
		}
		p.tap.settle()
		if len(r.APIParams.RateLimitInfo) > 0 && string(r.APIParams.RateLimitInfo) != "null" {
			p.emit(map[string]any{"type": "rate_limit_event", "rate_limit_info": r.APIParams.RateLimitInfo})
		}
		p.emit(map[string]any{"type": "result", "subtype": "error_during_execution", "is_error": true, "result": text.String()})
		return true
	case "system":
		if r.Subtype == "turn_duration" {
			p.tap.settle()
			if !failed {
				p.emit(map[string]any{"type": "result", "subtype": "success", "is_error": false})
			}
			return false
		}
	}
	return failed
}
