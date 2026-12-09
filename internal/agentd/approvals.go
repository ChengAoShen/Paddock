package agentd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"paddock/internal/acp"
	"paddock/internal/store"
)

// Pending item types: what the person is asked.
const (
	ApprovalPermission = "permission" // may this tool call run?
	ApprovalMode       = "mode"       // may the session switch permission mode (request_mode, Claude Code's ExitPlanMode)?
	ApprovalQuestion   = "question"   // the agent asks something (elicitation, AskUserQuestion, options that are choices)
)

// Approval is a pending item any client may answer: a permission request,
// a mode request or a question. Grouping fields (agent, task, team,
// project, node, kind, read_only) let clients group and batch them.
type Approval struct {
	ID       string                 `json:"id"`
	Session  string                 `json:"session"`
	Type     string                 `json:"type"`
	ToolCall acp.ToolCall           `json:"tool_call"`
	Options  []acp.PermissionOption `json:"options"`
	Created  time.Time              `json:"created"`

	Agent       string `json:"agent,omitempty"`
	AgentName   string `json:"agent_name,omitempty"`
	Node        string `json:"node,omitempty"`
	Project     string `json:"project,omitempty"`
	ProjectName string `json:"project_name,omitempty"`
	Team        string `json:"team,omitempty"`
	Task        string `json:"task,omitempty"`
	TaskTitle   string `json:"task_title,omitempty"`
	Name        string `json:"name,omitempty"` // the session's name in its team
	// PermissionMode is the session's mode when it asked.
	PermissionMode string `json:"permission_mode,omitempty"`

	// Facts: tool, kind, title, command, commands, cwd, paths, urls,
	// read_only.
	Facts
	// Danger lists the guard's hits: such a request is never answered by
	// rules, auto-edit, bypass or batch selectors.
	Danger   []GuardHit   `json:"danger,omitempty"`
	Mode     *ModeRequest `json:"mode_request,omitempty"`
	Question *Question    `json:"question,omitempty"`

	ch  chan verdict
	ext ExternalAnswer // set for items AddExternal queued
}

// Resolution is how a pending item ended (event "resolved").
type Resolution struct {
	ID       string `json:"id"`
	Type     string `json:"type,omitempty"`
	Outcome  string `json:"outcome"` // selected | cancelled | accept | decline (questions)
	OptionID string `json:"option_id,omitempty"`
	Kind     string `json:"kind,omitempty"`
	// Auto is set when Paddock answered by itself; By says why: rule,
	// bypass, auto_edit, plan, auto_approve. A person's answer has By
	// "user" (or "batch").
	Auto   bool   `json:"auto,omitempty"`
	By     string `json:"by,omitempty"`
	Rule   string `json:"rule,omitempty"`   // the rule applied or created ("always")
	Reason string `json:"reason,omitempty"` // a deny reason, or why it was automatic
	// Answers are a question's answers; Mode and Until a granted mode.
	Answers map[string]any `json:"answers,omitempty"`
	Mode    string         `json:"mode,omitempty"`
	Until   *time.Time     `json:"until,omitempty"`
}

// Question is what an agent asks.
type Question struct {
	Message string          `json:"message"`
	Fields  []QuestionField `json:"fields,omitempty"`
	// URL: the agent asks the person to open it (url-mode elicitation).
	URL           string `json:"url,omitempty"`
	ElicitationID string `json:"elicitation_id,omitempty"`
	// Choices: a permission request whose options are the answers; answer
	// with an option id (choice).
	Choices bool `json:"choices,omitempty"`
	// Source: elicitation or permission.
	Source string `json:"source"`
}

// QuestionField is one question of a form.
type QuestionField struct {
	Key      string           `json:"key"`
	Title    string           `json:"title,omitempty"`
	Question string           `json:"question,omitempty"`
	Type     string           `json:"type"` // single | multi | text | boolean | number
	Options  []QuestionOption `json:"options,omitempty"`
	// Other is the key of the free-text field that goes with a choice
	// ("Other": your own answer, or a note on the pick).
	Other    string `json:"other,omitempty"`
	Required bool   `json:"required,omitempty"`
}

