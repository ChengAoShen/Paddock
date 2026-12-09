package team

// The advisor (顾问): a standing, read-only agent session of a team that
// the team's working agents (a fast executor, a lead and its workers)
// consult at the moments that matter. A cheap, fast model does the work;
// a strong one, maybe of another vendor, advises it.
//
//   - It is an ordinary agentd session with Meta.Role "advisor" (store kind
//     "advisor"), of the team, under its lead, working in the lead's folder
//     with no worktree of its own and no `paddock` tools. agentd answers
//     each of its requests itself (decideAdvisor): reads inside that
//     folder go ahead, every edit, write, mode request or question is
//     refused, so it never changes anything and never waits on the person.
//   - It is never a teammate: not in list_teammates, not a delegate or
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
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"paddock/internal/agentcfg"
	"paddock/internal/agentd"
	"paddock/internal/mcpbus"
	"paddock/internal/store"
)

// AdvisorName is the advisor's name in its team.
const AdvisorName = "Advisor"

const (
	advisorKey          = "advisor/" // + team: advisorRecord
	defaultConsultCap   = 5
	defaultReviewRounds = 2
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
	consultSync = 45 * time.Second
	// consultTimeout is how long Paddock waits for an answer at all.
	consultTimeout = 15 * time.Minute
)

// AdvisorSpec asks for an advisor (a team's creation, adding one, changing
// it). Unset switches keep their defaults: the plan review off, the done
// review on.
type AdvisorSpec struct {
	Agent  string `json:"agent,omitempty"`
	Model  string `json:"model,omitempty"`
	Effort string `json:"effort,omitempty"`
	// ReviewPlan: "Review the plan before starting"; ReviewDone: "Review
	// the work before it is reported done".
	ReviewPlan *bool `json:"review_plan,omitempty"`
	ReviewDone *bool `json:"review_done,omitempty"`
	// Cap is the most consultations an agent has for a task (default 5);
	// Rounds the most reviews of a done report before it goes through
	// over the advisor's objection (default 2).
	Cap    int `json:"cap,omitempty"`
	Rounds int `json:"rounds,omitempty"`
}

// AdvisorConfig is a team's advisor as the team's settings keep it.
type AdvisorConfig struct {
	Agent      string `json:"agent"`
	Model      string `json:"model,omitempty"`
	Effort     string `json:"effort,omitempty"`
	ReviewPlan bool   `json:"review_plan"`
	ReviewDone bool   `json:"review_done"`
	Cap        int    `json:"cap"`
	Rounds     int    `json:"rounds"`
	// Session is its conversation.
	Session string `json:"session,omitempty"`
}

// apply puts what spec sets on c.
func (c *AdvisorConfig) apply(s AdvisorSpec) {
	if s.Agent != "" {
		c.Agent = s.Agent
	}
	if s.Model != "" {
		c.Model = s.Model
	}
	if s.Effort != "" {
		c.Effort = s.Effort
	}
	if s.ReviewPlan != nil {
		c.ReviewPlan = *s.ReviewPlan
	}
	if s.ReviewDone != nil {
		c.ReviewDone = *s.ReviewDone
	}
	if s.Cap > 0 {
		c.Cap = s.Cap
	}
	if s.Rounds > 0 {
		c.Rounds = s.Rounds
	}
}

func newAdvisorConfig(s AdvisorSpec) AdvisorConfig {
	c := AdvisorConfig{ReviewDone: true, Cap: defaultConsultCap, Rounds: defaultReviewRounds}
	c.apply(s)
	return c
}

// AdvisorStatus is a team's advisor as the board shows it.
type AdvisorStatus struct {
	AdvisorConfig
	Status string `json:"status"`
	// Consults is how many consultations it answered for the team (reviews
	// and the person's questions included); Used is how many each working
	// agent spent of its cap for its current task.
	Consults int            `json:"consults"`
	Used     map[string]int `json:"used,omitempty"`
}

// advisorRecord is what the Hub keeps of a team's advisor (kv).
type advisorRecord struct {
	Consults map[string]int `json:"consults,omitempty"` // asker → consultations this task
	Rounds   map[string]int `json:"rounds,omitempty"`   // asker → reviews that held its done report
	Total    int            `json:"total"`
}

func (h *Hub) advRecord(team string) advisorRecord {
	var r advisorRecord
	if v, err := h.db.GetKV(advisorKey + team); err == nil {
		_ = json.Unmarshal([]byte(v), &r)
	}
	if r.Consults == nil {
		r.Consults = map[string]int{}
	}
	if r.Rounds == nil {
		r.Rounds = map[string]int{}
	}
	return r
}

