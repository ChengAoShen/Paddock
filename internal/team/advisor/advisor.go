package advisor

// The advisor (顾问): a standing, read-only agent session of a team that
// the team's working agents (a fast executor, a lead and its workers)
// consult at the moments that matter. A cheap, fast model does the work;
// a strong one, maybe of another vendor, advises it.
//
//   - It is an ordinary agentd session with Meta.Role "advisor" (store kind
//     "advisor"), of the team, under its lead, working in the lead's folder
//     with no worktree of its own and no `paddock` tools. agentd answers
//     each of its requests itself (decideGranted, its Grants row): reads inside that
//     folder go ahead, every edit, write, mode request or question is
//     refused, so it never changes anything and never waits on the person.
//   - It is never a teammate: not in list_agents, not a delegate or
//     message target, not counted in the team's state.
//   - consult(question, context?) puts one message to it: the question,
//     who asks, the task and what Paddock sees of the asker's work (its
//     changes, its plan, its last messages), and returns its answer. The
//     advisor answers one consultation at a time (the others queue behind
//     it); it keeps its conversation, so later ones build on earlier ones.
//   - Two gates, switches of the team: "Review the plan before starting"
//     (the agents are told to consult it on their plan before they change
//     anything) and "Review the work before it is reported done": a
//     report(status="done") is first reviewed; the advisor ends a review
//     with "VERDICT: approve" or "VERDICT: revise". Revise holds the
//     report and gives the agent the review; after Rounds reviews the
//     report goes through, marked as reported over the advisor's objection.
//   - Consultations are capped per task (Cap); reviews count apart.
//
// An agent's tool call waits for the answer at most consultSync (an agent
// may give up on a tool call that takes long): a later answer comes to it
// as a "[Paddock review]" message, a later review as one too, or as the
// report going through by itself.

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"paddock/internal/team"
	"strings"
	"time"

	"paddock/internal/agentcfg"
	"paddock/internal/agentd"
	"paddock/internal/agents"
	"paddock/internal/hubtext"
	"paddock/internal/mcpbus"
	"paddock/internal/store"
)

const (
	// What a consultation shows of the asker's work.
	consultTaskMax  = 4000
	consultDiffMax  = 12000
	consultTalkMax  = 6000
	consultExtraMax = 6000
	consultTalkMsgs = 6
)

var (
	// consultSync is how long an agent's consult or done report waits for
	// the advisor before it goes on without (the answer comes later).
	defaultConsultSync = 45 * time.Second
	// consultTimeout is how long Paddock waits for an answer at all.
	consultTimeout = 15 * time.Minute
)

// advisorModel is the model an advisor of agent runs by default: the
// strongest its program offers (agentcfg.StrongestModel), else the
// program's own default ("").
func (svc *Svc) advisorModel(agent string) string {
	h := svc.h
	if a, ok := team.FindAgent(h.Manager().Agents(), agent); ok && a.Reported != nil {
		var ids []string
		for _, v := range a.Reported.Models {
			ids = append(ids, v.Value)
		}
		return agentcfg.StrongestModel(ids)
	}
	return ""
}

