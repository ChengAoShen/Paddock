package secretary

// The Secretary's goals (秘书总控, 0.0.22). The person hands the Secretary
// Bot a goal (from its chat, the Overview's Secretary widget, or 交给秘书 on
// a project or a task); the Secretary keeps it as a record and drives it:
// it plans the work, proposes the teams and agents for it (propose_work's
// team and delegate steps: control.go), follows their reports and
// tells the person how the goal stands. A goal is a record only: keeping
// it changes no work, so the Secretary keeps its own (track_goal) without
// a confirm; every action on the work is a proposal the person confirms,
// or one a standing grant of theirs covers.
//
//	GET   /v1/secretary/goals        []SecretaryGoal (also in GET /v1/secretary)
//	POST  /v1/secretary/goals        GoalInput: the person gives the Secretary a goal
//	PATCH /v1/secretary/goals/{id}   GoalPatch: the person marks it done, drops or reopens it

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"paddock/internal/team"
	"slices"
	"strings"
	"time"

	"paddock/internal/mcpbus"
	"paddock/internal/store"
)

const goalsKey = "secretary/goals"

// Goal states (SecretaryGoal.Status).
const (
	GoalActive  = "active"
	GoalMet     = "done"
	GoalDropped = "dropped"
)

// Who gave a goal (SecretaryGoal.By).
const (
	GoalByPerson    = "person"
	GoalBySecretary = "secretary"
)

// How a goal stands against its deadline (SecretaryGoal.Risk).
const (
	GoalRiskSoon = "soon" // little time left and the work is not done
	GoalRiskLate = "late" // the deadline passed
)

// SecretaryGoal is one goal the Secretary drives.
type SecretaryGoal struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	// Check is how to tell it is met (words, or a command), if any.
	Check    string    `json:"check,omitempty"`
	Deadline time.Time `json:"deadline,omitzero"`
	// Project is the project it is in (an id; ProjectName its name).
	Project     string `json:"project,omitempty"`
	ProjectName string `json:"project_name,omitempty"`
	// Status is GoalActive, GoalMet or GoalDropped; By who gave it.
	Status string `json:"status"`
	By     string `json:"by"`
	// Work are the teams and agents working on it.
	Work []GoalWork `json:"work"`
	// Update is the Secretary's last word on it, at Updated.
	Update  string    `json:"update,omitempty"`
	Updated time.Time `json:"updated"`
	Created time.Time `json:"created"`
	// Risk is how it stands against its deadline ("" fine or none).
	Risk string `json:"risk,omitempty"`
}

// GoalWork is a team or an agent working on a goal. Status, Report and
// Summary are filled in as it is read: the agent's state and its task's
// last report.
type GoalWork struct {
	Session string `json:"session,omitempty"`
	Team    string `json:"team,omitempty"`
	Name    string `json:"name,omitempty"`
	// TaskID is its task's id ("t12"), when it has one.
	TaskID  string `json:"task_id,omitempty"`
	Status  string `json:"status,omitempty"`
	Report  string `json:"report,omitempty"`
	Summary string `json:"summary,omitempty"`
	// Reported is when its report came.
	Reported time.Time `json:"reported,omitzero"`
}

// GoalInput is a goal the person gives (POST /v1/secretary/goals): a
// title, a check, a deadline (RFC 3339), and where it comes from: a
// project, or a board task or a conversation (交给秘书), whose team or
// agent then works on it already.
type GoalInput struct {
	Title    string    `json:"title"`
	Check    string    `json:"check,omitempty"`
	Deadline time.Time `json:"deadline,omitzero"`
	Project  string    `json:"project,omitempty"`
	Task     string    `json:"task,omitempty"`
	Session  string    `json:"session,omitempty"`
}

// GoalPatch is the person's change to a goal: its status (done, dropped,
// active again), title, check or deadline (ClearDeadline drops it).
type GoalPatch struct {
	Status        string     `json:"status,omitempty"`
	Title         string     `json:"title,omitempty"`
	Check         *string    `json:"check,omitempty"`
	Deadline      *time.Time `json:"deadline,omitempty"`
	ClearDeadline bool       `json:"clear_deadline,omitempty"`
}

