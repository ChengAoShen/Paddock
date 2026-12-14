package claudebridge

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"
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

// how long Claude Code may take to show its prompt, a pasted message to
// show in it, and a sent one to reach its transcript
var (
	readyWait = 45 * time.Second
	pasteWait = 10 * time.Second
	sentWait  = 3 * time.Second
)

// process is a run's Claude Code: stream-json in (Write) and out (Stdout).
type process interface {
	io.WriteCloser
	Stdout() io.Reader
	Wait() error
	Kill()
}

type tuiProc struct {
	t        *term
	sid      string
	projects string
	// keep: the session is suspended (suspend.go), its files kept as the
	// run ends; skip: how much of its transcript an earlier run wrote
	keep atomic.Bool
	skip int64
	tap  *tap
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
	listed  <-chan struct{}
	errs    io.Writer
	// the run's folder, where a message's images are written to be pasted
	// as their paths, how many were, and those of the message being sent
	images  string
	nimages int
	pasted  []string

	inR  *io.PipeReader
	inW  *io.PipeWriter
	outR *io.PipeReader
	outW *io.PipeWriter

	outMu  sync.Mutex
	rowsMu sync.Mutex
	rows   int
	rowsCh chan struct{}
	done   chan struct{}
}

func (p *tuiProc) Write(b []byte) (int, error) { return p.inW.Write(b) }
func (p *tuiProc) Close() error                { return p.inW.Close() }
func (p *tuiProc) Stdout() io.Reader           { return p.outR }
func (p *tuiProc) Wait() error                 { <-p.done; return p.t.Exit() }
func (p *tuiProc) Kill()                       { go p.t.stop() }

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
func resumeArgs(args []string, sid string) []string {
	out := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		if args[i] == "--session-id" && i+1 < len(args) {
			i++
			continue
		}
		out = append(out, args[i])
	}
	return append(out, "--resume", sid)
}

// tuiEnv is env for a Claude Code in a terminal: without what a Claude
// Code above marks its children with (a child session keeps no
// transcript), in a terminal it can draw in, with extra (the tap's).
func tuiEnv(env, extra []string) []string {
	out := make([]string, 0, len(env)+len(extra)+1)
	for _, e := range env {
		k, _, _ := strings.Cut(e, "=")
		switch {
		case k == "TERM", k == "COLUMNS", k == "LINES", k == "BUN_OPTIONS", k == tapEnv, k == guardEnv:
			continue
		}
		out = append(out, e)
	}
	return append(append(out, extra...), "TERM=xterm-256color")
}

func newSessionID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}