// startAdvisor starts the advisor of team beside its lead.
func (svc *Svc) StartAdvisor(ctx context.Context, teamID string, lead store.Session, c team.AdvisorConfig) (team.AdvisorConfig, error) {
	h := svc.h
	leadMeta, err := h.Manager().Session(lead.ID)
	if err != nil {
		return c, fmt.Errorf("the lead: %w", err)
	}
	if c.Agent == "" {
		c.Agent = lead.Agent
	}
	if _, ok := team.FindAgent(h.Manager().Agents(), c.Agent); !ok && agentd.IsLocalNode(leadMeta.Node) {
		return c, fmt.Errorf("unknown agent %q (available: %s)", c.Agent, h.AgentList())
	}
	if c.Model == "" {
		c.Model = svc.advisorModel(c.Agent)
	}
	task := ""
	if t, err := h.Store().Team(teamID); err == nil {
		if tk, err := h.Store().Task(t.TaskID()); err == nil {
			task = tk.Description
		}
	}
	set := h.Settings(teamID)
	create := agentd.CreateRequest{Agent: c.Agent, Model: c.Model, Effort: c.Effort, Dir: leadMeta.Dir, Node: team.FirstNonEmpty(leadMeta.Node, "local"),
		Role: agentd.RoleAdvisor, Mode: agentd.ModePlan, Title: team.AdvisorName,
		Settings: &agentcfg.Settings{Instructions: advisorBrief()}}
	// Through the pool unless the team bypasses Paddock's gateway: it may
	// then run on another vendor's account than the executor.
	if set.Direct {
		create.Follow(false, "")
	} else {
		create.Follow(true, "")
	}
	row, _, err := h.Spawn(ctx, team.SpawnRequest{Create: create,
		Row: store.Session{Team: teamID, Parent: lead.ID, Role: "advisor", Name: team.AdvisorName, Origin: "advisor", NameSource: store.NameSystem,
			DelegatedBy: lead.ID, TaskText: task}})
	if err != nil {
		return c, err
	}
	c.Session = row.ID
	if c.Model == "" {
		c.Model = row.Model
	}
	return c, nil
}

// advisorBrief is what the advisor is told it is (its system prompt).
func advisorBrief() string {
	return `You are the advisor of a Paddock agent team: a strong model that the team's working agents (a fast executor, or a lead and its workers) consult at the moments that matter. You do not do the work and you never change anything: no edits, no commands that write, install, commit or push. You may read files and run read-only commands in the project folder (the lead's working copy); anything else is refused. A teammate's own changes come to you with each consultation, as a diff.

Each consultation starts with "[Paddock review]": the task, who asks, what Paddock sees of their work (their changes, their plan, their last messages) and the question. Answer it:
- concretely and briefly: the few things that matter most, with files and lines where you can; no preamble, no praise, no repeating what you were told;
- when you see a real problem (a wrong approach, a bug, a missed requirement, a risk to data), say plainly "Do not proceed", why, and what to do instead;
- in the language the task is written in.
When you are asked to review a result against the task, end your answer with a line of its own that is exactly ` + "`VERDICT: approve`" + ` (it does the task; small remarks allowed) or ` + "`VERDICT: revise`" + ` (it must change before it is done).
Earlier consultations stay in this conversation: build on them, and do not repeat advice already taken.`
}

// ---- the tool, the gate, the person ----

// consultFormat is a consultation's answer as the asker's tool result: the
// first line names the advisor's model (the app reads it).
func consultFormat(a consultAnswer) string {
	s := "Advisor (" + team.FirstNonEmpty(a.Model, "advisor") + "):\n\n" + team.FirstNonEmpty(a.Text, "(no answer)")
	if a.Verdict != "" {
		s += "\n\nVERDICT: " + a.Verdict
	}
	return s
}

// consult is the consult tool: one consultation for a working agent.
func (svc *Svc) Consult(me store.Session, question, extra string) (mcpbus.Result, error) {
	h := svc.h
	if strings.TrimSpace(question) == "" {
		return mcpbus.Errorf("ask a question"), nil
	}
	c, ok := h.AdvisorOf(me.Team)
	if !ok {
		return mcpbus.Text("Your team has no advisor: carry on with your own judgment."), nil
	}
	if c.Session == me.ID {
		return mcpbus.Errorf("the advisor does not consult itself"), nil
	}
	if used := h.AdvisorRecordOf(me.Team).Consults[me.ID]; used >= c.Cap {
		return mcpbus.Text(fmt.Sprintf("You have consulted the advisor %d times for this task, the team's limit: carry on with your own judgment.", used)), nil
	}
	h.UpdateAdvisorRecord(me.Team, func(r *team.AdvisorRecord) { r.Consults[me.ID]++ })
	job := consultJob{team: me.Team, kind: "consult", asker: me, about: me, question: question, context: extra}
	ch := svc.consultAsync(job)
	select {
	case a := <-ch:
		return svc.consulted(me, job, a, false), nil
	case <-time.After(svc.consultSync):
	}
	h.Go(func() {
		a := <-ch
		svc.consulted(me, job, a, true)
	})
	return mcpbus.Text("The advisor is still thinking. Its answer will come to you as a [Paddock review] message: carry on with what does not depend on it."), nil
}

