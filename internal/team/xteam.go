package team

import (
	"fmt"
	"net/http"
	"path/filepath"
	"sort"
	"strings"

	"paddock/internal/mcpbus"
	"paddock/internal/store"
)

// Cross-team messaging (0.0.22, docs/权限与通讯.md §三):
// an agent may write with send_message to an agent of another team or
// project, given by its session id or as "project/name" (or
// "task/name"); a bare name means a teammate only. list_agents with all
// lists them. It is a message only: delegate, answer_approval and
// dismiss stay inside the team. The message reads as from
// "<task>·<name>" (or "<project>·<name>"), so its recipient sees which
// team it came from, and is told to reply to the sender's session id.
//
// A project may turn it off (ProjectSettings.AllowOtherTeams false): its
// agents then neither take messages from other teams nor send any.
//
//	GET|PUT /v1/projects/{id}/settings   ProjectSettings

// located is an agent session with where it works.
type located struct {
	store.Session
	Project, ProjectName string
	Task, TaskTitle      string
}

// display is the agent's name as others see it: its name, else its
// conversation's title, else its program.
func (l located) display() string {
	return clip(FirstNonEmpty(l.Name, l.Title, l.Agent, l.ID), 30)
}

// where is its task's title, else its project's name.
func (l located) where() string { return clip(FirstNonEmpty(l.TaskTitle, l.ProjectName), 30) }

// label is how a message from it reads to an agent of another team:
// "<task>·<name>", or "<project>·<name>" for an agent in no task.
func (l located) label() string {
	if w := l.where(); w != "" {
		return w + "·" + l.display()
	}
	return l.display()
}

// agents are the agent sessions on the lists (not handed off), each with
// its project and task.
func (h *Hub) agents() []located {
	ss, err := h.db.Sessions()
	if err != nil {
		return nil
	}
	projOf, _ := h.db.SessionProjects()
	pname := map[string]string{}
	ps, _ := h.db.Projects()
	for _, p := range ps {
		pname[p.ID] = p.Name
	}
	type tt struct{ id, title, project string }
	tasks := map[string]tt{}
	taskOf := func(team string) tt {
		if v, ok := tasks[team]; ok {
			return v
		}
		var v tt
		if t, err := h.db.Team(team); err == nil {
			v.id = t.TaskID()
			if task, err := h.db.Task(t.TaskID()); err == nil {
				v.title, v.project = task.Title, task.Project
			}
		}
		tasks[team] = v
		return v
	}
	var out []located
	for _, x := range ss {
		if x.Kind != store.KindAgent || x.Status == "handed_off" {
			continue
		}
		l := located{Session: x, Project: projOf[x.ID]}
		if x.Team != "" {
			t := taskOf(x.Team)
			l.Task, l.TaskTitle = t.id, t.title
			if l.Project == "" {
				l.Project = t.project
			}
		}
		if l.Project == "" {
			l.Project = projectByFolder(ps, x.Repo, x.Dir)
		}
		l.ProjectName = pname[l.Project]
		out = append(out, l)
	}
	return out
}

// locate is one agent session with where it works.
func (h *Hub) locate(id string) (located, bool) {
	for _, l := range h.agents() {
		if l.ID == id {
			return l, true
		}
	}
	return located{}, false
}

// sameTeam: a and b are in one team.
func sameTeam(a, b store.Session) bool { return a.Team != "" && a.Team == b.Team }

// resolveAgent finds the recipients of a message from an agent: in its
// team first (resolve: "you", "*", a teammate's name, role or id), then
// an agent of another team by session id or "project/name" ("task/name",
// "·" works as the "/"). cross is set when the recipient is not a
// teammate; err says why it may not go there (the project turned it off).
func (h *Hub) resolveAgent(me store.Session, to string) (recips []string, target string, cross *located, err error) {
	t := strings.TrimSpace(strings.TrimPrefix(to, "@"))
	recips, target, err = h.resolve(me, to)
	if err == nil || t == "" || isEveryone(t) || strings.Contains(err.Error(), "several teammates") {
		return recips, target, nil, err
	}
	l, ferr := h.findOther(me, t)
	if ferr != nil {
		if len(splitAddr(t)) > 0 || h.isAgentID(t) {
			return nil, "", nil, ferr
		}
		return nil, "", nil, err // a bare name: no teammate by it
	}
	if sameTeam(l.Session, me) {
		return []string{l.ID}, l.ID, nil, nil
	}
	if why := h.crossTeamRefused(me, l); why != "" {
		return nil, "", nil, fmt.Errorf("%s", why)
	}
	return []string{l.ID}, l.ID, &l, nil
}