// configHome is the folder Claude Code keeps its state in for dir.
func configHome(dir string) string {
	if dir != "" {
		return dir
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".claude")
}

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
// fails to start, for the caller to drop.
func startTUI(ctx context.Context, bin string, pargs, env []string, configDir, images string, listed <-chan struct{}, errs io.Writer, resume string) (*tuiProc, error) {
	dir, err := workDir()
	if err != nil {
		return nil, err
	}
	tp, tenv := newTap()
	if tp == nil {
		return nil, errors.New("the tap that streams Claude Code's replies could not be written")
	}
	p := &tuiProc{sid: newSessionID(), projects: filepath.Join(configHome(configDir), "projects"), tap: tp, listed: listed,
		errs: errs, images: images, rowsCh: make(chan struct{}, 1), done: make(chan struct{}), calls: make(chan heldCall, 64),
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
	t, err := startTerm(bin, args, tuiEnv(env, tenv), dir)
	if err != nil {
		tp.drop()
		return nil, fmt.Errorf("Claude Code's interactive mode could not start: %w", err)
	}
	p.t = t
	if err := p.ready(ctx); err != nil {
		t.stop()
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

// ---- getting to the prompt ----

var (
	trustNo   = regexp.MustCompile(`❯\s*(?:\d\.\s*)?No,\s*exit`)
	trustYes  = regexp.MustCompile(`❯\s*(?:\d\.\s*)?Yes,\s*I trust`)
	noRow     = regexp.MustCompile(`No,\s*exit`)
	trustRow  = regexp.MustCompile(`Yes,\s*I trust`)
	signIn    = regexp.MustCompile(`Select login method|Log in with your Claude account|claude\.ai/oauth/authorize`)
	firstRun  = regexp.MustCompile(`Security notes:.*Press Enter to continue`)
	termSetup = regexp.MustCompile(`terminal setup\?.*Esc to skip`)
	promptRow = regexp.MustCompile(`^\s*─{20,}\s*$`)
)

const (
	trustAsk  = "trust this folder"
	chromeAsk = "keep browser tools off"
	themeAsk  = "Choose the text style"
	// the most a dialog draws under its option rows, and under its heading
	dialogFoot  = 160
	dialogBody  = 1500
	trustSettle = 300 * time.Millisecond
)

// tailAfter is how many characters of words follow byte offset end.
func tailAfter(words string, end int) int { return utf8.RuneCountInString(words[end:]) }

// optionDialog is whether words end on a question whose option rows have
// only its footer under them and its words ask near (magpie's
// tuidrive.Dialog.Options): the same words further up are history.
func optionDialog(words, ask string, rows ...*regexp.Regexp) bool {
	start, end := len(words), -1
	for _, re := range rows {
		m := re.FindAllStringIndex(words, -1)
		if len(m) == 0 {
			return false
		}
		start, end = min(start, m[len(m)-1][0]), max(end, m[len(m)-1][1])
	}
	if tailAfter(words, end) > dialogFoot {
		return false
	}
	h := strings.LastIndex(words, ask)
	return h >= 0 && (h >= start || tailAfter(words[:start], h) <= dialogBody)
}

func headingDialog(words, ask string) bool {
	h := strings.LastIndex(words, ask)
	return h >= 0 && tailAfter(words, h+len(ask)) <= dialogBody
}

func lastMatchNear(re *regexp.Regexp, words string, n int) bool {
	m := re.FindAllStringIndex(words, -1)
	return len(m) > 0 && tailAfter(words, m[len(m)-1][1]) <= n
}

func lastAt(re *regexp.Regexp, p string) int {
	m := re.FindAllStringIndex(p, -1)
	if len(m) == 0 {
		return -1
	}
	return m[len(m)-1][0]
}

// prompt is the prompt as the screen shows it: the rows between the
// screen's last two rules, words one space apart.
func (p *tuiProc) prompt() string {
	rows := strings.Split(p.t.Now(), "\n")
	end := -1
	for i := len(rows) - 1; i >= 0; i-- {
		if !promptRow.MatchString(rows[i]) {
			continue
		}
		if end < 0 {
			end = i
			continue
		}
		return strings.Join(strings.Fields(strings.Join(rows[i+1:end], " ")), " ")
	}
	return ""
}

func (p *tuiProc) toolsListed() bool {
	if p.listed == nil {
		return true
	}
	select {
	case <-p.listed:
		return true
	default:
		return false
	}
}

// ready waits for Claude Code's prompt and for it to have listed the
// run's tools (magpie's ready): a message sent before is answered without
// them. The trust question is about Paddock's own work folder and is
// answered yes; the first-run screens are gone through as a person would.
func (p *tuiProc) ready(ctx context.Context) error {
	deadline := time.After(readyWait)
	var yesAt, downAt time.Time
	shownAt := map[string]time.Time{}
	pressed := map[string]int{}
	answered := 0
	prompted := false
	onboard := func(screen, key string) error {
		if shownAt[screen].IsZero() {
			shownAt[screen] = time.Now()
		}
		if time.Since(shownAt[screen]) < trustSettle {
			return nil
		}
		if pressed[screen] >= 3 {
			return fmt.Errorf("Claude Code's interactive mode stays on its first-run screens; run Claude Code once in a terminal and go through them: %s", p.t.LastScreen())
		}
		pressed[screen]++
		delete(shownAt, screen)
		p.t.ClearScreen()
		return p.t.keys(key)
	}
	for {
		seen := p.t.Seen()
		words := strings.Join(strings.Fields(seen), " ")
		atPrompt := strings.HasPrefix(p.prompt(), "❯")
		switch {
		case atPrompt:
		case signIn.MatchString(seen) && lastMatchNear(signIn, words, dialogBody):
			return fmt.Errorf("Claude Code's interactive mode asks to sign in: %s", p.t.LastScreen())
		case lastMatchNear(firstRun, words, dialogFoot):
			if err := onboard("notes", "\r"); err != nil {
				return err
			}
		case lastMatchNear(termSetup, words, dialogFoot):
			if err := onboard("terminal", "\x1b"); err != nil {
				return err
			}
		case optionDialog(words, trustAsk, noRow, trustRow) && answered < 3:
			// the choice is the last drawn after ❯, "No, exit" at first: Enter
			// goes only to a Yes drawn trustSettle ago and not drawn over
			no, yes := lastAt(trustNo, seen), lastAt(trustYes, seen)
			switch {
			case yes > no:
				if yesAt.IsZero() {
					yesAt = time.Now()
				}
				if time.Since(yesAt) >= trustSettle {
					answered++
					yesAt = time.Time{}
					p.t.ClearScreen()
					_ = p.t.keys("\r")
				}
			case no >= 0:
				yesAt = time.Time{}
				if time.Since(downAt) >= time.Second {
					downAt = time.Now()
					_ = p.t.keys("\x1b[B")
				}
			}
		case headingDialog(words, chromeAsk):
			if err := onboard("chrome", "\x1b"); err != nil {
				return err
			}
		case headingDialog(words, themeAsk):
			if err := onboard("theme", "\r"); err != nil {
				return err
			}
		case strings.Contains(seen, "❯ ") && !strings.Contains(words, "No, exit"):
			atPrompt = true
		}
		if atPrompt {
			if p.toolsListed() {
				// a moment for its input to be listened to
				time.Sleep(300 * time.Millisecond)
				return nil
			}
			prompted = true
		}
		select {
		case <-p.t.Changed():
		case <-time.After(200 * time.Millisecond):
		case <-p.t.Exited():
			return fmt.Errorf("Claude Code's interactive mode ended as it started (%v): %s", p.t.Exit(), p.t.LastScreen())
		case <-ctx.Done():
			return ctx.Err()
		case <-deadline:
			if prompted {
				return fmt.Errorf("Claude Code showed its prompt but hadn't listed Paddock's tools in %s", readyWait)
			}
			return fmt.Errorf("Claude Code showed no prompt in %s: %s", readyWait, p.t.LastScreen())
		}
	}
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
				Content []userBlock `json:"content"`
			} `json:"message"`
		}
		if json.Unmarshal(sc.Bytes(), &m) != nil || m.Type != "user" {
			continue
		}
		pieces, err := p.pieces(m.Message.Content)
		if err == nil {
			err = p.send(pieces)
		}
		p.dropImages()
		if err != nil {
			p.fail(err.Error())
			p.t.stop()
			return
		}
	}
}

