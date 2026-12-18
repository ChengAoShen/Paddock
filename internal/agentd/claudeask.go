package agentd

// Claude Code behind the pool (the gateway's Claude bridge) and the person.
//
//   - A question the bridge's Claude Code asks in place of its prompt
//     (which organization, whether to move the history, …) ends the
//     agent's turn: the gateway answers it with an error the agent does
//     not retry. When a turn ends, a session through the gateway asks the
//     gateway whether a question was told to it during the turn
//     (GET /paddock/claude/questions?session=…). If so the conversation
//     says Claude Code is asking something, and the question is queued as
//     a question card (Needs you, the phone): its numbered options, and
//     Skip, which dismisses it. Nobody but the person answers it: no
//     rule, mode, grant or Bot. The answer goes to the gateway, which
//     presses that option's number (POST /paddock/claude/questions/{id}),
//     and the turn goes on once by itself: a short "continue" (the turn
//     is not sent again). A question gone meanwhile (the Hub restarted,
//     its process ended) or changed on screen (nothing was pressed) goes
//     on the same way, and is asked again if it is still there. A
//     dismissed one does not go on.
//   - A turn the bridge served with -p where the interactive mode was to
//     run (GET /paddock/claude/sessions/{id}/printed) is said in the
//     conversation, with why, and Retry (RetryInteractive): the bridge
//     forgets that account's backoff and ends the session's -p runs, and
//     the turn's prompt is sent again.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"paddock/internal/acp"
	"paddock/internal/netproxy"
)

// SourceClaudeCode is the Source of a question the pool's Claude Code
// asks (Question.Source): the person's alone to answer.
const SourceClaudeCode = "claude_code"

// ErrorKindClaudeQuestion is a turn_end's error_kind when the turn ended
// for a question the pool's Claude Code asks; its "question" names it.
const ErrorKindClaudeQuestion = "claude_question"

// Notes of the conversation (EventNotice's "note").
const (
	NoteClaudeAsks = "claude_question" // Claude Code is asking something
	NoteCompat     = "compat"          // this turn ran in Compatible mode
)

// ClaudeAnswered is what Paddock sends the agent once the person answered
// Claude Code's question: the turn goes on where it stopped.
const ClaudeAnswered = "Claude Code's question was answered. Continue where you left off."

// claudeAskedWords is the conversation's line for it.
const claudeAskedWords = "Claude Code is asking something: answer it to go on"

// gatewayClaudeQuestion is a question as the gateway lists it.
type gatewayClaudeQuestion struct {
	ID           string `json:"id"`
	AccountLabel string `json:"account_label"`
	Text         string `json:"text"`
	Message      string `json:"message"`
	Options      []struct {
		N     int    `json:"n"`
		Label string `json:"label"`
	} `json:"options"`
	ToldAt time.Time `json:"told_at"`
}

// claudeAskedAfter is the question the pool's Claude Code asked the
// session during the turn that started at start, nil for none.
func (s *Session) claudeAskedAfter(start time.Time) *gatewayClaudeQuestion {
	meta := s.Meta()
	if !meta.Gateway || s.m.opts.Gateway == "" {
		return nil
	}
	var r struct {
		Questions []gatewayClaudeQuestion `json:"questions"`
	}
	if !gatewayCall(context.Background(), "GET", s.m.opts.Gateway, "/paddock/claude/questions?session="+url.QueryEscape(meta.ID), &r) {
		return nil
	}
	var q *gatewayClaudeQuestion
	for i := range r.Questions {
		x := &r.Questions[i]
		if !x.ToldAt.Before(start.Add(-time.Second)) && (q == nil || x.ToldAt.After(q.ToldAt)) {
			q = x
		}
	}
	return q
}

// claudeCardID is the card of question id in a session.
func claudeCardID(id string) string { return "claude-question-" + id }

// claudeAsks queues q for the person, once per question and session, and
// waits for the answer in the background.
func (s *Session) claudeAsks(q gatewayClaudeQuestion) {
	meta := s.Meta()
	card := claudeCardID(q.ID)
	for _, a := range s.m.approvalSvc.Approvals() {
		if a.Session == meta.ID && a.ToolCall.ToolCallID == card {
			return // asked already
		}
	}
	msg := q.Message
	if msg == "" {
		msg = q.Text
	}
	var opts []acp.PermissionOption
	for _, o := range q.Options {
		opts = append(opts, acp.PermissionOption{OptionID: strconv.Itoa(o.N), Name: o.Label, Kind: acp.AllowOnce})
	}
	opts = append(opts, acp.PermissionOption{OptionID: "dismiss", Name: "Dismiss", Kind: acp.RejectOnce})
	title := "Claude Code asks"
	if q.AccountLabel != "" {
		title += " (" + q.AccountLabel + ")"
	}
	a := s.newApproval(meta, ApprovalQuestion, acp.ToolCall{ToolCallID: card, Title: title, Kind: "other"}, opts)
	a.Question = &Question{Message: msg, Choices: true, Source: SourceClaudeCode}
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		select {
		case <-s.quit:
		case <-ctx.Done():
		}
		cancel()
	}()
	go func() {
		defer cancel()
		v, err := s.wait(ctx, a)
		if err != nil {
			return // the session stopped: its card went with it
		}
		s.claudeAnswered(q, v.outcome.OptionID)
	}()
}

// claudeGone is the answer given to the other sessions' cards of a
// question answered in one of them: theirs go on too.
const claudeGone = "gone"