// goalsRaw are the goals as kept, oldest first.
func (svc *Svc) goalsRaw() []SecretaryGoal {
	out := []SecretaryGoal{}
	if v, err := svc.h.Store().GetKV(goalsKey); err == nil {
		_ = json.Unmarshal([]byte(v), &out)
	}
	return out
}

// updateGoals changes the goals under one lock.
func (svc *Svc) updateGoals(f func(list []SecretaryGoal) ([]SecretaryGoal, error)) error {
	svc.gmu.Lock()
	defer svc.gmu.Unlock()
	list, err := f(svc.goalsRaw())
	if err != nil {
		return err
	}
	// The done and dropped ones go after 30 days; at most 100 are kept.
	cut := time.Now().Add(-30 * 24 * time.Hour)
	list = slices.DeleteFunc(list, func(g SecretaryGoal) bool { return g.Status != GoalActive && g.Updated.Before(cut) })
	if len(list) > 100 {
		list = list[len(list)-100:]
	}
	b, _ := json.Marshal(list)
	return svc.h.Store().PutKV(goalsKey, string(b))
}

// Goals are the goals with their work as it now is, the active first,
// then the newest.
func (svc *Svc) Goals() []SecretaryGoal {
	list := svc.goalsRaw()
	now := time.Now()
	for i := range list {
		svc.fillGoal(&list[i], now)
	}
	slices.SortStableFunc(list, func(a, b SecretaryGoal) int {
		if (a.Status == GoalActive) != (b.Status == GoalActive) {
			if a.Status == GoalActive {
				return -1
			}
			return 1
		}
		return b.Created.Compare(a.Created)
	})
	return list
}

// goal is one goal as it now is.
func (svc *Svc) goal(id string) (SecretaryGoal, bool) {
	for _, g := range svc.Goals() {
		if g.ID == id {
			return g, true
		}
	}
	return SecretaryGoal{}, false
}

// fillGoal reads the state of a goal's work and its risk.
func (svc *Svc) fillGoal(g *SecretaryGoal, now time.Time) {
	g.ProjectName = svc.projectName(g.Project)
	if g.Work == nil {
		g.Work = []GoalWork{}
	}
	done := len(g.Work) > 0
	for i := range g.Work {
		w := &g.Work[i]
		if w.Session == "" {
			done = false
			continue
		}
		x, err := svc.h.Store().Session(w.Session)
		if err != nil {
			w.Status, done = "gone", false
			continue
		}
		w.Name = team.FirstNonEmpty(x.Name, x.Title, w.Name, x.ID)
		w.Status = svc.h.LiveStatus(x)
		var d store.Delegation
		if n, ok := team.ParseTaskRef(w.TaskID); ok {
			d, err = svc.h.Store().Delegation(n)
		} else {
			var ds []store.Delegation
			ds, err = svc.h.Store().Delegations(store.DelegationQuery{Session: w.Session, Limit: 1})
			if err == nil && len(ds) > 0 {
				d = ds[0]
			} else if err == nil {
				err = store.ErrNotFound
			}
		}
		if err == nil {
			w.Report, w.Summary, w.Reported = d.Status, team.Clip(d.Summary, 300), d.Reported
			if w.TaskID == "" {
				w.TaskID = team.TaskRef(d.ID)
			}
		}
		if w.Report != "done" {
			done = false
		}
	}
	g.Risk = ""
	if g.Status != GoalActive || g.Deadline.IsZero() {
		return
	}
	switch left := g.Deadline.Sub(now); {
	case left <= 0:
		g.Risk = GoalRiskLate
	case done:
	case left < 2*time.Hour || left < g.Deadline.Sub(g.Created)/4:
		g.Risk = GoalRiskSoon
	}
}

