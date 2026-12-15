package team

import (
	"encoding/json"
	"errors"
	"fmt"
	"paddock/internal/agents"
	"paddock/internal/store"
	"slices"
	"strings"
)

// The advisor and the review rules as the team's settings keep them, and
// what the agents are told of them. Starting the advisor, consulting it,
// reviews and the done gate are the advisor part's (internal/team/advisor,
// Advising).

// AdvisorName is the advisor's name in its team.
const AdvisorName = "Advisor"

const (
	AdvisorKey          = "advisor/" // + team: advisorRecord
	DefaultConsultCap   = 5
	DefaultReviewRounds = 2
	defaultRuleRound    = 2
)

// What a review looks at.
const (
	ReviewUncommitted = "uncommitted"
	ReviewBranch      = "branch"
	ReviewCommit      = "commit"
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

// Apply puts what spec sets on c.
func (c *AdvisorConfig) Apply(s AdvisorSpec) {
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

func NewAdvisorConfig(s AdvisorSpec) AdvisorConfig {
	c := AdvisorConfig{ReviewDone: true, Cap: DefaultConsultCap, Rounds: DefaultReviewRounds}
	c.Apply(s)
	return c
}

// AdvisorStatus is a team's advisor as the board shows it.
type AdvisorStatus struct {
	AdvisorConfig
	Status string `json:"status"`
	// State is agents.StateOf of its session (internal/agents).
	State agents.State `json:"state,omitempty"`
	// Consults is how many consultations it answered for the team (reviews
	// and the person's questions included); Used is how many each working
	// agent spent of its cap for its current task.
	Consults int            `json:"consults"`
	Used     map[string]int `json:"used,omitempty"`
}

// AdvisorRecord is what the Hub keeps of a team's advisor (kv).
type AdvisorRecord struct {
	Consults map[string]int `json:"consults,omitempty"` // asker → consultations this task
	Rounds   map[string]int `json:"rounds,omitempty"`   // asker → reviews that held its done report
	Total    int            `json:"total"`
}

func (h *Hub) AdvisorRecordOf(team string) AdvisorRecord {
	var r AdvisorRecord
	if v, err := h.db.GetKV(AdvisorKey + team); err == nil {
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

// UpdateAdvisorRecord changes a team's advisor record.
func (h *Hub) UpdateAdvisorRecord(team string, fn func(*AdvisorRecord)) AdvisorRecord {
	h.advRec.Lock()
	defer h.advRec.Unlock()
	r := h.AdvisorRecordOf(team)
	fn(&r)
	b, _ := json.Marshal(r)
	_ = h.db.PutKV(AdvisorKey+team, string(b))
	return r
}

// AdvisorOf is a team's advisor, when it has one.
func (h *Hub) AdvisorOf(team string) (AdvisorConfig, bool) {
	if team == "" {
		return AdvisorConfig{}, false
	}
	set := h.Settings(team)
	a := set.Advisor
	if a == nil || a.Session == "" {
		return AdvisorConfig{}, false
	}
	c := *a
	// Its done review is the team's rule by the advisor (advising.go, internal/team/advisor).
	c.ReviewDone = c.ReviewDone || slices.ContainsFunc(set.Reviews, func(r ReviewRule) bool { return r.Of == "" && r.By == ByAdvisor })
	return c, true
}

// PutAdvisor saves a team's advisor in its settings (nil: none). Its done
// review is kept as the team's review rule by the advisor (advising.go, internal/team/advisor).
func (h *Hub) PutAdvisor(team string, c *AdvisorConfig) error {
	return h.UpdateSettings(team, func(m map[string]json.RawMessage) {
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
	x, _ := h.db.Session(c.Session) // zero row when the store has none
	x.Kind = store.KindAdvisor
	meta := h.Meta(c.Session)
	st.Status = process(x, meta) // snapshot.go: live meta first, else the row
	if c.Session != "" {
		st.State = agents.StateOf(signals(x, meta, 0))
	}
	if meta != nil && st.Model == "" {
		st.Model = meta.Model
	}
	r := h.AdvisorRecordOf(team)
	st.Consults = r.Total
	if len(r.Consults) > 0 {
		st.Used = r.Consults
	}
	return st
}

// AdvisorNote is what a working agent of a team with an advisor is told
// (with its first prompt, or when one is added).
func AdvisorNote(c AdvisorConfig) string {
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
	return fmt.Sprintf("You are %q, the agent doing the task below in a Paddock team. ", me.Name) + busToolNames + " " + AdvisorNote(c) +
		" When you finish, call report(status=\"done\", summary=...)."
}

// withAdvisorNote adds the advisor note to a team brief (before its task)
// when the team has an advisor.
func (h *Hub) withAdvisorNote(team, prompt string) string {
	note := h.teamRuleNote(team) // a rule by an agent
	if c, ok := h.AdvisorOf(team); ok {
		note = strings.TrimSpace(AdvisorNote(c) + " " + note)
	}
	if note == "" {
		return prompt
	}
	if i := strings.Index(prompt, "\n\n## Task\n\n"); i >= 0 {
		return prompt[:i] + "\n" + note + prompt[i:]
	}
	return prompt + "\n\n" + note
}

// ReviewMarker starts every message Paddock gives an agent about a review.
const ReviewMarker = "[Paddock review]"

// ByAdvisor is a rule's reviewer when it is the team's advisor.
const ByAdvisor = "advisor"

// ReviewBy is who reviews: the agent itself ("self"), an agent of the team
// (its session id, or "advisor"), or a new reviewer of Agent on Model
// ({"agent", "model"}).
type ReviewBy struct {
	Self    bool
	Session string
	Agent   string
	Model   string
}

func (b *ReviewBy) UnmarshalJSON(raw []byte) error {
	*b = ReviewBy{}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		if s == "self" {
			b.Self = true
		} else {
			b.Session = s
		}
		return nil
	}
	var o struct {
		Agent string `json:"agent"`
		Model string `json:"model"`
	}
	if err := json.Unmarshal(raw, &o); err != nil {
		return errors.New(`by is "self", a session id or {"agent", "model"}`)
	}
	b.Agent, b.Model = o.Agent, o.Model
	return nil
}

func (b ReviewBy) MarshalJSON() ([]byte, error) {
	switch {
	case b.Self:
		return json.Marshal("self")
	case b.Session != "":
		return json.Marshal(b.Session)
	}
	return json.Marshal(map[string]string{"agent": b.Agent, "model": b.Model})
}

// ReviewRequest asks for one review of a conversation's changes.
type ReviewRequest struct {
	What   string   `json:"what,omitempty"`   // uncommitted (default), branch, commit
	Base   string   `json:"base,omitempty"`   // what=branch: the branch to compare with (default main)
	Commit string   `json:"commit,omitempty"` // what=commit
	By     ReviewBy `json:"by"`
	// Note is what the reviewer should look at besides the changes (an
	// automatic rule's words and what fired it).
	Note string `json:"note,omitempty"`
}

// ReviewStarted is what a review request answers at once.
type ReviewStarted struct {
	ID string `json:"id,omitempty"` // the review card's (another agent's review)
	// Reviewer is the session that reviews (the author itself for self).
	Reviewer string `json:"reviewer"`
	// Command is the program's own command sent (self), if any.
	Command string `json:"command,omitempty"`
}

// ReviewRule is "完成后由 X 审查，最多 N 轮" on a team's agent.
type ReviewRule struct {
	// Of is the agent it is on (a session id); "" is every working agent
	// of the team.
	Of string `json:"of,omitempty"`
	// By is the reviewer: "advisor", an agent's session id, or "" while
	// a reviewer of Agent on Model is still to be started (at the first
	// review; By is then its id).
	By     string `json:"by,omitempty"`
	Agent  string `json:"agent,omitempty"`
	Model  string `json:"model,omitempty"`
	Rounds int    `json:"rounds,omitempty"`
}

// ReviewRuleSpec sets a rule: by as a review request's (not "self").
type ReviewRuleSpec struct {
	By     ReviewBy `json:"by"`
	Rounds int      `json:"rounds,omitempty"`
}

func (s ReviewRuleSpec) Rule(of string) ReviewRule {
	r := ReviewRule{Of: of, By: s.By.Session, Agent: s.By.Agent, Model: s.By.Model, Rounds: s.Rounds}
	if r.Rounds <= 0 {
		r.Rounds = defaultRuleRound
	}
	return r
}

func readRules(m map[string]json.RawMessage) []ReviewRule {
	var rs []ReviewRule
	_ = json.Unmarshal(m["reviews"], &rs)
	return rs
}

func writeRules(m map[string]json.RawMessage, rs []ReviewRule) {
	if len(rs) == 0 {
		delete(m, "reviews")
		return
	}
	m["reviews"], _ = json.Marshal(rs)
}

// PutRule sets the rule on of ("" the whole team), replacing its own. A
// rule on one agent is kept on its seat (store.Seat), its reviewer as a
// seat too: both stay right across hand-offs. The team's rule is the
// team's (its settings).
func (h *Hub) PutRule(team string, r ReviewRule) error {
	if r.Of != "" {
		st, err := h.db.SeatOf(r.Of)
		if err != nil {
			return err
		}
		by := r.By
		if by != "" && by != ByAdvisor {
			if b, err := h.db.SeatOf(by); err == nil {
				by = b.ID
			}
		}
		_, err = h.db.UpdateSeat(st.ID, func(st *store.Seat) {
			st.Review = &store.SeatReview{By: by, Agent: r.Agent, Model: r.Model, Rounds: r.Rounds}
		})
		return err
	}
	return h.UpdateSettings(team, func(m map[string]json.RawMessage) {
		rs := slices.DeleteFunc(readRules(m), func(x ReviewRule) bool { return x.Of == r.Of })
		writeRules(m, append(rs, r))
	})
}

// DropRule takes the rule on of away.
func (h *Hub) DropRule(team, of string) error {
	if of != "" {
		st, err := h.db.SeatOf(of)
		if err != nil {
			return nil
		}
		_, err = h.db.UpdateSeat(st.ID, func(st *store.Seat) { st.Review = nil })
		return err
	}
	return h.UpdateSettings(team, func(m map[string]json.RawMessage) {
		writeRules(m, slices.DeleteFunc(readRules(m), func(x ReviewRule) bool { return x.Of == of }))
	})
}

// seatRules are the rules on a team's agents, kept on their seats, as
// rules on the conversations in those seats now.
func (h *Hub) seatRules(team string) []ReviewRule {
	seats, err := h.db.TeamSeats(team)
	if err != nil {
		return nil
	}
	var out []ReviewRule
	for _, st := range seats {
		if st.Review == nil {
			continue
		}
		by := st.Review.By
		if by != "" && by != ByAdvisor {
			if b, err := h.db.Seat(by); err == nil {
				by = b.Current
			}
		}
		out = append(out, ReviewRule{Of: st.Current, By: by, Agent: st.Review.Agent, Model: st.Review.Model, Rounds: st.Review.Rounds})
	}
	return out
}

// syncAdvisorRule makes the team-wide rule by the advisor follow the
// advisor's switch (on: the rule with its rounds; off: none) and keeps the
// switch itself off in the settings: the rule is what is kept. Called with
// the settings being written (putAdvisor).
func syncAdvisorRule(m map[string]json.RawMessage, c *AdvisorConfig) {
	rs := readRules(m)
	byAdv := func(x ReviewRule) bool { return x.By == ByAdvisor }
	switch {
	case c == nil:
		rs = slices.DeleteFunc(rs, byAdv)
	case c.ReviewDone:
		rounds := c.Rounds
		if rounds <= 0 {
			rounds = DefaultReviewRounds
		}
		if i := slices.IndexFunc(rs, func(x ReviewRule) bool { return x.Of == "" }); i >= 0 && rs[i].By == ByAdvisor {
			rs[i].Rounds = rounds
		} else if i < 0 {
			rs = append(rs, ReviewRule{By: ByAdvisor, Rounds: rounds})
		}
	default:
		rs = slices.DeleteFunc(rs, func(x ReviewRule) bool { return byAdv(x) && x.Of == "" })
	}
	writeRules(m, rs)
}

// MigrateReviews moves a team's advisor switch "Review the work before it
// is reported done", as older Hubs kept it, onto the rule. Idempotent.
func (h *Hub) MigrateReviews(team string) {
	a := h.Settings(team).Advisor
	if a == nil || !a.ReviewDone {
		return
	}
	c := *a
	if err := h.PutAdvisor(team, &c); err != nil {
		h.log.Warn("review rule migration", "team", team, "err", err)
	}
}

// ReviewRules are a team's rules: the team's own, and those on its
// agents' seats (the conversations there now); a reviewer handed off is
// the one in its seat now.
func (h *Hub) ReviewRules(team string) []ReviewRule {
	h.MigrateReviews(team)
	rs := h.Settings(team).Reviews
	for i, r := range rs {
		if r.By != "" && r.By != ByAdvisor {
			if cur := h.Current(r.By); cur != "" {
				rs[i].By = cur
			}
		}
	}
	return append(rs, h.seatRules(team)...)
}

// ReviewNote is what an agent with a rule is told.
func ReviewNote(by string, rounds int) string {
	return fmt.Sprintf("When you report done, %s reviews your changes first: if it asks for changes, the report is held and its findings come to you as a %s message; revise, then report done again (at most %d reviews).", by, ReviewMarker, rounds)
}

func (h *Hub) ReviewerName(team string, r ReviewRule) string {
	switch {
	case r.By == ByAdvisor:
		return "the team's advisor"
	case r.By != "":
		if x, err := h.db.Session(r.By); err == nil {
			return fmt.Sprintf("%q (%s)", Label(x), x.Agent)
		}
	}
	return "a reviewer (" + r.Agent + ")"
}

// teamRuleNote is the note of the team's rule for a brief, when the rule
// is by an agent (advisorNote says the advisor's).
func (h *Hub) teamRuleNote(team string) string {
	for _, r := range h.ReviewRules(team) {
		if r.Of == "" && r.By != ByAdvisor {
			return ReviewNote(h.ReviewerName(team, r), r.Rounds)
		}
	}
	return ""
}
