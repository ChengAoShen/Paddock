package client

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// The advisor (internal/team advisor.go): a strong model that reads a
// team's work and advises its agents, never changing anything. A team
// has at most one; it shows as an agent of the team with RoleAdvisor,
// under the lead, and the task carries its settings (Task.Advisor).

// TaskAdvisor is a team's advisor as the pages show it.
type TaskAdvisor struct {
	Session string `json:"session"`
	Program string `json:"program"`
	Model   string `json:"model,omitempty"`
	Status  Status `json:"status"`
	// ReviewPlan: "Review the plan before starting"; ReviewDone: "Review
	// the work before it is reported done".
	ReviewPlan bool `json:"review_plan"`
	ReviewDone bool `json:"review_done"`
	// Cap is the most consultations an agent has for a task; Rounds the
	// most reviews of a done report before it goes through anyway.
	Cap    int `json:"cap"`
	Rounds int `json:"rounds"`
	// Consults is how many times it was consulted.
	Consults int `json:"consults"`
}

// AdvisorSpec is the advisor asked for: a new team's (NewTask.Advisor),
// one added to a running team, or a change to its switches and caps
// (where zero Cap and Rounds keep what they are).
type AdvisorSpec struct {
	Program    string `json:"program,omitempty"`
	Model      string `json:"model,omitempty"`
	ReviewPlan bool   `json:"review_plan"`
	ReviewDone bool   `json:"review_done"`
	Cap        int    `json:"cap,omitempty"`
	Rounds     int    `json:"rounds,omitempty"`
}

// DefaultAdvisorSpec is the switches a new advisor starts with: the plan
// review off, the done review on.
func DefaultAdvisorSpec() AdvisorSpec { return AdvisorSpec{ReviewDone: true, Cap: 5, Rounds: 2} }

// AdvisorOps is a source whose teams can have an advisor.
type AdvisorOps interface {
	// AddAdvisor gives a running team an advisor.
	AddAdvisor(ctx context.Context, taskID string, spec AdvisorSpec) error
	// SetAdvisor changes its switches, caps or model.
	SetAdvisor(ctx context.Context, taskID string, spec AdvisorSpec) error
	// RemoveAdvisor ends it.
	RemoveAdvisor(ctx context.Context, taskID string) error
	// AskAdvisor asks it about the work of a session of the team; the
	// answer shows in that conversation when it comes.
	AskAdvisor(ctx context.Context, taskID, sessionID, question string) error
}

// TemplateAdvised is the template of a fast executor with an advisor.
const TemplateAdvised = "executor-advisor"

// advisorWire is internal/team's AdvisorStatus.
type advisorWire struct {
	Session    string `json:"session"`
	Agent      string `json:"agent"`
	Model      string `json:"model,omitempty"`
	Status     string `json:"status"`
	ReviewPlan bool   `json:"review_plan"`
	ReviewDone bool   `json:"review_done"`
	Cap        int    `json:"cap"`
	Rounds     int    `json:"rounds"`
	Consults   int    `json:"consults"`
}

func (a *advisorWire) task() *TaskAdvisor {
	if a == nil || a.Session == "" {
		return nil
	}
	return &TaskAdvisor{Session: a.Session, Program: a.Agent, Model: a.Model, Status: mapStatus(a.Status), ReviewPlan: a.ReviewPlan,
		ReviewDone: a.ReviewDone, Cap: a.Cap, Rounds: a.Rounds, Consults: a.Consults}
}

// advisorSpecWire is internal/team's AdvisorSpec.
type advisorSpecWire struct {
	Agent      string `json:"agent,omitempty"`
	Model      string `json:"model,omitempty"`
	ReviewPlan *bool  `json:"review_plan,omitempty"`
	ReviewDone *bool  `json:"review_done,omitempty"`
	Cap        int    `json:"cap,omitempty"`
	Rounds     int    `json:"rounds,omitempty"`
}