// AddGoal keeps a goal the person gave. The Secretary must be on: it is
// the one who drives it. A goal from a task or a conversation (交给秘书)
// has their team or agent on it already.
func (svc *Svc) AddGoal(in GoalInput) (SecretaryGoal, error) {
	if !svc.secRecord().Enabled {
		return SecretaryGoal{}, team.Conflict(errSecretaryOff)
	}
	g := SecretaryGoal{ID: store.NewID("sg_"), Title: team.Clip(strings.TrimSpace(in.Title), 300), Check: team.Clip(strings.TrimSpace(in.Check), 500),
		Deadline: in.Deadline.UTC(), Status: GoalActive, By: GoalByPerson, Work: []GoalWork{}, Created: time.Now().UTC()}
	g.Updated = g.Created
	if in.Deadline.IsZero() {
		g.Deadline = time.Time{}
	}
	if p, err := svc.resolveProject(in.Project); err != nil {
		return g, team.BadRequest(err)
	} else {
		g.Project = p
	}
	if t := strings.TrimSpace(in.Task); t != "" {
		teamID, err := svc.h.TeamOfTask(t)
		if err != nil {
			return g, team.BadRequest(fmt.Errorf("no task %s", t))
		}
		tm, err := svc.h.Store().Team(teamID)
		if err != nil {
			return g, team.BadRequest(err)
		}
		g.Work = append(g.Work, GoalWork{Team: tm.ID, Session: tm.Lead, Name: team.FirstNonEmpty(tm.Name, tm.ID)})
		if task, err := svc.h.Store().Task(tm.TaskID()); err == nil {
			g.Title = cmp.Or(g.Title, task.Title)
			g.Project = cmp.Or(g.Project, task.Project)
		}
	}
	if s := strings.TrimSpace(in.Session); s != "" {
		x, err := svc.h.Store().Session(s)
		if err != nil {
			return g, team.BadRequest(fmt.Errorf("no conversation %s", s))
		}
		g.Work = append(g.Work, GoalWork{Session: x.ID, Team: x.Team, Name: team.FirstNonEmpty(x.Name, x.Title, x.ID)})
		g.Title = cmp.Or(g.Title, x.Title)
		if g.Project == "" {
			g.Project = svc.h.ProjectOf(x)
		}
	}
	if g.Title == "" {
		return g, team.BadRequest(errors.New("say what the goal is"))
	}
	if err := svc.updateGoals(func(list []SecretaryGoal) ([]SecretaryGoal, error) { return append(list, g), nil }); err != nil {
		return g, err
	}
	go svc.briefOnce(time.Now()) // a goal given is news at once
	out, _ := svc.goal(g.ID)
	return out, nil
}

// PatchGoal is the person's change to a goal.
func (svc *Svc) PatchGoal(id string, p GoalPatch) (SecretaryGoal, error) {
	err := svc.updateGoals(func(list []SecretaryGoal) ([]SecretaryGoal, error) {
		i := slices.IndexFunc(list, func(g SecretaryGoal) bool { return g.ID == id })
		if i < 0 {
			return nil, team.NotFound(fmt.Errorf("no goal %s", id))
		}
		g := &list[i]
		switch p.Status {
		case "":
		case GoalActive, GoalMet, GoalDropped:
			g.Status = p.Status
		default:
			return nil, team.BadRequest(fmt.Errorf("status is active, done or dropped, not %q", p.Status))
		}
		if t := strings.TrimSpace(p.Title); t != "" {
			g.Title = team.Clip(t, 300)
		}
		if p.Check != nil {
			g.Check = team.Clip(strings.TrimSpace(*p.Check), 500)
		}
		if p.Deadline != nil {
			g.Deadline = p.Deadline.UTC()
		}
		if p.ClearDeadline {
			g.Deadline = time.Time{}
		}
		g.Updated = time.Now().UTC()
		return list, nil
	})
	if err != nil {
		return SecretaryGoal{}, err
	}
	g, _ := svc.goal(id)
	return g, nil
}