// QuestionOption is one choice.
type QuestionOption struct {
	Value       string `json:"value"`
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
}

// AnswerRequest answers a pending item (POST /v1/approvals/{id}).
type AnswerRequest struct {
	// Decision: allow_once / allow_always / reject_once / reject_always,
	// the shorthands allow / always / reject (deny), an option id; for
	// questions accept (default when answers are given) / decline /
	// cancel.
	Decision string `json:"decision"`
	// Reason goes with a rejection: delivered to the agent as a message
	// with its next turn (right away when it is idle).
	Reason string `json:"reason,omitempty"`
	// Scope and Dir say how wide an "always" rule is (command, prefix,
	// tool, dir, url, session); Rule gives the rule outright instead.
	Scope string      `json:"scope,omitempty"`
	Dir   string      `json:"dir,omitempty"`
	Rule  *store.Rule `json:"rule,omitempty"`
	// Mode and Duration change what a mode request grants.
	Mode     string `json:"mode,omitempty"`
	Duration string `json:"duration,omitempty"`
	// Answers to a question, by field key: a string (single, text), a
	// list of strings (multi), a bool or a number. Choice / Choices / Text
	// are shorthands for the first field (Text goes to its "Other" box
	// when it is a choice). For a choices question Choice is an option id
	// or name.
	Answers map[string]any `json:"answers,omitempty"`
	Choice  string         `json:"choice,omitempty"`
	Choices []string       `json:"choices,omitempty"`
	Text    string         `json:"text,omitempty"`

	// Set by Paddock itself (the Hub answering a node's request).
	By     string `json:"by,omitempty"`
	RuleID string `json:"rule_id,omitempty"`
}

// verdict is what the waiting request receives.
type verdict struct {
	outcome acp.PermissionOutcome
	elicit  *acp.ElicitationResponse
	res     Resolution
	mode    string
	dur     time.Duration
}

// ApprovalContext is what the team layer knows about a session, for
// grouping and rule scopes.
type ApprovalContext struct {
	Project, ProjectName, Team, Task, TaskTitle, Name string
}

// ApprovalContexter is implemented by an Extension that can describe a
// session's place (project, task, team, name).
type ApprovalContexter interface {
	ApprovalContext(session string) ApprovalContext
}

func (m *Manager) enrich(a *Approval) {
	if x, ok := m.extension().(ApprovalContexter); ok {
		c := x.ApprovalContext(a.Session)
		a.Project, a.ProjectName, a.Team, a.Task, a.TaskTitle, a.Name = c.Project, c.ProjectName, c.Team, c.Task, c.TaskTitle, c.Name
	}
}

// ---- the queue ----

func (m *Manager) addApproval(a *Approval) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.approvals[a.ID] = a
}

func (m *Manager) removeApproval(id string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.approvals, id)
}

func (m *Manager) takeApproval(id string) *Approval {
	m.mu.Lock()
	defer m.mu.Unlock()
	a := m.approvals[id]
	delete(m.approvals, id)
	return a
}

// Approvals lists pending items, oldest first (the Hub's and its nodes').
func (m *Manager) Approvals() []Approval {
	m.mu.Lock()
	out := []Approval{}
	for _, a := range m.approvals {
		out = append(out, *a)
	}
	m.mu.Unlock()
	if r := m.router(); r != nil {
		for _, a := range r.Approvals() {
			m.enrich(&a)
			out = append(out, a)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Created.Before(out[j].Created) })
	return out
}

func (m *Manager) approval(id string) (Approval, bool) {
	for _, a := range m.Approvals() {
		if a.ID == id {
			return a, true
		}
	}
	return Approval{}, false
}

// Answer resolves a pending item with a decision (see AnswerRequest).
func (m *Manager) Answer(ctx context.Context, id, decision string) error {
	return m.AnswerWith(ctx, id, AnswerRequest{Decision: decision})
}

