package claudebridge

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"paddock/internal/claudetui"
)

// A question an account's Claude Code asks in place of its prompt (which
// organization, whether to move the history, whether auto mode becomes the
// default) is the person's: the bridge never answers it and never types
// into it. Its process is kept as it is, the question is listed
// (Questions) for the gateway to show, and the turn that met it fails at
// once with an error the agent does not retry (QuestionReply), its
// message beginning with claudetui.AskedMark. Holding the agent's request
// open for minutes would see it time out and send the turn again.
//
// While it waits, a new run on that account fails the same way: the
// question is the account's (its config), so another process would ask
// it again, and a -p run would go round it without the person deciding.
// Runs already going on in that account (a next turn in an idle run, tool
// results for a waiting one) go on.
//
// Answer presses the number of the option picked, once the screen is
// checked to show that question still (else nothing, ErrQuestionChanged);
// Dismiss ends the process with nothing pressed. Either way the process
// then ends, and the account's next run starts afresh: what was answered
// is in its config. A question the bridge can't read into numbered rows
// can only be dismissed. A process that ends, a bridge that closes (a Hub
// restart) and a question nobody answers in questionKeep drop it.

// Question is a question an account's Claude Code waits on.
type Question struct {
	ID string `json:"id"`
	// Account is the account's config folder ("" the default home).
	Account string `json:"account"`
	// Text is the question as its screen shows it; Message its words
	// without the options, Options its numbered rows (none when it has
	// none the bridge can read: it can only be dismissed).
	Text    string             `json:"text"`
	Message string             `json:"message"`
	Options []claudetui.Option `json:"options,omitempty"`
	At      time.Time          `json:"at"`
	// Told is when each Paddock session was last told of it (a turn of
	// it failed for it), by session.
	Told map[string]time.Time `json:"told,omitempty"`
}

// questionKeep is how long a question waits for the person before its
// process ends; the account's next run asks it again.
var questionKeep = time.Hour

// ErrNoQuestion is an answer to a question no longer waiting.
var ErrNoQuestion = errors.New("no such question: Claude Code no longer waits on it")

// asked is a question and the process kept for it.
type asked struct {
	q     Question
	d     *claudetui.Driver
	timer *time.Timer
	once  sync.Once
	done  func() // what is left of its run, once the process ended
}

// questionErr is a run that couldn't start for a question.
type questionErr struct{ q Question }

func (e *questionErr) Error() string { return questionMessage(e.q) }

func questionMessage(q Question) string {
	head := q.Message
	if head == "" {
		head = q.Text
	}
	head = firstLine(head)
	return fmt.Sprintf("%s %s: Claude Code (account %s) is asking something and waits for your answer in Paddock: %s",
		claudetui.AskedMark, q.ID, accountName(q.Account), head)
}

// IsQuestion reports whether an error answer (its body) is the bridge's
// "Claude Code is asking something".
func IsQuestion(body []byte) bool { return bytes.Contains(body, []byte(claudetui.AskedMark)) }

// QuestionHeader names the question on the bridge's error answer.
const QuestionHeader = "X-Paddock-Claude-Question"

// questionReply is the answer to a turn that met q: 400, which Claude
// Code and Anthropic's clients do not retry, and X-Should-Retry false.
func questionReply(q Question) *Reply {
	h := http.Header{}
	h.Set("Content-Type", "application/json")
	h.Set("X-Should-Retry", "false")
	h.Set(QuestionHeader, q.ID)
	body := mustJSON(map[string]any{"type": "error", "error": map[string]string{"type": "invalid_request_error", "message": questionMessage(q)}})
	return &Reply{Status: http.StatusBadRequest, Header: h, Body: io.NopCloser(bytes.NewReader(body))}
}

// replyFor is the answer to a turn whose run couldn't start for err.
func replyFor(err error) *Reply {
	var qe *questionErr
	if errors.As(err, &qe) {
		return questionReply(qe.q)
	}
	return errorReply(statusOf(err.Error(), 502), err.Error(), time.Time{})
}