func (h *Hub) isAgentID(t string) bool {
	x, err := h.db.Session(t)
	return err == nil && x.Kind == store.KindAgent
}

// findOther finds one agent session other than me by session id or
// "place/name", where place is its project's or task's name or id.
func (h *Hub) findOther(me store.Session, t string) (located, error) {
	all := h.agents()
	for _, l := range all {
		if l.ID == t && l.ID != me.ID {
			return l, nil
		}
	}
	splits := splitAddr(t)
	if len(splits) == 0 {
		return located{}, fmt.Errorf("no agent %q: an agent of another team is written to by its session id or \"project/name\" (list_agents with all)", t)
	}
	// A project, task or name may itself hold a "/" or "·": every split
	// is tried, and one that finds a single agent wins over the others.
	var hits []located
	for _, s := range splits {
		got := s.matches(all, me.ID)
		if len(got) == 1 {
			return got[0], nil
		}
		if hits == nil && len(got) > 1 {
			hits = got
		}
	}
	if len(hits) == 0 {
		return located{}, fmt.Errorf("no agent %q: use a session id or \"project/name\" from list_agents (all: true)", t)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%q matches %d agents; use a session id:", t, len(hits))
	for _, l := range hits {
		fmt.Fprintf(&b, "\n- %s · %s · %s (%s)", FirstNonEmpty(l.ProjectName, "-"), FirstNonEmpty(l.TaskTitle, "-"), l.display(), l.ID)
	}
	return located{}, fmt.Errorf("%s", b.String())
}

// addr is one way to read an address: a place (a project's or task's name
// or id) and an agent's name in it.
type addr struct{ place, name string }

// matches are the agents of all but me that addr names.
func (a addr) matches(all []located, me string) []located {
	nameIs := func(l located) bool {
		return strings.EqualFold(l.Name, a.name) || l.Name == "" && strings.EqualFold(strings.TrimSpace(l.Title), a.name) ||
			strings.EqualFold(l.display(), a.name) || strings.EqualFold(l.Role, a.name)
	}
	placeIs := func(l located) bool {
		return strings.EqualFold(l.Project, a.place) || strings.EqualFold(l.ProjectName, a.place) ||
			strings.EqualFold(l.Task, a.place) || strings.EqualFold(strings.TrimSpace(l.TaskTitle), a.place) || strings.EqualFold(l.where(), a.place)
	}
	var out []located
	for _, l := range all {
		if l.ID != me && placeIs(l) && nameIs(l) {
			out = append(out, l)
		}
	}
	return out
}

// splitAddr lists the ways to split "project/name" or "task·name": at
// each "/" or "·", from the first on, with both sides non-empty.
func splitAddr(t string) []addr {
	var out []addr
	for i, r := range t {
		if r != '/' && r != '·' {
			continue
		}
		l, rest := strings.TrimSpace(t[:i]), strings.TrimSpace(t[i+len(string(r)):])
		if l != "" && rest != "" {
			out = append(out, addr{l, rest})
		}
	}
	return out
}

// workProject is the project a session works in ("" for none), as locate finds it.
func (h *Hub) workProject(x store.Session) string {
	if l, ok := h.locate(x.ID); ok {
		return l.Project
	}
	return ""
}

// crossTeamRefused is why a message from me may not go to l, an agent of
// another team ("" when it may): either project turned it off.
func (h *Hub) crossTeamRefused(me store.Session, l located) string {
	if l.Project != "" && !h.ProjectSettingsOf(l.Project).AllowOtherTeams {
		name := FirstNonEmpty(l.ProjectName, l.Project)
		return fmt.Sprintf("project %q does not take messages from other teams (turned off in its settings)", name)
	}
	if p := h.workProject(me); p != "" && !h.ProjectSettingsOf(p).AllowOtherTeams {
		return "your project does not send messages to other teams (turned off in its settings)"
	}
	return ""
}

// crossFrom says whether m reached recipient from an agent of another
// team: its reply goes to the sender's session id, which cannot be
// mistaken.
func (h *Hub) crossFrom(recipient string, m store.BusMessage) bool {
	if m.From == store.ToHuman || m.From == "" {
		return false
	}
	x, err := h.db.Session(m.From)
	if err != nil || x.Kind != store.KindAgent {
		return false
	}
	r, err := h.db.Session(recipient)
	if err != nil {
		return false
	}
	return !sameTeam(x, r)
}

// AgentRow is a row of list_agents' other teams.
type AgentRow struct {
	Project string `json:"project,omitempty"`
	Task    string `json:"task,omitempty"`
	Name    string `json:"name"`
	Program string `json:"program,omitempty"`
	Status  string `json:"status,omitempty"`
	Session string `json:"session"`
}

// listAgents is list_agents (and list_teammates, its old name): the
// team; with all or project also the agents of other teams that may be
// written to.
func (h *Hub) listAgents(me store.Session, all bool, project string) (mcpbus.Result, error) {
	project = strings.TrimSpace(project)
	if !all && project == "" {
		return h.listTeammates(me)
	}
	team, _ := h.listTeammates(me)
	others := []AgentRow{}
	for _, l := range h.agents() {
		if l.ID == me.ID || sameTeam(l.Session, me) {
			continue
		}
		if project != "" && !strings.EqualFold(project, l.Project) && !strings.EqualFold(project, l.ProjectName) {
			continue
		}
		if h.crossTeamRefused(me, l) != "" {
			continue
		}
		others = append(others, AgentRow{Project: l.ProjectName, Task: l.TaskTitle, Name: l.display(), Program: l.Agent,
			Status: h.LiveStatus(l.Session), Session: l.ID})
	}
	sort.SliceStable(others, func(i, j int) bool {
		if others[i].Project != others[j].Project {
			return others[i].Project < others[j].Project
		}
		if others[i].Task != others[j].Task {
			return others[i].Task < others[j].Task
		}
		return others[i].Name < others[j].Name
	})
	return mcpbus.Text(fmt.Sprintf("{\n\"team\": %s,\n\"other_teams\": %s\n}", team.Joined(), JSONResult(others).Joined())), nil
}

// ---- a project's settings ----

// ProjectSettings are a project's own settings. AllowOtherTeams: its
// agents and agents of other teams may message each other (default on).
type ProjectSettings struct {
	AllowOtherTeams bool `json:"allow_other_teams"`
}

// xteamOffKey + project id is set when a project refuses messages
// between teams; only the off state is stored.
const xteamOffKey = "project/xteam-off/"

// ProjectSettingsOf is a project's settings.
func (h *Hub) ProjectSettingsOf(id string) ProjectSettings {
	v, _ := h.db.GetKV(xteamOffKey + id)
	return ProjectSettings{AllowOtherTeams: v == ""}
}

// SetProjectSettings saves a project's settings.
func (h *Hub) SetProjectSettings(id string, s ProjectSettings) (ProjectSettings, error) {
	if _, err := h.db.Project(id); err != nil {
		return ProjectSettings{}, NotFound(err)
	}
	if s.AllowOtherTeams {
		return s, h.db.DeleteKV(xteamOffKey + id)
	}
	return s, h.db.PutKV(xteamOffKey+id, "1")
}

func (h *Hub) projectSettingsRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/projects/{id}/settings", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		if _, err := h.db.Project(id); err != nil {
			Reply(w, nil, NotFound(err))
			return
		}
		Reply(w, h.ProjectSettingsOf(id), nil)
	})
	mux.HandleFunc("PUT /v1/projects/{id}/settings", func(w http.ResponseWriter, r *http.Request) {
		var s ProjectSettings
		if !Decode(w, r, &s) {
			return
		}
		v, err := h.SetProjectSettings(r.PathValue("id"), s)
		Reply(w, v, err)
	})
}

// projectByFolder is the project whose folder holds an agent's repository
// or folder, the deepest one ("" for none), as the board places it: an
// agent started in a project's subfolder, or recorded with no project, is
// still that project's (list_agents' project filter found none such).
func projectByFolder(ps []store.Project, repo, dir string) string {
	best, depth := "", -1
	for _, p := range ps {
		root := filepath.Clean(p.Repo)
		if p.Repo == "" || root == "/" {
			continue
		}
		for _, f := range []string{repo, dir} {
			if f == "" {
				continue
			}
			f = filepath.Clean(f)
			if (f == root || strings.HasPrefix(f, root+string(filepath.Separator))) && len(root) > depth {
				best, depth = p.ID, len(root)
			}
		}
	}
	return best
}
