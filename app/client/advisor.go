package client

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strings"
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