// hold keeps d's process for the question it shows (text) on account
// configDir, told to session; done runs once the process has ended. A
// question the account already waits on (a second process asking it) is
// that one: this process ends.
func (b *Bridge) hold(configDir, session string, d *claudetui.Driver, text string, done func()) Question {
	msg, opts := claudetui.ParseQuestion(text)
	a := &asked{q: Question{ID: "q" + randomToken()[:12], Account: configDir, Text: text, Message: msg, Options: opts,
		At: time.Now(), Told: map[string]time.Time{}}, d: d, done: done}
	b.mu.Lock()
	if old := b.asking[configDir]; old != nil {
		if session != "" {
			old.q.Told[session] = time.Now()
		}
		q := old.q.copy()
		b.mu.Unlock()
		d.T.Stop()
		go func() { <-d.T.Exited(); done() }()
		return q
	}
	if session != "" {
		a.q.Told[session] = time.Now()
	}
	b.asking[configDir] = a
	q := a.q.copy()
	b.mu.Unlock()
	a.timer = time.AfterFunc(questionKeep, func() { b.letQuestionGo(a, "nobody answered it") })
	b.opt.Log.Warn("claude bridge: Claude Code asks a question; the person answers it", "account", accountName(configDir),
		"question", q.ID, "options", len(opts), "text", firstLine(msg))
	go func() {
		<-d.T.Exited()
		b.mu.Lock()
		if b.asking[configDir] == a {
			delete(b.asking, configDir)
		}
		b.mu.Unlock()
		a.timer.Stop()
		a.once.Do(a.done)
	}()
	return q
}

func (q Question) copy() Question {
	q.Options = slices.Clone(q.Options)
	told := make(map[string]time.Time, len(q.Told))
	for k, v := range q.Told {
		told[k] = v
	}
	q.Told = told
	return q
}

// askingFor is the question the account waits on, told to session now.
func (b *Bridge) askingFor(configDir, session string) (Question, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	a := b.asking[configDir]
	if a == nil {
		return Question{}, false
	}
	if session != "" {
		a.q.Told[session] = time.Now()
	}
	return a.q.copy(), true
}

// Questions are the questions the accounts' Claude Code waits on.
func (b *Bridge) Questions() []Question {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := []Question{}
	for _, a := range b.asking {
		out = append(out, a.q.copy())
	}
	slices.SortFunc(out, func(x, y Question) int { return x.At.Compare(y.At) })
	return out
}

// take finds question id and takes it off the list: no one else answers
// it meanwhile.
func (b *Bridge) take(id string) *asked {
	b.mu.Lock()
	defer b.mu.Unlock()
	for dir, a := range b.asking {
		if a.q.ID == id {
			delete(b.asking, dir)
			return a
		}
	}
	return nil
}

// Answer presses option n of question id, the screen checked first to
// show that question still: else nothing is pressed (claudetui's
// ErrQuestionChanged). The process then ends; the account's next run
// starts afresh.
func (b *Bridge) Answer(id string, n int) error {
	// the option is checked while the question stays listed: a wrong
	// number leaves it for the person, never off the list for a moment
	b.mu.Lock()
	var options int
	found := false
	for _, a := range b.asking {
		if a.q.ID == id {
			options, found = len(a.q.Options), true
		}
	}
	b.mu.Unlock()
	if !found {
		return ErrNoQuestion
	}
	if n < 1 || n > options {
		return fmt.Errorf("the question has no option %d", n)
	}
	a := b.take(id)
	if a == nil {
		return ErrNoQuestion
	}
	err := a.d.Answer(n, a.q.Text)
	if err == nil {
		a.d.Settled(claudetui.ReadyWait)
	}
	b.opt.Log.Info("claude bridge: the person answered Claude Code's question", "account", accountName(a.q.Account), "question", id,
		"option", n, "err", err)
	b.endQuestion(a)
	return err
}

// Dismiss ends question id's process, nothing pressed.
func (b *Bridge) Dismiss(id string) error {
	a := b.take(id)
	if a == nil {
		return ErrNoQuestion
	}
	b.opt.Log.Info("claude bridge: the person dismissed Claude Code's question", "account", accountName(a.q.Account), "question", id)
	b.endQuestion(a)
	return nil
}