// piece is a part of a user message as it is pasted: words, or the path
// of an image file, which Claude Code's prompt takes as that image
// ("[Image #1]") when it is pasted alone (magpie's piece).
type piece struct{ text, image string }

// imageTypes are the images Claude Code's prompt takes, by their file's
// extension (magpie's imageTypes).
var imageTypes = map[string]string{"image/png": ".png", "image/jpeg": ".jpg", "image/gif": ".gif", "image/webp": ".webp"}

// pieces is a user message as it is pasted (magpie's userPieces): its
// text blocks one after another, each image block written to a file of
// its own in the run's folder. A block of another kind can't be pasted:
// the bridge sends only text and images (pastable).
func (p *tuiProc) pieces(content []userBlock) ([]piece, error) {
	var out []piece
	var b strings.Builder
	for _, c := range content {
		switch c.Type {
		case "text":
			if c.Text == "" {
				continue
			}
			if b.Len() > 0 || len(out) > 0 {
				b.WriteString("\n\n")
			}
			b.WriteString(c.Text)
		case "image":
			path, err := p.writeImage(c.Source.Type, c.Source.MediaType, c.Source.Data)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", imageNotTaken, err)
			}
			if b.Len() > 0 {
				b.WriteString("\n\n")
				out = append(out, piece{text: b.String()})
				b.Reset()
			}
			out = append(out, piece{image: path})
		default:
			return nil, fmt.Errorf("a %s block can't be typed into Claude Code's interactive mode", c.Type)
		}
	}
	if b.Len() > 0 || len(out) == 0 {
		out = append(out, piece{text: b.String()})
	}
	return out, nil
}

// userBlock is a block of a user message the bridge sends.
type userBlock struct {
	Type   string `json:"type"`
	Text   string `json:"text"`
	Source struct {
		Type      string `json:"type"`
		MediaType string `json:"media_type"`
		Data      string `json:"data"`
	} `json:"source"`
}