// linkGoal puts work on a goal (a confirmed proposal's team or agent).
func (svc *Svc) linkGoal(id string, w GoalWork) {
	if id == "" {
		return
	}
	_ = svc.updateGoals(func(list []SecretaryGoal) ([]SecretaryGoal, error) {
		for i := range list {
			if list[i].ID != id {
				continue
			}
			g := &list[i]
			j := slices.IndexFunc(g.Work, func(x GoalWork) bool {
				return w.Session != "" && x.Session == w.Session || w.Session == "" && w.Team != "" && x.Team == w.Team
			})
			if j >= 0 {
				g.Work[j].TaskID = cmp.Or(w.TaskID, g.Work[j].TaskID)
				g.Work[j].Team = cmp.Or(w.Team, g.Work[j].Team)
			} else {
				g.Work = append(g.Work, w)
			}
			g.Updated = time.Now().UTC()
		}
		return list, nil
	})
}

// goalPrint is a goal's state as a proposal for it sees it: a proposal
// for a goal since done or dropped is stale.
func (svc *Svc) goalPrint(id string) string {
	if id == "" {
		return ""
	}
	for _, g := range svc.goalsRaw() {
		if g.ID == id {
			return g.Status
		}
	}
	return "gone"
}

// ---- the Secretary's tools ----

// goalArgs are list_goals' and track_goal's arguments.
type goalArgs struct {
	ID       string   `json:"id"`
	Title    string   `json:"title"`
	Check    *string  `json:"check"`
	Deadline string   `json:"deadline"`
	TZ       string   `json:"tz"`
	Project  string   `json:"project"`
	Status   string   `json:"status"`
	Update   string   `json:"update"`
	Work     []string `json:"work"`
	All      bool     `json:"all"`
}

var secGoalTools = map[string]bool{"list_goals": true, "track_goal": true}

func (svc *Svc) secGoalCall(me store.Session, tool string, args json.RawMessage) (mcpbus.Result, error) {
	var a goalArgs
	if len(args) > 0 {
		if err := json.Unmarshal(args, &a); err != nil {
			return mcpbus.Errorf("bad arguments: %v", err), nil
		}
	}
	if tool == "list_goals" {
		var out []SecretaryGoal
		for _, g := range svc.Goals() {
			if a.All || g.Status == GoalActive {
				out = append(out, g)
			}
		}
		return team.JSONResult(map[string]any{"goals": out, "my_time_zone": svc.myZone(), "now": time.Now().In(svc.loc()).Format("2006-01-02 15:04")}), nil
	}
	return svc.trackGoal(me.ID, a)
}

func (svc *Svc) loc() *time.Location {
	if l, err := time.LoadLocation(svc.myZone()); err == nil {
		return l
	}
	return time.UTC
}