// advUpdate changes a team's advisor record.
func (h *Hub) advUpdate(team string, fn func(*advisorRecord)) advisorRecord {
	h.advRec.Lock()
	defer h.advRec.Unlock()
	r := h.advRecord(team)
	fn(&r)
	b, _ := json.Marshal(r)
	_ = h.db.PutKV(advisorKey+team, string(b))
	return r
}

// advisorOf is a team's advisor, when it has one.
func (h *Hub) advisorOf(team string) (AdvisorConfig, bool) {
	if team == "" {
		return AdvisorConfig{}, false
	}
	set := h.settings(team)
	a := set.Advisor
	if a == nil || a.Session == "" {
		return AdvisorConfig{}, false
	}
	c := *a
	// Its done review is the team's rule by the advisor (review.go).
	c.ReviewDone = c.ReviewDone || slices.ContainsFunc(set.Reviews, func(r ReviewRule) bool { return r.Of == "" && r.By == ByAdvisor })
	return c, true
}

// putAdvisor saves a team's advisor in its settings (nil: none). Its done
// review is kept as the team's review rule by the advisor (review.go).
func (h *Hub) putAdvisor(team string, c *AdvisorConfig) error {
	return h.updateSettings(team, func(m map[string]json.RawMessage) {
		syncAdvisorRule(m, c)
		if c == nil {
			delete(m, "advisor")
		} else {
			kept := *c
			kept.ReviewDone = false
			b, _ := json.Marshal(kept)
			m["advisor"] = b
		}
	})
}

func (h *Hub) advisorStatus(team string, c AdvisorConfig) *AdvisorStatus {
	st := &AdvisorStatus{AdvisorConfig: c}
	if meta, err := h.m.Session(c.Session); err == nil {
		st.Status = meta.Status
		if st.Model == "" {
			st.Model = meta.Model
		}
	} else if x, err := h.db.Session(c.Session); err == nil {
		st.Status = x.Status
	}
	r := h.advRecord(team)
	st.Consults = r.Total
	if len(r.Consults) > 0 {
		st.Used = r.Consults
	}
	return st
}

// advisorModel is the model an advisor of agent runs by default: the
// strongest its program offers (agentcfg.StrongestModel), else the
// program's own default ("").
func (h *Hub) advisorModel(agent string) string {
	if a, ok := findAgent(h.m.Agents(), agent); ok && a.Reported != nil {
		var ids []string
		for _, v := range a.Reported.Models {
			ids = append(ids, v.Value)
		}
		return agentcfg.StrongestModel(ids)
	}
	return ""
}