// writeImage writes an image block's bytes to a file of its own in the
// run's folder, named for its type, and returns its path.
func (p *tuiProc) writeImage(source, mediaType, data string) (string, error) {
	if source != "base64" {
		return "", fmt.Errorf("an image by %s", source)
	}
	b, err := base64.StdEncoding.DecodeString(data)
	if err != nil {
		return "", fmt.Errorf("an image's data: %w", err)
	}
	ext, ok := imageTypes[mediaType]
	if !ok {
		return "", fmt.Errorf("a %s image", mediaType)
	}
	if p.images == "" {
		return "", errors.New("the run has no folder for images")
	}
	p.nimages++
	path := filepath.Join(p.images, fmt.Sprintf("image-%d%s", p.nimages, ext))
	p.pasted = append(p.pasted, path)
	return path, os.WriteFile(path, b, 0o600)
}

// dropImages removes the images pasted: once their message is in the
// transcript Claude Code has them.
func (p *tuiProc) dropImages() {
	for _, f := range p.pasted {
		_ = os.Remove(f)
	}
	p.pasted = nil
}

// send pastes a message's pieces into the prompt, each once the prompt
// shows the one before (an image as "[Image #n]"), and presses Enter,
// again while the message hasn't reached the transcript: an Enter that
// lands while the paste is still being taken in is part of it (magpie's
// send).
func (p *tuiProc) send(pieces []piece) error {
	p.rowsMu.Lock()
	before := p.rows
	p.rowsMu.Unlock()
	marker, size := 0, 0
	for _, pc := range pieces {
		size += len(pc.text)
		var err error
		if pc.image != "" {
			if marker, err = p.pasteImage(pc.image, marker); err != nil {
				return err
			}
			continue
		}
		text := pasteable(pc.text)
		if len(pieces) == 1 && strings.TrimSpace(text) == "" {
			text = "."
		}
		if marker, err = p.typeText(text, marker); err != nil {
			return err
		}
	}
	time.Sleep(150 * time.Millisecond)
	for try := 0; try < sentTries(size); try++ {
		if err := p.t.keys("\r"); err != nil {
			return err
		}
		by := time.After(sentWait)
	wait:
		for {
			p.rowsMu.Lock()
			sent := p.rows > before
			p.rowsMu.Unlock()
			if sent {
				return nil
			}
			select {
			case <-p.rowsCh:
			case <-by:
				break wait
			case <-p.t.Exited():
				return fmt.Errorf("Claude Code ended (%v): %s", p.t.Exit(), p.t.LastScreen())
			}
		}
	}
	return fmt.Errorf("%s: %s", messageNotTaken, p.t.LastScreen())
}

// sentTries is how many Enters send presses, sentWait apart, before a
// message of n bytes is taken as not sent (magpie's sentTries): 15 (45s)
// and one more for every 24KB. A long paste is taken in slowly, and an
// Enter that lands meanwhile is part of it: four Enters, 12s whatever the
// size, ran out on a 256KB whole-conversation paste (magpie #6126).
func sentTries(n int) int { return 15 + n/(24<<10) }

// pasteable is text a paste can carry (magpie's pasteable and pasteClean):
// no control characters or bidi marks, lines ended by \n, and not opening
// with what the prompt takes as a command (/), a shell line (!), a memory
// (#) or a background task (&).
func pasteable(text string) string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.Map(func(r rune) rune {
		switch {
		case r == '\r', r == 0x2028, r == 0x2029:
			return '\n'
		case r == '\n', r == '\t':
			return r
		case r < 0x20, 0x7f <= r && r <= 0x9f, r == 0x061c, r == 0x200e, r == 0x200f,
			0x202a <= r && r <= 0x202e, 0x2066 <= r && r <= 0x2069:
			return -1
		}
		return r
	}, text)
	if t := strings.TrimLeft(text, " \t\n"); t != "" && strings.ContainsRune("/!#&", rune(t[0])) {
		text = "\n" + t
	}
	return text
}

// A paste Claude Code takes as typed words: at most partUnits UTF-16 units
// (a tab four) and partBreaks line breaks, partBytes with its marks. A
// longer paste is held as "[Pasted text #n]" and sent to the model as
// pasted material, not the user's words (magpie's parts, FremontDango).
const (
	partUnits  = 780
	partBreaks = 2
	partBytes  = 1000
)

// typedHead and typedTail bound how much of a message is typed at its
// start and end; past them the middle goes as one paste, as typing costs
// the square of the size (magpie's typedSplit).
var (
	typedHead      = 64 << 10
	typedTail      = 192 << 10
	typedHeadParts = 500
	typedTailParts = 1500
)