// consulted hands the answer over: as the tool result, or (late) as a
// message to the asker. An objection is a notice in its conversation.
func (svc *Svc) consulted(me store.Session, job consultJob, a consultAnswer, late bool) mcpbus.Result {
	if a.Err != nil {
		text := "The advisor could not answer (" + a.Err.Error() + "): carry on with your own judgment."
		if late {
			svc.advNotice(me.ID, "error", text, a, job.question)
		}
		return mcpbus.Text(text)
	}
	if a.objects() {
		svc.advNotice(me.ID, "objected", "The advisor objected", a, job.question)
	}
	if late {
		svc.promptLate(me.ID, fmt.Sprintf("[Paddock review] The advisor's answer to your question %q:\n\n%s", team.FirstLine(job.question, 200), consultFormat(a)))
	}
	return mcpbus.Text(consultFormat(a))
}

// promptLate gives a session a message from Paddock (queued behind its
// turn). One the idle stop ended is resumed for it first; one the person
// stopped is left stopped.
func (svc *Svc) promptLate(id, text string) error {
	h := svc.h
	ctx := context.Background()
	req := agentd.PromptRequest{Text: text, Origin: agentd.OriginAdvisor}
	err := h.Manager().Prompt(ctx, id, req)
	if err != nil && strings.Contains(err.Error(), "is not running") {
		if meta, e := h.Manager().Session(id); e == nil && meta.Status == agentd.StatusStopped && meta.StopReason == agentd.StopIdle {
			if _, e := h.Manager().Resume(ctx, id); e == nil {
				err = h.Manager().Prompt(ctx, id, req)
			}
		}
	}
	if err != nil {
		if strings.Contains(err.Error(), "is not running") {
			// stopped by the person: not a fault of the Hub's
			h.Log().Info("advisor message: the session is not running", "session", id)
		} else {
			h.Log().Warn("advisor message", "session", id, "err", err)
		}
	}
	return err
}

// advNotice puts a notice line about the advisor in a conversation.
func (svc *Svc) advNotice(id, kind, message string, a consultAnswer, question string) {
	h := svc.h
	h.Manager().Publish(id, agentd.EventNotice, map[string]any{"message": message,
		"advisor": map[string]string{"kind": kind, "model": a.Model, "question": question, "answer": a.Text, "verdict": a.Verdict}})
}

// reviewGate runs the done review of a report: handled says the report
// was held (or will be decided later) and res is the tool result; else
// the report goes on, with mark (over the advisor's objection) when the
// reviews ran out.
func (svc *Svc) ReviewGate(me store.Session, in team.ReportIn) (res mcpbus.Result, handled bool, mark string) {
	h := svc.h
	summary := in.Summary
	rule, ok := svc.ruleFor(me) // review.go
	if !ok {
		return res, false, ""
	}
	g := gate{rule: rule, marker: team.ReviewMarker, who: "the reviewer"}
	var ch <-chan consultAnswer
	if rule.By == team.ByAdvisor {
		c, ok := h.AdvisorOf(me.Team)
		if !ok || c.Session == me.ID {
			return res, false, ""
		}
		g.who = "the advisor"
		job := consultJob{team: me.Team, kind: "review", asker: me, about: me,
			question: "Review this result against the task: is the task done, and done right? The agent reports it done with this summary:\n\n" +
				capText(strings.TrimSpace(summary), consultExtraMax) + "\n\nSay what must change before it is done, if anything, and end with the verdict line."}
		ch = svc.consultAsync(job)
	} else {
		out := make(chan consultAnswer, 1)
		h.Go(func() {
			out <- svc.ruleReview(h.Context(), me, rule, summary)
		})
		ch = out
	}
	select {
	case a := <-ch:
		return svc.reviewed(me, in, g, a, false)
	case <-time.After(svc.consultSync):
	}
	h.Go(func() {
		a := <-ch
		svc.reviewed(me, in, g, a, true)
	})
	return mcpbus.Text(fmt.Sprintf("Held while %s reviews your result. If it approves, your report goes through by itself; if not, its review comes to you as a %s message.", g.who, g.marker)), true, ""
}