// trackGoal keeps a goal the person gave in the chat (no id), or the
// Secretary's word on one (id): its update, its status (active or done;
// only the person drops one), its check or deadline, and the agents on
// it.
func (svc *Svc) trackGoal(self string, a goalArgs) (mcpbus.Result, error) {
	var deadline *time.Time
	if d := strings.TrimSpace(a.Deadline); d != "" {
		tz := a.TZ
		_, loc, err := svc.zoneOf(&tz)
		if err != nil {
			return mcpbus.Errorf("%v", err), nil
		}
		t, err := time.ParseInLocation("2006-01-02 15:04", d, loc)
		if err != nil {
			return mcpbus.Errorf("deadline is YYYY-MM-DD HH:MM in tz (default the person's time zone)"), nil
		}
		t = t.UTC()
		deadline = &t
	}
	switch a.Status {
	case "", GoalActive, GoalMet:
	case GoalDropped:
		return mcpbus.Errorf("refused: only the person drops a goal; say why under 需要你"), nil
	default:
		return mcpbus.Errorf("status is active or done"), nil
	}
	project := ""
	if a.Project != "" {
		p, err := svc.resolveProject(a.Project)
		if err != nil {
			return mcpbus.Errorf("%v", err), nil
		}
		project = p
	}
	var work []GoalWork
	for _, w := range a.Work {
		x, err := svc.secTarget(self, w)
		if err != nil {
			return mcpbus.Errorf("work: %v", err), nil
		}
		work = append(work, GoalWork{Session: x.ID, Team: x.Team, Name: team.FirstNonEmpty(x.Name, x.Title, x.ID)})
	}
	now := time.Now().UTC()
	if strings.TrimSpace(a.ID) == "" {
		title := team.Clip(strings.TrimSpace(a.Title), 300)
		if title == "" {
			return mcpbus.Errorf("a new goal needs a title (what the person wants done)"), nil
		}
		g := SecretaryGoal{ID: store.NewID("sg_"), Title: title, Project: project, Status: GoalActive, By: GoalBySecretary,
			Work: append([]GoalWork{}, work...), Update: team.Clip(a.Update, 500), Created: now, Updated: now}
		if a.Check != nil {
			g.Check = team.Clip(strings.TrimSpace(*a.Check), 500)
		}
		if deadline != nil {
			g.Deadline = *deadline
		}
		if err := svc.updateGoals(func(list []SecretaryGoal) ([]SecretaryGoal, error) { return append(list, g), nil }); err != nil {
			return mcpbus.Result{}, err
		}
		return mcpbus.Text(fmt.Sprintf("goal %s kept: the person sees it on the report page and the Overview. Plan the work and propose it (propose_work with a team or delegate step, and goal=%q).", g.ID, g.ID)), nil
	}
	err := svc.updateGoals(func(list []SecretaryGoal) ([]SecretaryGoal, error) {
		i := slices.IndexFunc(list, func(g SecretaryGoal) bool { return g.ID == strings.TrimSpace(a.ID) })
		if i < 0 {
			return nil, fmt.Errorf("no goal %q (see list_goals)", a.ID)
		}
		g := &list[i]
		if g.Status == GoalDropped {
			return nil, errors.New("the person dropped this goal")
		}
		if t := strings.TrimSpace(a.Title); t != "" {
			g.Title = team.Clip(t, 300)
		}
		if a.Check != nil {
			g.Check = team.Clip(strings.TrimSpace(*a.Check), 500)
		}
		if deadline != nil {
			g.Deadline = *deadline
		}
		if project != "" {
			g.Project = project
		}
		if a.Status != "" {
			g.Status = a.Status
		}
		if u := strings.TrimSpace(a.Update); u != "" {
			g.Update = team.Clip(u, 500)
		}
		for _, w := range work {
			if !slices.ContainsFunc(g.Work, func(x GoalWork) bool { return x.Session == w.Session }) {
				g.Work = append(g.Work, w)
			}
		}
		g.Updated = now
		return list, nil
	})
	if err != nil {
		return mcpbus.Errorf("%v", err), nil
	}
	return mcpbus.Text("goal " + strings.TrimSpace(a.ID) + " updated"), nil
}

// ---- the brief ----

// goalLine is a goal in a few words: its deadline and time left, its
// risk, and each team or agent with its last report.
func (svc *Svc) goalLine(g SecretaryGoal, now time.Time) string {
	var b strings.Builder
	fmt.Fprintf(&b, "goal %s %q", g.ID, g.Title)
	if g.ProjectName != "" {
		b.WriteString(" in " + g.ProjectName)
	}
	if !g.Deadline.IsZero() {
		left := g.Deadline.Sub(now)
		fmt.Fprintf(&b, ", deadline %s", g.Deadline.In(svc.loc()).Format("2006-01-02 15:04"))
		if left > 0 {
			fmt.Fprintf(&b, " (%s left)", roundLeft(left))
		}
	}
	switch g.Risk {
	case GoalRiskLate:
		b.WriteString(", PAST ITS DEADLINE")
	case GoalRiskSoon:
		b.WriteString(", AT RISK: little time left")
	}
	if g.Check != "" {
		b.WriteString("; met when: " + team.Clip(g.Check, 160))
	}
	if len(g.Work) == 0 {
		b.WriteString("; nobody works on it yet")
	}
	for _, w := range g.Work {
		fmt.Fprintf(&b, "; %s (%s) is %s", w.Name, w.Session, w.Status)
		if w.Report != "" {
			fmt.Fprintf(&b, ", reported %s", w.Report)
			if w.Summary != "" {
				b.WriteString(": " + team.Clip(team.FirstLine(w.Summary, 140), 140))
			}
		}
	}
	return b.String()
}