// claudeAnswered hands the person's answer (an option's number, dismiss,
// or claudeGone) to the gateway and goes on.
func (s *Session) claudeAnswered(q gatewayClaudeQuestion, choice string) {
	id := s.Meta().ID
	if choice == claudeGone {
		_ = s.enqueue(PromptRecord{Text: ClaudeAnswered, Origin: "approval"}, true)
		return
	}
	body := map[string]any{"dismiss": true}
	if n, err := strconv.Atoi(choice); err == nil {
		body = map[string]any{"option": n}
	}
	status := gatewayPostStatus(s.m.opts.Gateway, "/paddock/claude/questions/"+url.PathEscape(q.ID), body)
	s.m.log.Info("answered Claude Code's question", "session", id, "question", q.ID, "choice", choice, "gateway", status)
	switch {
	case status == http.StatusOK && choice == "dismiss":
		s.publish(EventNotice, map[string]string{"message": "Claude Code's question was dismissed", "note": NoteClaudeAsks})
		return
	case status == http.StatusOK:
		s.m.claudeAnsweredElsewhere(q.ID, id)
	case status == http.StatusConflict:
		s.publish(EventNotice, map[string]string{"message": "Claude Code's question changed; nothing was pressed", "note": NoteClaudeAsks})
	case status == http.StatusNotFound:
		// gone (its process ended, the Hub restarted): asked again if it
		// is still there
	default:
		s.publish(EventNotice, map[string]string{"message": "The answer couldn't reach Claude Code", "note": NoteClaudeAsks})
		return
	}
	if choice != "dismiss" {
		_ = s.enqueue(PromptRecord{Text: ClaudeAnswered, Origin: "approval"}, true)
	}
}

// claudeAnsweredElsewhere ends the cards of question qid in sessions
// other than from: answered there, theirs go on.
func (m *Manager) claudeAnsweredElsewhere(qid, from string) {
	card := claudeCardID(qid)
	for _, a := range m.approvalSvc.Approvals() {
		if a.ToolCall.ToolCallID != card || a.Session == from {
			continue
		}
		if x := m.approvalSvc.takeApproval(a.ID); x != nil && x.ch != nil {
			x.ch <- verdict{outcome: acp.Selected(claudeGone), res: Resolution{ID: x.ID, Type: x.Type, Outcome: "cancelled", By: "claude_code",
				Reason: "answered in another conversation"}}
		}
	}
}

// claudeQuestionTurn says the turn that started at start ended on a
// question of the pool's Claude Code: the conversation says so, and the
// question is queued once the turn has ended (claudeAsks).
func (s *Session) claudeQuestionTurn(start time.Time) *gatewayClaudeQuestion {
	q := s.claudeAskedAfter(start)
	if q == nil {
		return nil
	}
	detail := q.Message
	if detail == "" {
		detail = q.Text
	}
	s.publish(EventNotice, map[string]string{"message": claudeAskedWords, "note": NoteClaudeAsks, "detail": firstLine(detail, 200)})
	return q
}

// gatewayPrinted is the gateway's word on a session's turn that ran -p.
type gatewayPrinted struct {
	Account string    `json:"account"`
	Why     string    `json:"why"`
	At      time.Time `json:"at"`
}

// compatAfter says, in the conversation, that the turn that started at
// start ran in Compatible mode (-p) on the pool where the interactive
// mode was to run, and keeps p for Retry.
func (s *Session) compatAfter(start time.Time, p PromptRecord) {
	meta := s.Meta()
	if !meta.Gateway || s.m.opts.Gateway == "" {
		return
	}
	var pr gatewayPrinted
	if !gatewayCall(context.Background(), "GET", s.m.opts.Gateway, "/paddock/claude/sessions/"+url.PathEscape(meta.ID)+"/printed", &pr) ||
		pr.At.Before(start.Add(-time.Second)) {
		return
	}
	s.mu.Lock()
	p.ID, p.Queued, p.Retry = "", time.Time{}, true
	s.compatPrompt = &p
	s.mu.Unlock()
	s.publish(EventNotice, map[string]string{"message": "This turn ran in Compatible mode", "note": NoteCompat, "detail": "reason: " + pr.Why})
}

// ErrNothingToRetry: no turn of the session ran in Compatible mode since
// it started.
var ErrNothingToRetry = errors.New("no turn of this conversation ran in Compatible mode to try again")

// RetryInteractive is Retry on the Compatible mode line: the pool's
// Claude Code tries its interactive mode again for the session (its
// account's backoff forgotten, the session's -p runs ended) and the turn
// that ran -p is sent again. Its run is new and told the conversation so
// far once, so the prompt cache is written again for that turn.
func (m *Manager) RetryInteractive(ctx context.Context, id string) error {
	s := m.get(id)
	if s == nil {
		return fmt.Errorf("session %s is not running", id)
	}
	s.mu.Lock()
	p := s.compatPrompt
	s.compatPrompt = nil
	s.mu.Unlock()
	if p == nil {
		return ErrNothingToRetry
	}
	if st := gatewayPostStatus(m.opts.Gateway, "/paddock/claude/sessions/"+url.PathEscape(id)+"/retry", map[string]any{}); st != http.StatusOK {
		s.mu.Lock()
		s.compatPrompt = p
		s.mu.Unlock()
		return fmt.Errorf("the gateway couldn't be asked (%d)", st)
	}
	return s.enqueue(*p, false)
}

// gatewayPostStatus sends body as JSON to the gateway at base and says
// the reply's status (0 when there was none).
func gatewayPostStatus(base, path string, body any) int {
	if base == "" {
		return 0
	}
	b, _ := json.Marshal(body)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute) // an answer waits for Claude Code to take it
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "POST", base+path, bytes.NewReader(b))
	if err != nil {
		return 0
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := netproxy.Local.Do(req)
	if err != nil {
		return 0
	}
	resp.Body.Close()
	return resp.StatusCode
}