// gate is a done review under way: the rule, and how its messages say who
// reviews.
type gate struct {
	rule   team.ReviewRule
	marker string // [Paddock review]
	who    string // the advisor, the reviewer
}

// Who is who with a capital.
func (g gate) Who() string { return strings.ToUpper(g.who[:1]) + g.who[1:] }

// reviewed acts on a review: approve (or no verdict, or no answer) lets
// the report through; revise holds it and gives the agent the review,
// until the rule's rounds run out. late: the agent's report call has
// returned already, so the report is made here.
func (svc *Svc) reviewed(me store.Session, in team.ReportIn, g gate, a consultAnswer, late bool) (mcpbus.Result, bool, string) {
	h := svc.h
	rounds := max(g.rule.Rounds, 1)
	through := func(mark, note string) (mcpbus.Result, bool, string) {
		h.UpdateAdvisorRecord(me.Team, func(r *team.AdvisorRecord) { delete(r.Rounds, me.ID); delete(r.Consults, me.ID) })
		if !late {
			return mcpbus.Text(note), false, mark
		}
		if _, err := h.DoReport(me, in, mark); err != nil {
			h.Log().Warn("report after review", "session", me.ID, "err", err)
		}
		kind := "approved"
		switch {
		case a.Err != nil:
			kind = "error"
		case mark != "":
			kind = "overruled"
		}
		if g.rule.By == team.ByAdvisor {
			svc.advNotice(me.ID, kind, note, a, "")
		} else {
			h.Manager().Publish(me.ID, agentd.EventNotice, map[string]string{"message": note})
		}
		return mcpbus.Result{}, true, mark
	}
	if a.Err != nil {
		return through("", g.Who()+" could not review it ("+a.Err.Error()+").")
	}
	held := h.AdvisorRecordOf(me.Team).Rounds[me.ID] + 1
	if g.rule.By != team.ByAdvisor {
		svc.ruleCard(me, g.rule, a, held, rounds) // review.go: the card in its conversation
	}
	if a.Verdict != "revise" {
		return through("", g.Who()+" reviewed it: approve.")
	}
	if held >= rounds {
		if g.rule.By == team.ByAdvisor {
			if !late {
				svc.advNotice(me.ID, "overruled", "Reported over the advisor's objection", a, "")
			}
			return through(overruledMark, fmt.Sprintf("The advisor still asks for changes after %d reviews; the report goes through marked as reported over its objection. Its last review:\n\n%s", held, consultFormat(a)))
		}
		if !late {
			h.Manager().Publish(me.ID, agentd.EventNotice, map[string]string{"message": fmt.Sprintf("The reviews stopped after %d rounds; the report went through over the reviewer's objection.", held)})
		}
		return through(overruledReviewMark, fmt.Sprintf("The reviewer still asks for changes after %d reviews, the most the rule allows; the report goes through marked as reported over its objection. Its last review:\n\n%s", held, team.FirstNonEmpty(a.Text, "(no findings)")))
	}
	h.UpdateAdvisorRecord(me.Team, func(r *team.AdvisorRecord) { r.Rounds[me.ID] = held })
	findings := consultFormat(a)
	if g.rule.By == team.ByAdvisor {
		svc.advNotice(me.ID, "held", "The advisor asked for changes", a, "")
	} else {
		findings = team.FirstNonEmpty(a.Text, "(no findings)")
	}
	text := fmt.Sprintf("%s Held: %s asked for changes before this is reported done (review %d of %d).\n\n%s\n\nRevise, then call report(status=\"done\") again.", g.marker, g.who, held, rounds, findings)
	if late {
		if err := svc.promptLate(me.ID, text); err != nil {
			mark := overruledReviewMark
			if g.rule.By == team.ByAdvisor {
				mark = overruledMark
			}
			return through(mark, "The requested changes could not be sent to the agent. The done report went through over the objection.")
		}
		return mcpbus.Result{}, true, ""
	}
	return mcpbus.Text(text), true, ""
}