func normDecision(d string) string {
	switch strings.ToLower(strings.TrimSpace(d)) {
	case "allow", "yes", "once", "y", "approve", "ok":
		return acp.AllowOnce
	case "always", "a", "allow_always":
		return acp.AllowAlways
	case "reject", "no", "deny", "n", "never":
		return acp.RejectOnce
	case "reject_always":
		return acp.RejectAlways
	}
	return d
}

func isReject(d string) bool { return strings.HasPrefix(normDecision(d), "reject") }

// AnswerWith resolves a pending item.
func (m *Manager) AnswerWith(ctx context.Context, id string, req AnswerRequest) error {
	if r := m.remote(id); r != nil {
		return m.answerRemote(ctx, r, id, req)
	}
	a := m.takeApproval(id)
	if a == nil {
		return fmt.Errorf("no pending approval %s", id)
	}
	if a.ext != nil {
		return m.answerExternal(ctx, a, req)
	}
	v, err := m.verdictFor(a, req)
	if err != nil {
		m.addApproval(a)
		return err
	}
	a.ch <- v
	return nil
}

// verdictFor turns an answer into what the waiting request returns,
// creating the rule an "always" answer stands for.
func (m *Manager) verdictFor(a *Approval, req AnswerRequest) (verdict, error) {
	by := req.By
	if by == "" {
		by = "user"
	}
	v := verdict{res: Resolution{ID: a.ID, Type: a.Type, By: by, Rule: req.RuleID, Auto: req.RuleID != "" || (by != "user" && by != "batch")}}
	if isReject(req.Decision) {
		v.res.Reason = strings.TrimSpace(req.Reason)
	}
	switch a.Type {
	case ApprovalQuestion:
		return m.questionVerdict(a, req, v)
	case ApprovalMode:
		return m.modeVerdict(a, req, v)
	}
	d := normDecision(req.Decision)
	if d == acp.AllowAlways || d == acp.RejectAlways {
		decision := "allow"
		if d == acp.RejectAlways {
			decision = "reject"
		}
		switch rs := m.ruleStore(); {
		case len(a.Danger) > 0:
			d = acp.AllowOnce // a dangerous request is never made a rule
			if decision == "reject" {
				d = acp.RejectOnce
			}
			v.res.Reason = "dangerous: answered once, no rule made"
		case rs != nil:
			meta, _ := m.Session(a.Session)
			var rule store.Rule
			if req.Rule != nil {
				rule = *req.Rule
				rule.ID, rule.Source, rule.Approval = "", "always", a.ID
				if rule.Decision == "" {
					rule.Decision = decision
				}
			} else {
				var err error
				if rule, err = ruleFor(*a, meta, req.Scope, req.Dir); err != nil {
					return v, err
				}
				rule.Decision = decision
			}
			saved, err := rs.PutRule(rule)
			if err != nil {
				return v, err
			}
			m.feed(FeedRule, "", saved)
			v.res.Rule = saved.ID
			// Paddock keeps the rule; the agent is answered once so the
			// rule stays the only memory of it (visible, revocable).
			if decision == "allow" {
				d = acp.AllowOnce
			} else {
				d = acp.RejectOnce
			}
		}
	}
	o, ok := acp.PickOption(a.Options, d)
	if !ok {
		return v, fmt.Errorf("no option %q", req.Decision)
	}
	v.outcome = acp.Selected(o.OptionID)
	v.res.Outcome, v.res.OptionID, v.res.Kind = "selected", o.OptionID, o.Kind
	return v, nil
}