func roundLeft(d time.Duration) string {
	switch {
	case d >= 48*time.Hour:
		return fmt.Sprintf("%dd", int(d.Hours()/24))
	case d >= time.Hour:
		return fmt.Sprintf("%dh", int(d.Hours()))
	}
	return fmt.Sprintf("%dm", max(int(d.Minutes()), 1))
}

// goalItems are a brief's news on the goals: a goal given, a report from
// work on one, a goal that falls behind its deadline. Each is keyed so it
// is news once.
func (svc *Svc) goalItems(now time.Time) []briefItem {
	var out []briefItem
	for _, g := range svc.Goals() {
		if g.Status != GoalActive {
			continue
		}
		if len(g.Work) == 0 {
			out = append(out, briefItem{key: "g:" + g.ID + ":new", goal: true, urgent: g.By == GoalByPerson,
				line: fmt.Sprintf("the person gave you goal %s %q: plan it; pick programs and models (quotas); propose the work (propose_work with a team or delegate step, and goal=%s).", g.ID, g.Title, g.ID)})
		}
		for _, w := range g.Work {
			if w.Report == "" || w.Report == "working" {
				continue
			}
			h := sha256.Sum256([]byte(w.Summary))
			hint := hintFor(team.AttentionItem{SubKind: w.Report})
			if w.Report == "done" {
				hint = "→ check it against the goal; if it meets it, mark the goal done (track_goal), else propose what is still to do."
			} else if w.Report == "blocked" {
				hint = hintBlocked
			}
			out = append(out, briefItem{key: fmt.Sprintf("g:%s:w:%s:%s:%s", g.ID, w.Session, w.Report, hex.EncodeToString(h[:6])), goal: true,
				line: fmt.Sprintf("goal %s: %s (%s) reported %s (task %s): %s %s", g.ID, w.Name, w.Session, w.Report, w.TaskID, team.Clip(w.Summary, 200), hint)})
		}
		if g.Risk != "" {
			out = append(out, briefItem{key: "g:" + g.ID + ":risk:" + g.Risk, goal: true,
				line: fmt.Sprintf("goal %s %q is %s. %s", g.ID, g.Title, map[string]string{GoalRiskSoon: "at risk of missing its deadline", GoalRiskLate: "past its deadline"}[g.Risk], hintDeadline)})
		}
	}
	return out
}

// goalsText is the brief's first part: every active goal as it stands.
func (svc *Svc) goalsText(now time.Time) string {
	var lines []string
	for _, g := range svc.Goals() {
		if g.Status == GoalActive {
			lines = append(lines, "- "+svc.goalLine(g, now))
		}
	}
	if len(lines) == 0 {
		return ""
	}
	return "Goals you drive (progress and risks first):\n" + strings.Join(lines, "\n") + "\n"
}

// ---- API ----

func (svc *Svc) goalRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/secretary/goals", func(w http.ResponseWriter, r *http.Request) {
		team.Reply(w, svc.Goals(), nil)
	})
	mux.HandleFunc("POST /v1/secretary/goals", func(w http.ResponseWriter, r *http.Request) {
		var in GoalInput
		if !team.Decode(w, r, &in) {
			return
		}
		g, err := svc.AddGoal(in)
		team.Reply(w, g, err)
	})
	mux.HandleFunc("PATCH /v1/secretary/goals/{id}", func(w http.ResponseWriter, r *http.Request) {
		var p GoalPatch
		if !team.Decode(w, r, &p) {
			return
		}
		g, err := svc.PatchGoal(r.PathValue("id"), p)
		team.Reply(w, g, err)
	})
}