var imageEnd = regexp.MustCompile(`(?i)\.(?:png|jpe?g|gif|webp)["']?(?:[ \t\n]|$)`)

// parts is text cut into pastes Claude Code takes as typed: cut after a
// line break, else a space, else between characters, never leaving a line
// that ends naming an image file (Claude Code tries such a line as one).
func parts(text string) []string {
	cuts := map[int]bool{}
	for _, m := range imageEnd.FindAllStringIndex(text, -1) {
		cuts[m[0]+1] = true
	}
	var out []string
	for start := 0; start < len(text); {
		units, size, breaks := 0, 0, 0
		line, space := -1, -1
		end := len(text)
		for i := start; i < len(text); {
			if i > start && cuts[i] {
				end = i
				break
			}
			r, n := utf8.DecodeRuneInString(text[i:])
			u := 1
			if r >= 0x10000 {
				u = 2
			}
			if r == '\t' {
				u = 4
			}
			if r == '\n' && breaks == partBreaks {
				end = i
				break
			}
			if units+u > partUnits || size+n > partBytes {
				switch {
				case line > start:
					end = line
				case space > start:
					end = space
				default:
					end = charEnd(text, start, i)
				}
				break
			}
			units, size = units+u, size+n
			i += n
			switch r {
			case '\n':
				breaks++
				line = i
			case ' ', '\t':
				space = i
			}
		}
		out = append(out, text[start:end])
		start = end
	}
	return out
}

// charEnd steps a cut back past marks that join what follows to what
// comes before, so a character drawn as one isn't cut in two.
func charEnd(text string, start, i int) int {
	for end := i; end > start; {
		r, _ := utf8.DecodeRuneInString(text[end:])
		pr, n := utf8.DecodeLastRuneInString(text[:end])
		if !unicode.In(r, unicode.Mn, unicode.Me, unicode.Cf) && !unicode.In(pr, unicode.Cf) {
			return end
		}
		end -= n
	}
	return i
}

func typedSplit(ps []string) (head []string, middle string, tail []string) {
	h, n := 0, 0
	for h < len(ps) && h < typedHeadParts && n+len(ps[h]) <= typedHead {
		n += len(ps[h])
		h++
	}
	t, n := len(ps), 0
	for t > h && len(ps)-t < typedTailParts && n+len(ps[t-1]) <= typedTail {
		t--
		n += len(ps[t])
	}
	if t == h {
		return ps, "", nil
	}
	return ps[:h], strings.Join(ps[h:t], ""), ps[t:]
}

// typeText types text as parts, each a bracketed paste, a huge middle as
// one paste, and waits for the prompt to show the end of each. after is
// the number of the last "[Pasted text #n]" or "[Image #n]" the prompt
// shows (Claude Code numbers both alike); it returns the one it shows now.
func (p *tuiProc) typeText(text string, after int) (int, error) {
	head, middle, tail := typedSplit(parts(text))
	write := func(ps []string) error {
		for i, s := range ps {
			if i == len(ps)-1 {
				p.t.ClearScreen()
			}
			if err := p.t.keys("\x1b[200~" + s + "\x1b[201~"); err != nil {
				return err
			}
		}
		return nil
	}
	if err := write(head); err != nil {
		return after, err
	}
	if middle == "" {
		return p.shown(text, after, typedWait(len(text)))
	}
	p.t.ClearScreen()
	if err := p.t.keys("\x1b[200~" + middle + "\x1b[201~"); err != nil {
		return after, err
	}
	after, err := p.shown(middle, after, typedWait(len(strings.Join(head, "")))+time.Duration(len(middle)/(64<<10))*time.Second)
	if err != nil {
		return after, err
	}
	if err := write(tail); err != nil {
		return after, err
	}
	rest := strings.Join(tail, "")
	return p.shown(rest, after, typedWait(len(rest)))
}

// imageNotTaken begins the error a turn ends in when an image pasted into
// the prompt as its path wasn't taken as an image: the bridge runs the
// turn again as -p (Bridge.Serve), sent the image itself.
const imageNotTaken = "Claude Code did not take an image pasted as its path"

// messageNotTaken begins the error a turn ends in when Claude Code's
// prompt didn't send the message pasted into it: the bridge runs that turn
// again as -p, sent it whole (magpie's messageUntaken, Unpastable).
const messageNotTaken = "Claude Code did not take the message"