// answerRemote answers a node's item: the Hub makes the rule (it has the
// store) and passes the answer, once, to the node.
func (m *Manager) answerRemote(ctx context.Context, r NodeRouter, id string, req AnswerRequest) error {
	a, ok := m.approval(id)
	d := normDecision(req.Decision)
	if ok && a.Type == ApprovalPermission && (d == acp.AllowAlways || d == acp.RejectAlways) && len(a.Danger) == 0 {
		if rs := m.ruleStore(); rs != nil {
			meta, _ := m.Session(a.Session)
			decision := "allow"
			if d == acp.RejectAlways {
				decision = "reject"
			}
			var rule store.Rule
			if req.Rule != nil {
				rule = *req.Rule
				rule.ID, rule.Source, rule.Approval = "", "always", a.ID
			} else {
				var err error
				if rule, err = ruleFor(a, meta, req.Scope, req.Dir); err != nil {
					return err
				}
			}
			rule.Decision = decision
			saved, err := rs.PutRule(rule)
			if err != nil {
				return err
			}
			m.feed(FeedRule, "", saved)
			req.RuleID = saved.ID
			req.Decision = acp.AllowOnce
			if decision == "reject" {
				req.Decision = acp.RejectOnce
			}
			req.Scope, req.Rule = "", nil
			if req.By == "" {
				req.By = "user"
			}
		}
	}
	if !ok {
		return fmt.Errorf("no pending approval %s", id)
	}
	sess, err := m.Session(a.Session)
	if err != nil || sess.Node == "" {
		return fmt.Errorf("no pending approval %s", id)
	}
	api, err := r.API(sess.Node)
	if err != nil {
		return err
	}
	return api.Do(ctx, "POST", "/v1/approvals/"+strings.TrimPrefix(id, sess.Node+"_"), req, nil)
}

// ---- batch ----

// Selector picks pending items for a batch answer; every field set must
// match. ReadOnly picks read-only (or not) requests.
type Selector struct {
	All      bool   `json:"all,omitempty"`
	Session  string `json:"session,omitempty"`
	Agent    string `json:"agent,omitempty"`
	Team     string `json:"team,omitempty"`
	Task     string `json:"task,omitempty"`
	Project  string `json:"project,omitempty"`
	Node     string `json:"node,omitempty"`
	Kind     string `json:"kind,omitempty"`
	Tool     string `json:"tool,omitempty"`
	Type     string `json:"type,omitempty"`
	ReadOnly *bool  `json:"read_only,omitempty"`
}

func (s Selector) empty() bool {
	return !s.All && s.Session == "" && s.Agent == "" && s.Team == "" && s.Task == "" && s.Project == "" && s.Node == "" &&
		s.Kind == "" && s.Tool == "" && s.Type == "" && s.ReadOnly == nil
}

func (s Selector) match(a Approval) bool {
	eq := func(want, have string) bool { return want == "" || strings.EqualFold(want, have) }
	typ := a.Type
	if typ == "" {
		typ = ApprovalPermission
	}
	return eq(s.Session, a.Session) && eq(s.Agent, a.Agent) && eq(s.Team, a.Team) && eq(s.Task, a.Task) &&
		eq(s.Project, a.Project) && eq(s.Node, a.Node) && eq(s.Kind, a.Kind) && eq(s.Tool, a.Tool) && eq(s.Type, typ) &&
		(s.ReadOnly == nil || *s.ReadOnly == a.ReadOnly)
}

// BatchRequest answers many items at once: by IDs, or by Select. Items
// picked by a selector are skipped when the answer would let something
// dangerous run (guard hits), or would answer a question or a mode
// request with anything but a rejection (unless Select.Type names them).
// External items (AddExternal: workflow limits) are picked by a selector
// only when Select.Type names their type.
type BatchRequest struct {
	IDs    []string  `json:"ids,omitempty"`
	Select *Selector `json:"select,omitempty"`
	AnswerRequest
}

// BatchItem is one item a batch skipped or failed to answer.
type BatchItem struct {
	ID     string `json:"id"`
	Reason string `json:"reason"`
}

// BatchResult says what a batch did.
type BatchResult struct {
	Answered []string    `json:"answered"`
	Skipped  []BatchItem `json:"skipped,omitempty"`
	Failed   []BatchItem `json:"failed,omitempty"`
}