func (s AdvisorSpec) wire() *advisorSpecWire {
	plan, done := s.ReviewPlan, s.ReviewDone
	return &advisorSpecWire{Agent: s.Program, Model: s.Model, ReviewPlan: &plan, ReviewDone: &done, Cap: s.Cap, Rounds: s.Rounds}
}

// advisorModelRe reads the advisor's model from a consult tool result's
// first line, "Advisor (model):".
var advisorModelRe = regexp.MustCompile(`^Advisor \(([^)\n]*)\):`)

// ConsultAnswer reads a consult tool call's result: the advisor's model
// and its answer ("" when the output is not one).
func ConsultAnswer(output string) (model, answer string) {
	m := advisorModelRe.FindStringSubmatch(output)
	if m == nil {
		return "", ""
	}
	return m[1], strings.TrimSpace(output[len(m[0]):])
}

// ── Live ────────────────────────────────────────────────────

var _ AdvisorOps = (*Live)(nil)

func (l *Live) advisorPath(taskID string) string {
	return "/v1/teams/" + url.PathEscape(taskID) + "/advisor"
}

func (l *Live) AddAdvisor(ctx context.Context, taskID string, spec AdvisorSpec) error {
	err := l.agentd.doNew(ctx, http.MethodPost, l.advisorPath(taskID), spec.wire(), nil)
	l.notify(Change{Kind: "workspace"})
	return err
}

func (l *Live) SetAdvisor(ctx context.Context, taskID string, spec AdvisorSpec) error {
	err := l.agentd.doNew(ctx, http.MethodPatch, l.advisorPath(taskID), spec.wire(), nil)
	l.notify(Change{Kind: "workspace"})
	return err
}

func (l *Live) RemoveAdvisor(ctx context.Context, taskID string) error {
	err := l.agentd.doNew(ctx, http.MethodDelete, l.advisorPath(taskID), nil, nil)
	l.notify(Change{Kind: "workspace"})
	return err
}

func (l *Live) AskAdvisor(ctx context.Context, taskID, sessionID, question string) error {
	if strings.TrimSpace(question) == "" {
		return errors.New("ask a question")
	}
	return l.agentd.doNew(ctx, http.MethodPost, l.advisorPath(taskID)+"/ask", map[string]string{"question": question, "session": sessionID}, nil)
}

// ── Mock ────────────────────────────────────────────────────

var _ AdvisorOps = (*Mock)(nil)

// addAdvisorLocked puts an advisor beside the task's lead.
func (m *Mock) addAdvisorLocked(t *Task, spec AdvisorSpec, now time.Time) *Agent {
	prog := nonEmpty(spec.Program, "claude")
	model := nonEmpty(spec.Model, map[string]string{"claude": "claude-opus-5-5", "codex": "gpt-6.2-sol"}[prog])
	def := DefaultAdvisorSpec()
	if spec.Cap <= 0 {
		spec.Cap = def.Cap
	}
	if spec.Rounds <= 0 {
		spec.Rounds = def.Rounds
	}
	id := t.ID + "-adv"
	a := Agent{ID: id, TaskID: t.ID, ParentID: t.Lead, Name: zh("Advisor"), NameSource: "system", Role: RoleAdvisor, Program: prog,
		ProgramName: nonEmpty(mockProgramName(prog), prog), Icon: IconFor(prog), Model: model, ModelIcon: IconFor(model), Device: "Studio Mac",
		Mode: "plan", Status: StatusIdle, Started: now, Updated: now}
	if prog == "claude" {
		a.Icon = "claudecode"
	}
	m.st.ws.Agents = append(m.st.ws.Agents, a)
	m.st.sessions[id] = &SessionDetail{Agent: a, Task: *t, Models: []ModelOption{{Value: model, Name: model}}}
	t.Advisor = &TaskAdvisor{Session: id, Program: prog, Model: model, Status: StatusIdle, ReviewPlan: spec.ReviewPlan, ReviewDone: spec.ReviewDone,
		Cap: spec.Cap, Rounds: spec.Rounds}
	return &m.st.ws.Agents[len(m.st.ws.Agents)-1]
}