// overruledMark is what a report made over the advisor's objection says.
const overruledMark = hubtext.OverruledAdvisor

// AskAdvisor is the person's question to a team's advisor, about the
// work of session (the team's lead when empty). It returns at once; the
// answer is a notice in session's conversation (and in the advisor's own).
func (svc *Svc) AskAdvisor(teamID, session, question string) error {
	h := svc.h
	if strings.TrimSpace(question) == "" {
		return team.BadRequest(errors.New("ask a question"))
	}
	if _, ok := h.AdvisorOf(teamID); !ok {
		return team.NotFound(errors.New("the team has no advisor"))
	}
	about := store.Session{}
	if session == "" {
		if t, err := h.Store().Team(teamID); err == nil {
			session = t.Lead
		}
	}
	if x, err := h.Store().Session(session); err == nil && x.Team == teamID && x.Kind == store.KindAgent {
		about = x
	} else if session != "" && err == nil && x.Kind != store.KindAdvisor {
		return team.BadRequest(fmt.Errorf("%s is not of this team", session))
	}
	job := consultJob{team: teamID, kind: "person", about: about, question: question}
	ch := svc.consultAsync(job)
	h.Go(func() {
		a := <-ch
		if about.ID == "" {
			return
		}
		if a.Err != nil {
			h.Manager().Publish(about.ID, agentd.EventNotice, map[string]string{"message": "The advisor could not answer: " + a.Err.Error()})
			return
		}
		svc.advNotice(about.ID, "answer", "The advisor answered", a, question)
	})
	return nil
}

// ---- adding, changing, removing ----

// AddAdvisor gives a running team an advisor.
func (svc *Svc) AddAdvisor(ctx context.Context, teamID string, spec team.AdvisorSpec) (team.TeamStatus, error) {
	h := svc.h
	t, err := h.Store().Team(teamID)
	if err != nil {
		return team.TeamStatus{}, team.NotFound(fmt.Errorf("no team %s", teamID))
	}
	if _, ok := h.AdvisorOf(teamID); ok {
		return team.TeamStatus{}, team.BadRequest(errors.New("the team has an advisor"))
	}
	lead, err := h.Store().Session(t.Lead)
	if err != nil {
		return team.TeamStatus{}, team.BadRequest(errors.New("the team has no lead"))
	}
	c, err := svc.StartAdvisor(ctx, teamID, lead, team.NewAdvisorConfig(spec))
	if err != nil {
		return team.TeamStatus{}, err
	}
	if err := h.PutAdvisor(teamID, &c); err != nil {
		return team.TeamStatus{}, err
	}
	svc.tellMembers(teamID, "[Paddock team] The person gave your team an advisor. "+team.AdvisorNote(c))
	h.TeamEvent(teamID, "advisor", map[string]string{"kind": "added", "session": c.Session})
	return h.TeamStatus(teamID)
}

// tellMembers puts note before each member's next message.
func (svc *Svc) tellMembers(teamID, note string) {
	h := svc.h
	if ms, err := h.Members(teamID); err == nil {
		for _, x := range ms {
			h.AddPrefix(x.ID, note)
		}
	}
}