// AnswerBatch answers many pending items.
func (m *Manager) AnswerBatch(ctx context.Context, b BatchRequest) (BatchResult, error) {
	res := BatchResult{Answered: []string{}}
	if len(b.IDs) == 0 && (b.Select == nil || b.Select.empty()) {
		return res, errors.New("say which approvals: ids, or select (all, session, agent, team, task, project, node, kind, tool, type, read_only)")
	}
	if b.By == "" {
		b.By = "batch"
	}
	var picked []Approval
	all := m.Approvals()
	if len(b.IDs) > 0 {
		byID := map[string]Approval{}
		for _, a := range all {
			byID[a.ID] = a
		}
		for _, id := range b.IDs {
			a, ok := byID[id]
			if !ok {
				res.Failed = append(res.Failed, BatchItem{id, "no pending approval"})
				continue
			}
			picked = append(picked, a)
		}
	} else {
		reject := isReject(b.Decision) || strings.EqualFold(b.Decision, "decline") || strings.EqualFold(b.Decision, "cancel")
		for _, a := range all {
			if !b.Select.match(a) {
				continue
			}
			typ := a.Type
			if typ == "" {
				typ = ApprovalPermission
			}
			switch {
			case !reject && len(a.Danger) > 0:
				res.Skipped = append(res.Skipped, BatchItem{a.ID, "dangerous: answer it on its own"})
				continue
			case a.ext != nil && !strings.EqualFold(b.Select.Type, typ):
				res.Skipped = append(res.Skipped, BatchItem{a.ID, typ + ": answer it on its own"})
				continue
			case !reject && typ != ApprovalPermission && !strings.EqualFold(b.Select.Type, typ):
				res.Skipped = append(res.Skipped, BatchItem{a.ID, typ + ": answer it on its own"})
				continue
			}
			picked = append(picked, a)
		}
	}
	for _, a := range picked {
		req := b.AnswerRequest
		if a.Type == ApprovalQuestion && isReject(req.Decision) {
			req.Decision = "decline"
		}
		if err := m.AnswerWith(ctx, a.ID, req); err != nil {
			res.Failed = append(res.Failed, BatchItem{a.ID, err.Error()})
			continue
		}
		res.Answered = append(res.Answered, a.ID)
	}
	return res, nil
}

// ---- the live feed (GET /v1/approvals/events) ----

// Feed event kinds.
const (
	FeedSnapshot    = "snapshot"     // first: the pending list
	FeedApproval    = "approval"     // a new pending item: Approval
	FeedResolved    = "resolved"     // an item was answered or withdrawn: Resolution (+ session): drop its card
	FeedMode        = "mode"         // a session's permission mode changed: ModeEvent
	FeedRule        = "rule"         // a rule was made or changed: Rule
	FeedRuleDeleted = "rule_deleted" // {id}
)

// FeedEvent is one event of the approvals feed.
type FeedEvent struct {
	Seq     int64           `json:"seq"`
	Time    time.Time       `json:"time"`
	Kind    string          `json:"kind"`
	Session string          `json:"session,omitempty"`
	Data    json.RawMessage `json:"data,omitempty"`
}

type feed struct {
	mu   sync.Mutex
	seq  int64
	subs map[chan FeedEvent]struct{}
}

// feed sends an event to the feed's subscribers (never blocks: a
// subscriber that falls behind is dropped).
func (m *Manager) feed(kind, session string, data any) {
	raw, ok := data.(json.RawMessage)
	if !ok {
		raw, _ = json.Marshal(data)
	}
	m.fd.mu.Lock()
	defer m.fd.mu.Unlock()
	m.fd.seq++
	e := FeedEvent{Seq: m.fd.seq, Time: time.Now().UTC(), Kind: kind, Session: session, Data: raw}
	for ch := range m.fd.subs {
		select {
		case ch <- e:
		default:
			delete(m.fd.subs, ch)
			close(ch)
		}
	}
}