func (m *Mock) AddAdvisor(ctx context.Context, taskID string, spec AdvisorSpec) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	t := m.taskLocked(taskID)
	if t == nil {
		return fmt.Errorf("no task %s", taskID)
	}
	if t.Advisor != nil {
		return errors.New("the team has an advisor")
	}
	m.addAdvisorLocked(t, spec, time.Now().UTC().Truncate(time.Second))
	m.notify(Change{Kind: "workspace"})
	return nil
}

func (m *Mock) SetAdvisor(ctx context.Context, taskID string, spec AdvisorSpec) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	t := m.taskLocked(taskID)
	if t == nil || t.Advisor == nil {
		return errors.New("the team has no advisor")
	}
	a := t.Advisor
	a.ReviewPlan, a.ReviewDone = spec.ReviewPlan, spec.ReviewDone
	if spec.Cap > 0 {
		a.Cap = spec.Cap
	}
	if spec.Rounds > 0 {
		a.Rounds = spec.Rounds
	}
	if spec.Model != "" {
		a.Model = spec.Model
		if ag := m.agentLocked(a.Session); ag != nil {
			ag.Model, ag.ModelIcon = spec.Model, IconFor(spec.Model)
		}
	}
	m.notify(Change{Kind: "workspace"})
	return nil
}

func (m *Mock) RemoveAdvisor(ctx context.Context, taskID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	t := m.taskLocked(taskID)
	if t == nil || t.Advisor == nil {
		return errors.New("the team has no advisor")
	}
	id := t.Advisor.Session
	t.Advisor = nil
	for i, a := range m.st.ws.Agents {
		if a.ID == id {
			m.st.ws.Agents = append(m.st.ws.Agents[:i], m.st.ws.Agents[i+1:]...)
			break
		}
	}
	delete(m.st.sessions, id)
	m.notify(Change{Kind: "workspace"})
	return nil
}

// AskAdvisor on the mock answers after the usual delay with a canned line,
// as a notice in the conversation asked from.
func (m *Mock) AskAdvisor(ctx context.Context, taskID, sessionID, question string) error {
	if strings.TrimSpace(question) == "" {
		return errors.New("ask a question")
	}
	m.mu.Lock()
	t := m.taskLocked(taskID)
	if t == nil || t.Advisor == nil {
		m.mu.Unlock()
		return errors.New("the team has no advisor")
	}
	model := t.Advisor.Model
	if sessionID == "" {
		sessionID = t.Lead
	}
	m.mu.Unlock()
	go func() {
		select {
		case <-time.After(m.delay):
		case <-m.closed:
			return
		}
		m.mu.Lock()
		defer m.mu.Unlock()
		answer := zh(mockAdvisorAnswer)
		m.addItemLocked(sessionID, Item{Kind: "notice", Text: "The advisor answered",
			Note: &Note{Kind: NoteAdvisorAnswer, Severity: "info", Title: question, Detail: answer, Agent: model}})
		m.advisorLocked(taskID).Consults++
		m.notify(Change{Kind: "session", SessionID: sessionID})
		m.notify(Change{Kind: "workspace"})
	}()
	return nil
}

// advisorLocked is the advisor of a task the caller knows has one.
func (m *Mock) advisorLocked(taskID string) *TaskAdvisor {
	if t := m.taskLocked(taskID); t != nil && t.Advisor != nil {
		return t.Advisor
	}
	return &TaskAdvisor{}
}

// Advisor notes (Note.Kind) in a conversation: the advisor objected to a
// consultation's question, held a done report, saw it go through over
// its objection, or answered the person. Title is the question, Detail
// the answer, Agent the advisor's model.
const (
	NoteAdvisorObjected  = "advisor_objected"
	NoteAdvisorHeld      = "advisor_held"
	NoteAdvisorOverruled = "advisor_overruled"
	NoteAdvisorAnswer    = "advisor_answer"
)