// startAdvisor starts the advisor of team beside its lead.
func (h *Hub) startAdvisor(ctx context.Context, team string, lead store.Session, c AdvisorConfig) (AdvisorConfig, error) {
	leadMeta, err := h.m.Session(lead.ID)
	if err != nil {
		return c, fmt.Errorf("the lead: %w", err)
	}
	if c.Agent == "" {
		c.Agent = lead.Agent
	}
	if _, ok := findAgent(h.m.Agents(), c.Agent); !ok && agentd.IsLocalNode(leadMeta.Node) {
		return c, fmt.Errorf("unknown agent %q (available: %s)", c.Agent, h.agentList())
	}
	if c.Model == "" {
		c.Model = h.advisorModel(c.Agent)
	}
	task := ""
	if t, err := h.db.Team(team); err == nil {
		if tk, err := h.db.Task(t.Task); err == nil {
			task = tk.Description
		}
	}
	set := h.settings(team)
	create := agentd.CreateRequest{Agent: c.Agent, Model: c.Model, Effort: c.Effort, Dir: leadMeta.Dir, Node: firstNonEmpty(leadMeta.Node, "local"),
		Role: agentd.RoleAdvisor, Mode: agentd.ModePlan, Title: AdvisorName,
		Settings: &agentcfg.Settings{Instructions: advisorBrief()}}
	// Through the pool unless the team bypasses Paddock's gateway: it may
	// then run on another vendor's account than the executor.
	if set.Direct {
		create.Follow(false, "")
	} else {
		create.Follow(true, "")
	}
	row, _, err := h.spawn(ctx, spawnReq{create: create,
		row: store.Session{Team: team, Parent: lead.ID, Role: "advisor", Name: AdvisorName, Origin: "advisor", NameSource: store.NameSystem,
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

// advisorNote is what a working agent of a team with an advisor is told
// (with its first prompt, or when one is added).
func advisorNote(c AdvisorConfig) string {
	var b strings.Builder
	fmt.Fprintf(&b, "This team has an advisor: a strong model that reads your work and never changes anything. Call consult(question, context?) before substantive work on a non-trivial task, before an irreversible step (deleting, migrating, pushing, publishing), and when you are stuck twice on the same thing; Paddock shows it your task, your changes and your last messages. If it says do not proceed, stop and rethink. You have at most %d consultations for a task.", c.Cap)
	if c.ReviewPlan {
		b.WriteString(" Before you change any file, write a short plan and consult the advisor on it; follow its advice.")
	}
	if c.ReviewDone {
		b.WriteString(" When you report done, the advisor reviews the result first: if it asks for changes, the report is held and you get its review; revise, then report done again.")
	}
	return b.String()
}

// executorPrompt is the brief of a team's one agent when the team has an
// advisor (the executor_advisor template; a single agent given one).
func executorPrompt(me store.Session, c AdvisorConfig) string {
	return fmt.Sprintf("You are %q, the agent doing the task below in a Paddock team. ", me.Name) + busToolNames + " " + advisorNote(c) +
		" When you finish, call report(status=\"done\", summary=...)."
}

// withAdvisorNote adds the advisor note to a team brief (before its task)
// when the team has an advisor.
func (h *Hub) withAdvisorNote(team, prompt string) string {
	note := h.teamRuleNote(team) // review.go: a rule by an agent
	if c, ok := h.advisorOf(team); ok {
		note = strings.TrimSpace(advisorNote(c) + " " + note)
	}
	if note == "" {
		return prompt
	}
	if i := strings.Index(prompt, "\n\n## Task\n\n"); i >= 0 {
		return prompt[:i] + "\n" + note + prompt[i:]
	}
	return prompt + "\n\n" + note
}

// ---- consulting ----

// consultJob is one consultation of a team's advisor.
type consultJob struct {
	team     string
	kind     string        // consult, review or person
	asker    store.Session // the working agent that asks (none for the person)
	about    store.Session // whose work it is about
	question string
	context  string
}

// consultAnswer is the advisor's answer.
type consultAnswer struct {
	Text    string // without the verdict line
	Model   string
	Verdict string // approve, revise or "" (none given)
	Err     error
}

// objects says whether the answer stops the asker: a review's revise, or
// a plain "do not proceed".
func (a consultAnswer) objects() bool {
	if a.Verdict != "" {
		return a.Verdict == "revise"
	}
	l := strings.ToLower(a.Text)
	return strings.Contains(l, "do not proceed") || strings.Contains(l, "don't proceed") || strings.Contains(a.Text, "不要继续")
}

func (h *Hub) advLock(team string) *sync.Mutex {
	v, _ := h.adv.LoadOrStore(team, &sync.Mutex{})
	return v.(*sync.Mutex)
}

func consultToken() string {
	var b [5]byte
	_, _ = rand.Read(b[:])
	return "c-" + hex.EncodeToString(b[:])
}

// consultAsync runs a consultation in the background.
func (h *Hub) consultAsync(job consultJob) <-chan consultAnswer {
	ch := make(chan consultAnswer, 1)
	h.bg.Add(1)
	go func() {
		defer h.bg.Done()
		ch <- h.consultNow(h.ctx, job)
	}()
	return ch
}

// consultNow puts one consultation to the team's advisor and waits for its
// answer: one at a time per advisor, the others queue behind it.
func (h *Hub) consultNow(ctx context.Context, job consultJob) consultAnswer {
	mu := h.advLock(job.team)
	mu.Lock()
	defer mu.Unlock()
	c, ok := h.advisorOf(job.team)
	if !ok {
		return consultAnswer{Err: errors.New("the team has no advisor")}
	}
	meta, err := h.m.Session(c.Session)
	if err != nil {
		return consultAnswer{Err: errors.New("the advisor's conversation is gone")}
	}
	if !live(meta.Status) {
		if meta, err = h.m.Resume(ctx, c.Session); err != nil {
			return consultAnswer{Err: fmt.Errorf("the advisor could not start: %w", err)}
		}
	}
	model := firstNonEmpty(meta.Model, c.Model, meta.Agent)
	token := consultToken()
	if err := h.m.Prompt(ctx, c.Session, agentd.PromptRequest{Text: h.consultMessage(job, token)}); err != nil {
		return consultAnswer{Model: model, Err: err}
	}
	text, err := h.awaitAnswer(ctx, c.Session, token)
	if m, e := h.m.Session(c.Session); e == nil && m.Model != "" {
		model = m.Model
	}
	h.advUpdate(job.team, func(r *advisorRecord) { r.Total++ })
	ans := consultAnswer{Model: model, Err: err}
	ans.Text, ans.Verdict = splitVerdict(text)
	h.teamEvent(job.team, "advisor", map[string]string{"kind": job.kind, "session": job.asker.ID, "verdict": ans.Verdict})
	return ans
}

// awaitAnswer waits for the turn that answers the consultation marked
// token and returns what the advisor said in it.
func (h *Hub) awaitAnswer(ctx context.Context, id, token string) (string, error) {
	deadline := time.NewTimer(consultTimeout)
	defer deadline.Stop()
	tick := time.NewTicker(200 * time.Millisecond)
	defer tick.Stop()
	idle := 0
	for {
		h.Flush()
		if hist, err := h.db.History(id); err == nil {
			turn := -1
			for _, m := range hist {
				if m.Role == "user" && strings.Contains(m.Text(), token) {
					turn = m.Turn
				}
			}
			if turn >= 0 {
				var parts []string
				done, failed := false, ""
				for _, m := range hist {
					if m.Role != "assistant" || m.Turn != turn {
						continue
					}
					if t := strings.TrimSpace(m.Text()); t != "" {
						parts = append(parts, t)
					}
					if m.StopReason != "" {
						done = true
						if r, ok := strings.CutPrefix(m.StopReason, "error: "); ok {
							failed = r
						}
					}
				}
				// A turn that said nothing stores no message: the session
				// idle twice in a row after the question ends it too.
				if meta, err := h.m.Session(id); err == nil && meta.Status == agentd.StatusIdle && len(meta.Queue) == 0 {
					idle++
				} else {
					idle = 0
				}
				if done || idle >= 3 {
					// A failed turn (an upstream error, out of allowance) is
					// no answer, whatever text it left; nor is an upstream
					// error the program wrote as its reply.
					text := strings.Join(parts, "\n\n")
					if failed != "" {
						return "", errors.New(failed)
					}
					if upstreamError(text) {
						return "", errors.New(firstLine(text, 300))
					}
					return text, nil
				}
			}
		}
		if meta, err := h.m.Session(id); err == nil && (meta.Status == agentd.StatusError || meta.Status == agentd.StatusExited || meta.Status == agentd.StatusStopped) {
			return "", fmt.Errorf("the advisor stopped (%s)", firstNonEmpty(meta.Error, meta.Status))
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-deadline.C:
			return "", errors.New("the advisor did not answer in time")
		case <-tick.C:
		}
	}
}

// upstreamErrRe is how the programs write an upstream failure as their
// whole reply: Claude Code's "API Error: 529 …", Codex's "stream error: …"
// or "unexpected status 429 …".
var upstreamErrRe = regexp.MustCompile(`(?i)^(api error\b|stream error\b|unexpected status \d{3}\b|request failed\b)`)

// upstreamError: the reply is only an upstream error (short, one
// paragraph, in the programs' form), not an answer.
func upstreamError(text string) bool {
	text = strings.TrimSpace(text)
	return text != "" && len(text) < 2000 && !strings.Contains(text, "\n\n") && upstreamErrRe.MatchString(text)
}

var verdictRe = regexp.MustCompile(`(?i)^[\s>*_` + "`" + `]*verdict\s*[:：]\s*[*_` + "`" + `]*\s*(approve|revise)\b`)

// splitVerdict takes the verdict line (the last "VERDICT: approve|revise"
// line) out of an answer.
func splitVerdict(text string) (string, string) {
	lines := strings.Split(strings.TrimRight(text, "\n "), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if m := verdictRe.FindStringSubmatch(lines[i]); m != nil {
			rest := append(append([]string{}, lines[:i]...), lines[i+1:]...)
			return strings.TrimSpace(strings.Join(rest, "\n")), strings.ToLower(m[1])
		}
	}
	return strings.TrimSpace(text), ""
}

// consultMessage is what the advisor is given: who asks, the task, what
// Paddock sees of the work, and the question last.
func (h *Hub) consultMessage(job consultJob, token string) string {
	var b strings.Builder
	who := "The person supervising the team"
	if job.asker.ID != "" {
		who = fmt.Sprintf("%q (%s)", label(job.asker), describe(job.asker))
	}
	switch job.kind {
	case "review":
		fmt.Fprintf(&b, "[Paddock review] %s — %s reports its task done; Paddock asks you to review the result first.\n", token, who)
	default:
		fmt.Fprintf(&b, "[Paddock review] %s — %s asks for your advice.\n", token, who)
	}
	about := job.about
	if about.ID == "" {
		about = job.asker
	}
	task := about.TaskText
	if task == "" && job.team != "" {
		if t, err := h.db.Team(job.team); err == nil {
			if tk, err := h.db.Task(t.Task); err == nil {
				task = firstNonEmpty(tk.Description, tk.Title)
			}
		}
	}
	if task != "" {
		b.WriteString("\n## The task\n\n" + capText(task, consultTaskMax) + "\n")
	}
	if about.ID != "" {
		name := label(about)
		b.WriteString("\n## What Paddock sees of " + name + "'s work\n")
		if stat, diff := h.workDiff(about.ID); stat != "" {
			b.WriteString("\n### Changes so far\n\n" + stat + "\n")
			if diff != "" {
				b.WriteString("\n```diff\n" + diff + "\n```\n")
			}
		} else {
			b.WriteString("\nNo changes to its files yet.\n")
		}
		if plan := h.planOf(about.ID); plan != "" {
			b.WriteString("\n### Its plan\n\n" + plan)
		}
		if talk := h.lastTalk(about.ID); talk != "" {
			b.WriteString("\n### Its last messages\n\n" + talk + "\n")
		}
	}
	if strings.TrimSpace(job.context) != "" {
		b.WriteString("\n## Context it gives\n\n" + capText(strings.TrimSpace(job.context), consultExtraMax) + "\n")
	}
	b.WriteString("\n## Question\n\n" + strings.TrimSpace(job.question))
	return b.String()
}

func capText(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return strings.ToValidUTF8(s[:n], "") + "\n[…cut: " + fmt.Sprint(len(s)-n) + " more characters]"
}

// workDiff is a session's changes since its first checkpoint: a stat
// (files, lines added and removed) and the patch, capped.
func (h *Hub) workDiff(id string) (stat, diff string) {
	cps, err := h.m.Checkpoints(id)
	if err != nil || len(cps) == 0 {
		return "", ""
	}
	d, err := h.m.Diff(id, cps[0].N)
	if err != nil || strings.TrimSpace(d) == "" {
		return "", ""
	}
	return statLines(diffStat(d)), capText(strings.TrimRight(d, "\n"), consultDiffMax)
}

// statLines sums up a diff's changes: "2 file(s), +14 −3" and a line per
// file.
func statLines(files []FileChange) string {
	add, del := 0, 0
	for _, f := range files {
		add, del = add+f.Added, del+f.Removed
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%d file(s), +%d −%d", len(files), add, del)
	for i, f := range files {
		if i == 40 {
			fmt.Fprintf(&b, "\n… %d more", len(files)-i)
			break
		}
		fmt.Fprintf(&b, "\n- %s +%d −%d", f.Path, f.Added, f.Removed)
	}
	return b.String()
}

// planOf is the session's last plan (its agent's todo list), if it has one.
func (h *Hub) planOf(id string) string {
	evs := h.readLog(id)
	for i := len(evs) - 1; i >= 0; i-- {
		if evs[i].Kind != agentd.EventUpdate {
			continue
		}
		var n struct {
			Update struct {
				Kind    string `json:"sessionUpdate"`
				Entries []struct {
					Content string `json:"content"`
					Status  string `json:"status"`
				} `json:"entries"`
			} `json:"update"`
		}
		if json.Unmarshal(evs[i].Data, &n) != nil || n.Update.Kind != "plan" {
			continue
		}
		var b strings.Builder
		for _, e := range n.Update.Entries {
			mark := " "
			switch e.Status {
			case "completed":
				mark = "x"
			case "in_progress":
				mark = "~"
			}
			fmt.Fprintf(&b, "- [%s] %s\n", mark, e.Content)
		}
		return capText(b.String(), consultExtraMax)
	}
	return ""
}

// lastTalk is the session's last few messages, the turn in progress too.
func (h *Hub) lastTalk(id string) string {
	all, _ := h.mainSoFar(id)
	// Its team brief is Paddock's own words and its task is given apart.
	var hist []store.Message
	for _, m := range all {
		if m.Role == "user" && strings.HasPrefix(m.Text(), "You are \"") && strings.Contains(m.Text(), "\n\n## Task\n\n") {
			continue
		}
		hist = append(hist, m)
	}
	if len(hist) > consultTalkMsgs {
		hist = hist[len(hist)-consultTalkMsgs:]
	}
	if len(hist) == 0 {
		return ""
	}
	return Transcript(hist, consultTalkMax)
}

// ---- the tool, the gate, the person ----

// consultFormat is a consultation's answer as the asker's tool result: the
// first line names the advisor's model (the app reads it).
func consultFormat(a consultAnswer) string {
	s := "Advisor (" + firstNonEmpty(a.Model, "advisor") + "):\n\n" + firstNonEmpty(a.Text, "(no answer)")
	if a.Verdict != "" {
		s += "\n\nVERDICT: " + a.Verdict
	}
	return s
}

// consult is the consult tool: one consultation for a working agent.
func (h *Hub) consult(me store.Session, question, extra string) (mcpbus.Result, error) {
	if strings.TrimSpace(question) == "" {
		return mcpbus.Errorf("ask a question"), nil
	}
	c, ok := h.advisorOf(me.Team)
	if !ok {
		return mcpbus.Text("Your team has no advisor: carry on with your own judgment."), nil
	}
	if c.Session == me.ID {
		return mcpbus.Errorf("the advisor does not consult itself"), nil
	}
	if used := h.advRecord(me.Team).Consults[me.ID]; used >= c.Cap {
		return mcpbus.Text(fmt.Sprintf("You have consulted the advisor %d times for this task, the team's limit: carry on with your own judgment.", used)), nil
	}
	h.advUpdate(me.Team, func(r *advisorRecord) { r.Consults[me.ID]++ })
	job := consultJob{team: me.Team, kind: "consult", asker: me, about: me, question: question, context: extra}
	ch := h.consultAsync(job)
	select {
	case a := <-ch:
		return h.consulted(me, job, a, false), nil
	case <-time.After(consultSync):
	}
	h.bg.Add(1)
	go func() {
		defer h.bg.Done()
		a := <-ch
		h.consulted(me, job, a, true)
	}()
	return mcpbus.Text("The advisor is still thinking. Its answer will come to you as a [Paddock review] message: carry on with what does not depend on it."), nil
}

// consulted hands the answer over: as the tool result, or (late) as a
// message to the asker. An objection is a notice in its conversation.
func (h *Hub) consulted(me store.Session, job consultJob, a consultAnswer, late bool) mcpbus.Result {
	if a.Err != nil {
		text := "The advisor could not answer (" + a.Err.Error() + "): carry on with your own judgment."
		if late {
			h.promptLate(me.ID, "[Paddock review] "+text)
		}
		return mcpbus.Text(text)
	}
	if a.objects() {
		h.advNotice(me.ID, "objected", "The advisor objected", a, job.question)
	}
	if late {
		h.promptLate(me.ID, fmt.Sprintf("[Paddock review] The advisor's answer to your question %q:\n\n%s", firstLine(job.question, 200), consultFormat(a)))
	}
	return mcpbus.Text(consultFormat(a))
}

// promptLate gives a session a message from Paddock (queued behind its
// turn).
func (h *Hub) promptLate(id, text string) {
	if err := h.m.Prompt(context.Background(), id, agentd.PromptRequest{Text: text}); err != nil {
		h.log.Warn("advisor message", "session", id, "err", err)
	}
}

// advNotice puts a notice line about the advisor in a conversation.
func (h *Hub) advNotice(id, kind, message string, a consultAnswer, question string) {
	h.m.Publish(id, agentd.EventNotice, map[string]any{"message": message,
		"advisor": map[string]string{"kind": kind, "model": a.Model, "question": question, "answer": a.Text, "verdict": a.Verdict}})
}

// reviewGate runs the done review of a report: handled says the report
// was held (or will be decided later) and res is the tool result; else
// the report goes on, with mark (over the advisor's objection) when the
// reviews ran out.
func (h *Hub) reviewGate(me store.Session, summary string) (res mcpbus.Result, handled bool, mark string) {
	rule, ok := h.ruleFor(me) // review.go
	if !ok {
		return res, false, ""
	}
	g := gate{rule: rule, marker: ReviewMarker, who: "the reviewer"}
	var ch <-chan consultAnswer
	if rule.By == ByAdvisor {
		c, ok := h.advisorOf(me.Team)
		if !ok || c.Session == me.ID {
			return res, false, ""
		}
		g.who = "the advisor"
		job := consultJob{team: me.Team, kind: "review", asker: me, about: me,
			question: "Review this result against the task: is the task done, and done right? The agent reports it done with this summary:\n\n" +
				capText(strings.TrimSpace(summary), consultExtraMax) + "\n\nSay what must change before it is done, if anything, and end with the verdict line."}
		ch = h.consultAsync(job)
	} else {
		out := make(chan consultAnswer, 1)
		h.bg.Add(1)
		go func() {
			defer h.bg.Done()
			out <- h.ruleReview(h.ctx, me, rule, summary)
		}()
		ch = out
	}
	select {
	case a := <-ch:
		return h.reviewed(me, summary, g, a, false)
	case <-time.After(consultSync):
	}
	h.bg.Add(1)
	go func() {
		defer h.bg.Done()
		a := <-ch
		h.reviewed(me, summary, g, a, true)
	}()
	return mcpbus.Text(fmt.Sprintf("Held while %s reviews your result. If it approves, your report goes through by itself; if not, its review comes to you as a %s message.", g.who, g.marker)), true, ""
}

// gate is a done review under way: the rule, and how its messages say who
// reviews.
type gate struct {
	rule   ReviewRule
	marker string // [Paddock review]
	who    string // the advisor, the reviewer
}

// Who is who with a capital.
func (g gate) Who() string { return strings.ToUpper(g.who[:1]) + g.who[1:] }

// reviewed acts on a review: approve (or no verdict, or no answer) lets
// the report through; revise holds it and gives the agent the review,
// until the rule's rounds run out. late: the agent's report call has
// returned already, so the report is made here.
func (h *Hub) reviewed(me store.Session, summary string, g gate, a consultAnswer, late bool) (mcpbus.Result, bool, string) {
	rounds := max(g.rule.Rounds, 1)
	through := func(mark, note string) (mcpbus.Result, bool, string) {
		h.advUpdate(me.Team, func(r *advisorRecord) { delete(r.Rounds, me.ID); delete(r.Consults, me.ID) })
		if !late {
			return mcpbus.Text(note), false, mark
		}
		if _, err := h.doReport(me, "done", summary, mark); err != nil {
			h.log.Warn("report after review", "session", me.ID, "err", err)
		}
		h.promptLate(me.ID, g.marker+" "+note+" Your done report went through.")
		return mcpbus.Result{}, true, mark
	}
	if a.Err != nil {
		return through("", g.Who()+" could not review it ("+a.Err.Error()+").")
	}
	held := h.advRecord(me.Team).Rounds[me.ID] + 1
	if g.rule.By != ByAdvisor {
		h.ruleCard(me, g.rule, a, held, rounds) // review.go: the card in its conversation
	}
	if a.Verdict != "revise" {
		return through("", g.Who()+" reviewed it: approve.")
	}
	if held >= rounds {
		if g.rule.By == ByAdvisor {
			h.advNotice(me.ID, "overruled", "Reported over the advisor's objection", a, "")
			return through(overruledMark, fmt.Sprintf("The advisor still asks for changes after %d reviews; the report goes through marked as reported over its objection. Its last review:\n\n%s", held, consultFormat(a)))
		}
		h.m.Publish(me.ID, agentd.EventNotice, map[string]string{"message": fmt.Sprintf("The reviews stopped after %d rounds; the report went through over the reviewer's objection.", held)})
		return through(overruledReviewMark, fmt.Sprintf("The reviewer still asks for changes after %d reviews, the most the rule allows; the report goes through marked as reported over its objection. Its last review:\n\n%s", held, firstNonEmpty(a.Text, "(no findings)")))
	}
	h.advUpdate(me.Team, func(r *advisorRecord) { r.Rounds[me.ID] = held })
	findings := consultFormat(a)
	if g.rule.By == ByAdvisor {
		h.advNotice(me.ID, "held", "The advisor asked for changes", a, "")
	} else {
		findings = firstNonEmpty(a.Text, "(no findings)")
	}
	text := fmt.Sprintf("%s Held: %s asked for changes before this is reported done (review %d of %d).\n\n%s\n\nRevise, then call report(status=\"done\") again.", g.marker, g.who, held, rounds, findings)
	if late {
		h.promptLate(me.ID, text)
		return mcpbus.Result{}, true, ""
	}
	return mcpbus.Text(text), true, ""
}

// overruledMark is what a report made over the advisor's objection says.
const overruledMark = "reported over the advisor's objection"

// AskAdvisor is the person's question to a team's advisor, about the
// work of session (the team's lead when empty). It returns at once; the
// answer is a notice in session's conversation (and in the advisor's own).
func (h *Hub) AskAdvisor(team, session, question string) error {
	if strings.TrimSpace(question) == "" {
		return badRequest(errors.New("ask a question"))
	}
	if _, ok := h.advisorOf(team); !ok {
		return notFound(errors.New("the team has no advisor"))
	}
	about := store.Session{}
	if session == "" {
		if t, err := h.db.Team(team); err == nil {
			session = t.Lead
		}
	}
	if x, err := h.db.Session(session); err == nil && x.Team == team && x.Kind == store.KindAgent {
		about = x
	} else if session != "" && err == nil && x.Kind != store.KindAdvisor {
		return badRequest(fmt.Errorf("%s is not of this team", session))
	}
	job := consultJob{team: team, kind: "person", about: about, question: question}
	ch := h.consultAsync(job)
	h.bg.Add(1)
	go func() {
		defer h.bg.Done()
		a := <-ch
		if about.ID == "" {
			return
		}
		if a.Err != nil {
			h.m.Publish(about.ID, agentd.EventNotice, map[string]string{"message": "The advisor could not answer: " + a.Err.Error()})
			return
		}
		h.advNotice(about.ID, "answer", "The advisor answered", a, question)
	}()
	return nil
}

// ---- adding, changing, removing ----

// AddAdvisor gives a running team an advisor.
func (h *Hub) AddAdvisor(ctx context.Context, team string, spec AdvisorSpec) (TeamStatus, error) {
	t, err := h.db.Team(team)
	if err != nil {
		return TeamStatus{}, notFound(fmt.Errorf("no team %s", team))
	}
	if _, ok := h.advisorOf(team); ok {
		return TeamStatus{}, badRequest(errors.New("the team has an advisor"))
	}
	lead, err := h.db.Session(t.Lead)
	if err != nil {
		return TeamStatus{}, badRequest(errors.New("the team has no lead"))
	}
	c, err := h.startAdvisor(ctx, team, lead, newAdvisorConfig(spec))
	if err != nil {
		return TeamStatus{}, err
	}
	if err := h.putAdvisor(team, &c); err != nil {
		return TeamStatus{}, err
	}
	if ms, err := h.members(team); err == nil {
		for _, x := range ms {
			h.addPrefix(x.ID, "[Paddock team] The person gave your team an advisor. "+advisorNote(c))
		}
	}
	h.teamEvent(team, "advisor", map[string]string{"kind": "added", "session": c.Session})
	return h.TeamStatus(team)
}

// SetAdvisor changes a team's advisor: its switches, caps or model (an
// agent program of its own is a new advisor: remove it and add one).
func (h *Hub) SetAdvisor(ctx context.Context, team string, spec AdvisorSpec) (TeamStatus, error) {
	c, ok := h.advisorOf(team)
	if !ok {
		return TeamStatus{}, notFound(errors.New("the team has no advisor"))
	}
	if spec.Agent != "" && spec.Agent != c.Agent {
		return TeamStatus{}, badRequest(errors.New("another agent program is another advisor: remove this one and add one"))
	}
	prev := c
	c.apply(spec)
	if c.Model != prev.Model && c.Model != "" {
		if _, err := h.m.SetConfig(ctx, c.Session, agentd.ConfigSetRequest{ID: "model", Value: c.Model}); err != nil {
			return TeamStatus{}, err
		}
	}
	if err := h.putAdvisor(team, &c); err != nil {
		return TeamStatus{}, err
	}
	if c.ReviewPlan != prev.ReviewPlan || c.ReviewDone != prev.ReviewDone || c.Cap != prev.Cap {
		if ms, err := h.members(team); err == nil {
			for _, x := range ms {
				h.addPrefix(x.ID, "[Paddock team] The person changed how your team's advisor works. "+advisorNote(c))
			}
		}
	}
	h.teamEvent(team, "advisor", map[string]string{"kind": "changed", "session": c.Session})
	return h.TeamStatus(team)
}

// RemoveAdvisor ends a team's advisor: its conversation is stopped and
// deleted (restorable for a while, as any).
func (h *Hub) RemoveAdvisor(ctx context.Context, team string) (TeamStatus, error) {
	c, ok := h.advisorOf(team)
	if !ok {
		return TeamStatus{}, notFound(errors.New("the team has no advisor"))
	}
	h.dropAdvisor(ctx, team, c)
	if ms, err := h.members(team); err == nil {
		for _, x := range ms {
			h.addPrefix(x.ID, "[Paddock team] The person removed your team's advisor: consult no longer works, and done reports are not reviewed.")
		}
	}
	h.teamEvent(team, "advisor", map[string]string{"kind": "removed", "session": c.Session})
	return h.TeamStatus(team)
}

// dropAdvisor stops and deletes the advisor and forgets it.
func (h *Hub) dropAdvisor(ctx context.Context, team string, c AdvisorConfig) {
	if meta, err := h.m.Session(c.Session); err == nil && live(meta.Status) {
		_ = h.m.Stop(ctx, c.Session)
	}
	_ = h.db.SoftDelete([]string{c.Session})
	_ = h.putAdvisor(team, nil)
	_ = h.db.DeleteKV(advisorKey + team)
}

// advisorRoutes are the advisor's endpoints:
//
//	POST   /v1/teams/{id}/advisor      AdvisorSpec: add one to a running team
//	PATCH  /v1/teams/{id}/advisor      AdvisorSpec: change its switches, caps, model
//	DELETE /v1/teams/{id}/advisor      remove it
//	POST   /v1/teams/{id}/advisor/ask  {question, session}: the person asks it
func (h *Hub) advisorRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/teams/{id}/advisor", func(w http.ResponseWriter, r *http.Request) {
		var spec AdvisorSpec
		if !decode(w, r, &spec) {
			return
		}
		v, err := h.AddAdvisor(context.WithoutCancel(r.Context()), r.PathValue("id"), spec)
		reply(w, v, err)
	})
	mux.HandleFunc("PATCH /v1/teams/{id}/advisor", func(w http.ResponseWriter, r *http.Request) {
		var spec AdvisorSpec
		if !decode(w, r, &spec) {
			return
		}
		v, err := h.SetAdvisor(context.WithoutCancel(r.Context()), r.PathValue("id"), spec)
		reply(w, v, err)
	})
	mux.HandleFunc("DELETE /v1/teams/{id}/advisor", func(w http.ResponseWriter, r *http.Request) {
		v, err := h.RemoveAdvisor(context.WithoutCancel(r.Context()), r.PathValue("id"))
		reply(w, v, err)
	})
	mux.HandleFunc("POST /v1/teams/{id}/advisor/ask", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Question string `json:"question"`
			Session  string `json:"session"`
		}
		if !decode(w, r, &req) {
			return
		}
		reply(w, map[string]bool{"ok": true}, h.AskAdvisor(r.PathValue("id"), req.Session, req.Question))
	})
}