var imageShown = regexp.MustCompile(`\[Image #(\d+)\]`)

// pasteImage pastes an image file's path, bracketed, and waits for the
// prompt to show it taken as an image numbered past after (magpie's
// pasteImage): Claude Code reads a pasted path naming an image file as
// that image. It returns the number shown.
func (p *tuiProc) pasteImage(path string, after int) (int, error) {
	p.t.ClearScreen()
	if err := p.t.keys("\x1b[200~" + path + "\x1b[201~"); err != nil {
		return after, err
	}
	by := time.After(pasteWait)
	for {
		for _, m := range imageShown.FindAllStringSubmatch(p.t.Plain()+" "+p.prompt(), -1) {
			if n, _ := strconv.Atoi(m[1]); n > after {
				return n, nil
			}
		}
		select {
		case <-p.t.Changed():
		case <-time.After(100 * time.Millisecond):
		case <-by:
			return after, fmt.Errorf("%s: %s", imageNotTaken, p.t.LastScreen())
		case <-p.t.Exited():
			return after, fmt.Errorf("Claude Code ended (%v): %s", p.t.Exit(), p.t.LastScreen())
		}
	}
}

func typedWait(n int) time.Duration { return pasteWait + time.Duration(n/(16<<10))*time.Second }

var (
	textShown = regexp.MustCompile(`\[Pasted text #(\d+)`)
	textLast  = regexp.MustCompile(`\[Pasted text #(\d+) \+\d+ lines\]$`)
)

// shown waits, up to wait, for the prompt to show pasted text: its last
// words, or "[Pasted text #n" numbered past after. It goes on when it
// still doesn't, as magpie's does.
func (p *tuiProc) shown(text string, after int, wait time.Duration) (int, error) {
	tail := strings.TrimSpace(text)
	if i := strings.LastIndexByte(tail, '\n'); i >= 0 {
		tail = strings.TrimSpace(tail[i+1:])
	}
	if r := []rune(tail); len(r) > 16 {
		tail = string(r[len(r)-16:])
	}
	words := strings.Join(strings.Fields(tail), " ")
	by := time.After(wait)
	for {
		plain := p.t.Plain()
		for _, m := range textShown.FindAllStringSubmatch(plain, -1) {
			if n, _ := strconv.Atoi(m[1]); n > after {
				return n, nil
			}
		}
		if words == "" || strings.Contains(strings.Join(strings.Fields(plain), " "), words) {
			return after, nil
		}
		on := p.prompt()
		if m := textLast.FindStringSubmatch(on); m != nil {
			if n, _ := strconv.Atoi(m[1]); n > after {
				return n, nil
			}
		}
		if strings.HasSuffix(on, words) {
			return after, nil
		}
		select {
		case <-p.t.Changed():
		case <-time.After(100 * time.Millisecond):
		case <-by:
			return after, nil
		case <-p.t.Exited():
			return 0, fmt.Errorf("Claude Code ended (%v): %s", p.t.Exit(), p.t.LastScreen())
		}
	}
}

// ---- reading the answers ----

func (p *tuiProc) transcript() string {
	m, _ := filepath.Glob(filepath.Join(p.projects, "*", p.sid+".jsonl"))
	if len(m) == 0 {
		return ""
	}
	return m[0]
}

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
	for {
		if f == nil {
			if path := p.transcript(); path != "" {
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
		case <-p.t.Exited():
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
		if !r.IsMeta && isPrompt(r.Message) {
			p.rowsMu.Lock()
			p.rows++
			p.rowsMu.Unlock()
			select {
			case p.rowsCh <- struct{}{}:
			default:
			}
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

// isPrompt says whether a user row is a message typed in, not a tool's
// result.
func isPrompt(raw json.RawMessage) bool {
	var m struct {
		Content json.RawMessage `json:"content"`
	}
	if json.Unmarshal(raw, &m) != nil || len(m.Content) == 0 {
		return false
	}
	if m.Content[0] == '"' {
		return true
	}
	var blocks []struct {
		Type string `json:"type"`
	}
	if json.Unmarshal(m.Content, &blocks) != nil {
		return false
	}
	for _, b := range blocks {
		if b.Type == "tool_result" {
			return false
		}
	}
	return len(blocks) > 0
}