// feedEvent forwards a session event that clients of the queue care about.
func (m *Manager) feedEvent(e Event) {
	switch e.Kind {
	case EventPermission:
		m.feed(FeedApproval, e.Session, e.Data)
	case EventResolved:
		m.feed(FeedResolved, e.Session, e.Data)
	case EventMode:
		m.feed(FeedMode, e.Session, e.Data)
	}
}

// ApprovalFeed streams the queue's changes: a snapshot of the pending
// items first, then new items, resolutions (drop the card), mode changes
// and rule changes. The channel closes when ctx ends or the reader falls
// behind.
func (m *Manager) ApprovalFeed(ctx context.Context) <-chan FeedEvent {
	ch := make(chan FeedEvent, 256)
	m.fd.mu.Lock()
	if m.fd.subs == nil {
		m.fd.subs = map[chan FeedEvent]struct{}{}
	}
	m.fd.subs[ch] = struct{}{}
	seq := m.fd.seq
	m.fd.mu.Unlock()
	out := make(chan FeedEvent, 16)
	go func() {
		defer close(out)
		defer func() {
			m.fd.mu.Lock()
			if _, ok := m.fd.subs[ch]; ok {
				delete(m.fd.subs, ch)
				close(ch)
			}
			m.fd.mu.Unlock()
		}()
		snap, _ := json.Marshal(m.Approvals())
		select {
		case out <- FeedEvent{Seq: seq, Time: time.Now().UTC(), Kind: FeedSnapshot, Data: snap}:
		case <-ctx.Done():
			return
		}
		for {
			select {
			case e, ok := <-ch:
				if !ok {
					return
				}
				select {
				case out <- e:
				case <-ctx.Done():
					return
				}
			case <-ctx.Done():
				return
			}
		}
	}()
	return out
}

// ---- deny reasons ----

// addNote keeps text for the agent's next turn; an idle session gets it
// right away as a prompt of its own.
func (s *Session) addNote(text string) {
	s.mu.Lock()
	s.notes = append(s.notes, text)
	idle := s.meta.Status == StatusIdle && s.ready && !s.stopped
	s.mu.Unlock()
	if idle {
		s.flushNotes()
	}
}

func (s *Session) takeNotes() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	t := strings.Join(s.notes, "\n\n")
	s.notes = nil
	return t
}

// flushNotes sends pending notes as a prompt of their own when nothing
// else is queued (a queued prompt carries them anyway).
func (s *Session) flushNotes() {
	s.mu.Lock()
	if len(s.notes) == 0 || len(s.queue) > 0 || s.stopped {
		s.mu.Unlock()
		return
	}
	t := strings.Join(s.notes, "\n\n")
	s.notes = nil
	s.queue = append(s.queue, PromptRecord{Text: t, Origin: "approval"})
	s.mu.Unlock()
	s.poke()
}

func denyNote(a *Approval, reason string) string {
	what := a.Command
	if what == "" {
		what = a.ToolCall.Title
	}
	if what == "" {
		what = a.Tool
	}
	if what == "" {
		what = "a tool call"
	}
	if len(what) > 300 {
		what = what[:300] + "…"
	}
	return fmt.Sprintf("[Paddock brief] The person denied your request (%s). Their reason: %s\nDo not retry it as it was; take a different approach that respects this.", what, reason)
}

// ---- questions ----