// letQuestionGo ends a question nobody answered, nothing pressed.
func (b *Bridge) letQuestionGo(a *asked, why string) {
	b.mu.Lock()
	if b.asking[a.q.Account] == a {
		delete(b.asking, a.q.Account)
	}
	b.mu.Unlock()
	b.opt.Log.Info("claude bridge: Claude Code's question goes unanswered; its process ends", "account", accountName(a.q.Account),
		"question", a.q.ID, "why", why)
	b.endQuestion(a)
}

// endQuestion ends a question's process and waits, a while, for it to be
// gone.
func (b *Bridge) endQuestion(a *asked) {
	if a.timer != nil {
		a.timer.Stop()
	}
	a.d.T.Stop()
	select {
	case <-a.d.T.Exited():
	case <-time.After(3 * time.Second):
	}
}

// dropQuestions ends every question's process (the bridge closes).
func (b *Bridge) dropQuestions() {
	b.mu.Lock()
	all := make([]*asked, 0, len(b.asking))
	for dir, a := range b.asking {
		all = append(all, a)
		delete(b.asking, dir)
	}
	b.mu.Unlock()
	for _, a := range all {
		b.endQuestion(a)
	}
}

// RetryInteractive is the person asking session's next turn to try the
// interactive mode again after a turn of it ran -p (PrintedFor): the
// backoff of the accounts it ran -p on is forgotten, and the -p runs and
// sessions kept for the conversation end, so its next turn starts an
// interactive run (told the conversation so far in one message: its
// prompt cache is written again once). It says whether there was such a
// turn.
func (b *Bridge) RetryInteractive(session string) bool {
	b.mu.Lock()
	p, ok := b.printed[session]
	delete(b.printed, session)
	var ended []*run
	for r := range b.runs {
		r.mu.Lock()
		if r.session == session && !r.tui && (r.state == stIdle || r.state == stWaiting) {
			r.state = stDead
			r.stopTimer()
			ended = append(ended, r)
		}
		r.mu.Unlock()
	}
	b.mu.Unlock()
	if !ok {
		return false
	}
	b.tui.Worked(p.Account)
	for _, r := range ended {
		r.proc.Kill()
	}
	b.opt.Log.Info("claude bridge: the person asks the interactive mode again", "session", session, "account", accountName(p.Account),
		"runs ended", len(ended))
	return true
}

// Printed is a turn of a session that ran -p where the interactive mode
// was to run, and why.
type Printed struct {
	Account string    `json:"account"`
	Why     string    `json:"why"`
	At      time.Time `json:"at"`
}

// PrintedFor is the latest turn of session that ran -p where the
// interactive mode was to run.
func (b *Bridge) PrintedFor(session string) (Printed, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	p, ok := b.printed[session]
	return p, ok
}

// notePrinted keeps that the turn r served for t ran -p where the
// interactive mode was to run.
func (b *Bridge) notePrinted(session string, r *run, rep *Reply) {
	if session == "" || r == nil || rep == nil || rep.Status != http.StatusOK || r.tui || !b.interactive() {
		return
	}
	why := r.printWhy
	if why == "" || why == whyPrintChosen {
		return
	}
	b.mu.Lock()
	if len(b.printed) > 512 {
		for k, v := range b.printed {
			if time.Since(v.At) > time.Hour {
				delete(b.printed, k)
			}
		}
	}
	b.printed[session] = Printed{Account: r.dir, Why: printWhyWords(why), At: time.Now()}
	b.mu.Unlock()
}

// printWhyWords is why a turn ran -p, as the conversation says it.
func printWhyWords(why string) string {
	switch {
	case why == whyImages:
		return "Claude Code's prompt didn't take the image"
	case why == whyUntaken:
		return "Claude Code's prompt didn't take the message"
	case why == whyStalled:
		return "the interactive mode stalled waiting on a tool call"
	case strings.HasPrefix(why, "the interactive mode didn't start"):
		return "Save mode didn't start"
	case why == whyImageKind:
		return "the image can't be pasted into Claude Code's prompt"
	}
	return why
}