// SetAdvisor changes a team's advisor: its switches, caps or model (an
// agent program of its own is a new advisor: remove it and add one).
func (svc *Svc) SetAdvisor(ctx context.Context, teamID string, spec team.AdvisorSpec) (team.TeamStatus, error) {
	h := svc.h
	c, ok := h.AdvisorOf(teamID)
	if !ok {
		return team.TeamStatus{}, team.NotFound(errors.New("the team has no advisor"))
	}
	if spec.Agent != "" && spec.Agent != c.Agent {
		return team.TeamStatus{}, team.BadRequest(errors.New("another agent program is another advisor: remove this one and add one"))
	}
	prev := c
	c.Apply(spec)
	if c.Model != prev.Model && c.Model != "" {
		if _, err := h.Manager().SetConfig(ctx, c.Session, agentd.ConfigSetRequest{ID: "model", Value: c.Model}); err != nil {
			return team.TeamStatus{}, err
		}
	}
	if err := h.PutAdvisor(teamID, &c); err != nil {
		return team.TeamStatus{}, err
	}
	if c.ReviewPlan != prev.ReviewPlan || c.ReviewDone != prev.ReviewDone || c.Cap != prev.Cap {
		svc.tellMembers(teamID, "[Paddock team] The person changed how your team's advisor works. "+team.AdvisorNote(c))
	}
	h.TeamEvent(teamID, "advisor", map[string]string{"kind": "changed", "session": c.Session})
	return h.TeamStatus(teamID)
}

// RemoveAdvisor ends a team's advisor: its conversation is stopped and
// deleted (restorable for a while, as any).
func (svc *Svc) RemoveAdvisor(ctx context.Context, teamID string) (team.TeamStatus, error) {
	h := svc.h
	c, ok := h.AdvisorOf(teamID)
	if !ok {
		return team.TeamStatus{}, team.NotFound(errors.New("the team has no advisor"))
	}
	svc.DropAdvisor(ctx, teamID, c)
	svc.tellMembers(teamID, "[Paddock team] The person removed your team's advisor: consult no longer works, and done reports are not reviewed.")
	h.TeamEvent(teamID, "advisor", map[string]string{"kind": "removed", "session": c.Session})
	return h.TeamStatus(teamID)
}

// dropAdvisor stops and deletes the advisor and forgets it.
func (svc *Svc) DropAdvisor(ctx context.Context, teamID string, c team.AdvisorConfig) {
	h := svc.h
	if meta, err := h.Manager().Session(c.Session); err == nil && agents.ProcessAlive(meta.Status) {
		_ = h.Manager().Stop(ctx, c.Session)
	}
	_ = h.Store().SoftDelete([]string{c.Session})
	_ = h.PutAdvisor(teamID, nil)
	_ = h.Store().DeleteKV(team.AdvisorKey + teamID)
}

// advisorRoutes are the advisor's endpoints:
//
//	POST   /v1/teams/{id}/advisor      AdvisorSpec: add one to a running team
//	PATCH  /v1/teams/{id}/advisor      AdvisorSpec: change its switches, caps, model
//	DELETE /v1/teams/{id}/advisor      remove it
//	POST   /v1/teams/{id}/advisor/ask  {question, session}: the person asks it
func (svc *Svc) advisorRoutes(mux *http.ServeMux) {
	h := svc.h
	mux.HandleFunc("POST /v1/teams/{id}/advisor", func(w http.ResponseWriter, r *http.Request) {
		var spec team.AdvisorSpec
		if !team.Decode(w, r, &spec) {
			return
		}
		v, err := h.AddAdvisor(context.WithoutCancel(r.Context()), r.PathValue("id"), spec)
		team.Reply(w, v, err)
	})
	mux.HandleFunc("PATCH /v1/teams/{id}/advisor", func(w http.ResponseWriter, r *http.Request) {
		var spec team.AdvisorSpec
		if !team.Decode(w, r, &spec) {
			return
		}
		v, err := svc.SetAdvisor(context.WithoutCancel(r.Context()), r.PathValue("id"), spec)
		team.Reply(w, v, err)
	})
	mux.HandleFunc("DELETE /v1/teams/{id}/advisor", func(w http.ResponseWriter, r *http.Request) {
		v, err := svc.RemoveAdvisor(context.WithoutCancel(r.Context()), r.PathValue("id"))
		team.Reply(w, v, err)
	})
	mux.HandleFunc("POST /v1/teams/{id}/advisor/ask", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Question string `json:"question"`
			Session  string `json:"session"`
		}
		if !team.Decode(w, r, &req) {
			return
		}
		team.Reply(w, map[string]bool{"ok": true}, svc.AskAdvisor(r.PathValue("id"), req.Session, req.Question))
	})
}