// questionFromElicitation reads an elicitation's form.
func questionFromElicitation(req acp.ElicitationRequest) *Question {
	q := &Question{Message: req.Message, Source: "elicitation", URL: req.URL, ElicitationID: req.ElicitationID}
	sc := req.RequestedSchema
	if sc == nil {
		return q
	}
	keys := sc.Order
	if len(keys) == 0 {
		for k := range sc.Properties {
			keys = append(keys, k)
		}
		sort.Strings(keys)
	}
	fields := map[string]int{}
	for _, k := range keys {
		p, ok := sc.Properties[k]
		if !ok {
			continue
		}
		f := QuestionField{Key: k, Title: p.Title, Question: p.Description, Required: slices.Contains(sc.Required, k)}
		opts := func(list []acp.ElicitOption, enum, names []string) []QuestionOption {
			var out []QuestionOption
			for _, o := range list {
				l := o.Title
				if l == "" {
					l = o.Const
				}
				out = append(out, QuestionOption{Value: o.Const, Label: l, Description: o.Description})
			}
			for i, e := range enum {
				l := e
				if i < len(names) {
					l = names[i]
				}
				out = append(out, QuestionOption{Value: e, Label: l})
			}
			return out
		}
		switch p.Type {
		case "array":
			f.Type = "multi"
			if p.Items != nil {
				f.Options = opts(append(p.Items.AnyOf, p.Items.OneOf...), p.Items.Enum, p.Items.EnumNames)
			}
		case "boolean":
			f.Type = "boolean"
		case "number", "integer":
			f.Type = "number"
		default:
			f.Options = opts(p.OneOf, p.Enum, p.EnumNames)
			f.Type = "text"
			if len(f.Options) > 0 {
				f.Type = "single"
			}
		}
		// Claude Code's AskUserQuestion: question_<n>_custom is the "Other"
		// box of question_<n>.
		if base, ok := strings.CutSuffix(k, "_custom"); ok && f.Type == "text" {
			if i, ok := fields[base]; ok {
				q.Fields[i].Other = k
				continue
			}
		}
		fields[k] = len(q.Fields)
		q.Fields = append(q.Fields, f)
	}
	if len(q.Fields) == 1 && q.Fields[0].Question == "" {
		q.Fields[0].Question = req.Message
	}
	return q
}

// choicesQuestion: a permission request whose options are answers rather
// than allow / reject (options of other kinds, or a question tool).
func choicesQuestion(f Facts, tc acp.ToolCall, opts []acp.PermissionOption) *Question {
	odd := false
	for _, o := range opts {
		switch o.Kind {
		case acp.AllowOnce, acp.AllowAlways, acp.RejectOnce, acp.RejectAlways:
		default:
			odd = true
		}
	}
	ask := strings.EqualFold(f.Tool, "AskUserQuestion") || strings.EqualFold(f.Tool, "ask_user") || strings.EqualFold(f.Tool, "ask_followup_question")
	if !odd && !ask {
		return nil
	}
	q := &Question{Message: tc.Title, Choices: true, Source: "permission"}
	var in struct {
		Question  string `json:"question"`
		Questions []struct {
			Question string `json:"question"`
		} `json:"questions"`
	}
	_ = json.Unmarshal(tc.RawInput, &in)
	if in.Question != "" {
		q.Message = in.Question
	} else if len(in.Questions) > 0 {
		var parts []string
		for _, x := range in.Questions {
			parts = append(parts, x.Question)
		}
		q.Message = strings.Join(parts, "\n")
	}
	f0 := QuestionField{Key: "choice", Type: "single", Question: q.Message}
	for _, o := range opts {
		f0.Options = append(f0.Options, QuestionOption{Value: o.OptionID, Label: o.Name})
	}
	q.Fields = []QuestionField{f0}
	return q
}

// questionVerdict checks a question's answers and shapes them as the
// agent expects.
func (m *Manager) questionVerdict(a *Approval, req AnswerRequest, v verdict) (verdict, error) {
	q := a.Question
	if q == nil {
		return v, errors.New("not a question")
	}
	d := strings.ToLower(strings.TrimSpace(req.Decision))
	if q.Choices {
		choice := req.Choice
		if choice == "" {
			choice = req.Decision
		}
		if isReject(d) {
			if o, ok := acp.PickOption(a.Options, acp.RejectOnce); ok {
				choice = o.OptionID
			}
		}
		for _, o := range a.Options {
			if o.OptionID == choice || strings.EqualFold(o.Name, choice) {
				v.outcome = acp.Selected(o.OptionID)
				v.res.Outcome, v.res.OptionID, v.res.Kind = "selected", o.OptionID, o.Kind
				v.res.Answers = map[string]any{"choice": o.OptionID}
				return v, nil
			}
		}
		return v, fmt.Errorf("no option %q", choice)
	}
	switch {
	case d == "cancel":
		v.elicit = &acp.ElicitationResponse{Action: "cancel"}
		v.res.Outcome = "cancel"
		return v, nil
	case d == "decline" || isReject(d):
		v.elicit = &acp.ElicitationResponse{Action: "decline"}
		v.res.Outcome = "decline"
		return v, nil
	}
	ans := map[string]any{}
	for k, x := range req.Answers {
		ans[k] = x
	}
	if len(q.Fields) > 0 && (req.Choice != "" || len(req.Choices) > 0 || req.Text != "") {
		f := q.Fields[0]
		switch f.Type {
		case "single":
			if req.Choice != "" {
				ans[f.Key] = req.Choice
			}
		case "multi":
			if len(req.Choices) > 0 {
				ans[f.Key] = req.Choices
			} else if req.Choice != "" {
				ans[f.Key] = []string{req.Choice}
			}
		}
		if req.Text != "" {
			switch {
			case f.Type == "text":
				ans[f.Key] = req.Text
			case f.Other != "":
				ans[f.Other] = req.Text
			}
		}
	}
	// Check the answers against the form.
	known := map[string]QuestionField{}
	for _, f := range q.Fields {
		known[f.Key] = f
		if f.Other != "" {
			known[f.Other] = QuestionField{Key: f.Other, Type: "text"}
		}
	}
	label := func(f QuestionField, s string) (string, bool) {
		for _, o := range f.Options {
			if o.Value == s || strings.EqualFold(o.Label, s) {
				return o.Value, true
			}
		}
		return "", false
	}
	for k, x := range ans {
		f, ok := known[k]
		if !ok {
			return v, fmt.Errorf("the question has no field %q", k)
		}
		switch f.Type {
		case "single":
			s, _ := x.(string)
			val, ok := label(f, s)
			if !ok {
				return v, fmt.Errorf("%q is not a choice of %s", s, k)
			}
			ans[k] = val
		case "multi":
			var list []string
			switch y := x.(type) {
			case []string:
				list = y
			case []any:
				for _, e := range y {
					s, _ := e.(string)
					list = append(list, s)
				}
			case string:
				list = []string{y}
			}
			out := []string{}
			for _, s := range list {
				val, ok := label(f, s)
				if !ok {
					return v, fmt.Errorf("%q is not a choice of %s", s, k)
				}
				out = append(out, val)
			}
			ans[k] = out
		case "boolean":
			switch y := x.(type) {
			case bool:
			case string:
				b, err := strconv.ParseBool(y)
				if err != nil {
					return v, fmt.Errorf("%s wants true or false", k)
				}
				ans[k] = b
			default:
				return v, fmt.Errorf("%s wants true or false", k)
			}
		case "number":
			switch y := x.(type) {
			case float64, int:
			case string:
				n, err := strconv.ParseFloat(y, 64)
				if err != nil {
					return v, fmt.Errorf("%s wants a number", k)
				}
				ans[k] = n
			default:
				return v, fmt.Errorf("%s wants a number", k)
			}
		default:
			if _, ok := x.(string); !ok {
				return v, fmt.Errorf("%s wants text", k)
			}
		}
	}
	for _, f := range q.Fields {
		if _, ok := ans[f.Key]; f.Required && !ok {
			return v, fmt.Errorf("%s needs an answer", f.Key)
		}
	}
	if len(ans) == 0 && q.URL == "" && d != "accept" {
		return v, errors.New("give answers (answers, choice, choices or text), or decline")
	}
	v.elicit = &acp.ElicitationResponse{Action: "accept", Content: ans}
	v.res.Outcome, v.res.Answers = "accept", ans
	return v, nil
}
