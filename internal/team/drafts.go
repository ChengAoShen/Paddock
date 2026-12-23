package team

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"paddock/internal/agentd"
	"paddock/internal/store"
	"paddock/internal/worktree"
)

// Draft agents: what the person puts on the board's Graph before anything
// runs (release/research/GRAPH-ORCHESTRATION-SKETCH.md). A draft is kept
// by the Hub (store.Draft), so every device shows it; it has no process
// and spends no quota until it is launched:
//
//   - a draft under no one launches as the lead of a new team (CreateTeam,
//     its first task optional: without one it waits idle, as a lead made
//     with no task does);
//   - a draft under an agent that runs launches as a member under it
//     (spawnWorker, the person delegating; no task: it waits idle);
//   - a draft under another draft launches after it, under what it became;
//   - an advisor draft gives its team an advisor (AddAdvisor), a reviewer
//     draft starts a member and puts the rule "when done, it reviews" on
//     the agent it is under (SetReviewRule).
//
// A launched draft is gone: its node is the session now. What it may do
// and when it sleeps stay with the session (seatSettings): the bus refuses
// delegate to one that may not delegate, and the idle stop and the sleep
// after done read its policy (reclaim.go).
//
//	GET    /v1/drafts                  the drafts
//	POST   /v1/drafts                  store.Draft: a new one
//	PUT    /v1/drafts/{id}             store.Draft: changed
//	DELETE /v1/drafts/{id}             gone (the drafts under it move up)
//	POST   /v1/drafts/launch           LaunchRequest: start drafts, parents first

// Draft roles and reclaim policies.
const (
	DraftLead     = "lead"
	DraftWorker   = "worker"
	DraftReviewer = "reviewer"
	DraftAdvisor  = "advisor"

	ReclaimDone = store.SleepDone // sleeps once it reports done
	ReclaimIdle = store.SleepIdle // sleeps after the idle time (the default)
	ReclaimKeep = store.SleepKeep // never put to sleep by Paddock
)

// Drafts lists the drafts.
func (h *Hub) Drafts() ([]store.Draft, error) { return h.db.Drafts() }

// PutDraft checks and saves a draft (a new one when it has no id).
func (h *Hub) PutDraft(d store.Draft) (store.Draft, error) {
	if d.ID != "" {
		if _, err := h.db.Draft(d.ID); err != nil {
			return d, NotFound(fmt.Errorf("no draft %s", d.ID))
		}
	}
	if err := h.checkDraft(&d); err != nil {
		return d, err
	}
	d, err := h.db.PutDraft(d)
	if err == nil {
		h.draftEvent(d, "changed")
	}
	return d, err
}

// checkDraft normalises a draft and refuses what cannot be launched.
func (h *Hub) checkDraft(d *store.Draft) error {
	d.Name, d.Duty, d.Task = NormName(d.Name), strings.TrimSpace(d.Duty), strings.TrimSpace(d.Task)
	d.Dir = strings.TrimSpace(d.Dir)
	switch d.Role {
	case "", DraftLead, DraftWorker, DraftReviewer, DraftAdvisor:
	default:
		return BadRequest(fmt.Errorf("unknown role %q (lead, worker, reviewer, advisor)", d.Role))
	}
	switch d.Reclaim {
	case "", ReclaimDone, ReclaimIdle, ReclaimKeep:
	default:
		return BadRequest(fmt.Errorf("unknown reclaim policy %q (done, idle, keep)", d.Reclaim))
	}
	if d.Agent == "" {
		d.Agent = "claude"
	}
	if d.Team != "" && d.Parent == "" {
		t, err := h.db.Team(d.Team)
		if err != nil || t.Lead == "" {
			return BadRequest(fmt.Errorf("no team %s with a lead", d.Team))
		}
		d.Parent = t.Lead
	}
	if d.Parent != "" {
		if d.Parent == d.ID {
			return BadRequest(errors.New("a draft cannot be under itself"))
		}
		if p, err := h.db.Draft(d.Parent); err == nil {
			// Not under one of its own drafts: no cycle.
			for i, cur := 0, p; i < 64; i++ {
				if cur.ID == d.ID {
					return BadRequest(errors.New("a draft cannot be under one of the drafts under it"))
				}
				if cur.Parent == "" {
					break
				}
				next, err := h.db.Draft(cur.Parent)
				if err != nil {
					break
				}
				cur = next
			}
			d.Team = p.Team
		} else {
			x, err := h.db.Session(d.Parent)
			if err != nil {
				return BadRequest(fmt.Errorf("no agent or draft %s to put it under", d.Parent))
			}
			if x.Kind == store.KindSubagent || x.Role == RoleHistory || x.Status == "handed_off" {
				return BadRequest(fmt.Errorf("an agent cannot be added under %s", FirstNonEmpty(x.Name, x.ID)))
			}
			d.Team = x.Team
		}
	} else {
		d.Team = ""
		if d.Role == DraftAdvisor || d.Role == DraftReviewer {
			return BadRequest(errors.New("an advisor or a reviewer works for an agent: put it under one"))
		}
	}
	d.Repo = ""
	if d.Dir != "" && agentd.IsLocalNode(d.Device) {
		if top, err := worktree.Root(d.Dir); err == nil {
			if main, err := worktree.MainRoot(top); err == nil {
				top = main
			}
			d.Repo = top
		}
	}
	return nil
}

// DeleteDraft removes a draft; the drafts under it move under its parent.
func (h *Hub) DeleteDraft(id string) error {
	d, err := h.db.Draft(id)
	if err != nil {
		return NotFound(fmt.Errorf("no draft %s", id))
	}
	all, _ := h.db.Drafts()
	for _, x := range all {
		if x.Parent == id {
			x.Parent, x.Team = d.Parent, d.Team
			if x.Parent == "" && (x.Role == DraftAdvisor || x.Role == DraftReviewer) {
				x.Role = ""
			}
			_, _ = h.db.PutDraft(x)
		}
	}
	if err := h.db.DeleteDraft(id); err != nil {
		return err
	}
	h.draftEvent(d, "deleted")
	return nil
}

// draftEvent tells the board a draft of a running team changed (a draft
// of a new tree is in no team: the board reads the drafts with the rest).
func (h *Hub) draftEvent(d store.Draft, kind string) {
	if d.Team != "" {
		h.TeamEvent(d.Team, "draft", map[string]string{"kind": kind, "draft": d.ID})
	}
}

// LaunchRequest starts drafts: IDs and the drafts they are under, parents
// first. Lang is the app's language, for a lead's default name.
type LaunchRequest struct {
	IDs  []string `json:"ids"`
	Lang string   `json:"lang,omitempty"`
}

// LaunchResult says what each draft became.
type LaunchResult struct {
	Sessions map[string]string `json:"sessions"` // draft → session
	Errors   []string          `json:"errors,omitempty"`
}

// LaunchDrafts starts the drafts asked for and the drafts they are under,
// parents first: a draft that fails leaves those under it drafts.
func (h *Hub) LaunchDrafts(ctx context.Context, req LaunchRequest) (LaunchResult, error) {
	res := LaunchResult{Sessions: map[string]string{}}
	all, err := h.db.Drafts()
	if err != nil {
		return res, err
	}
	byID := map[string]store.Draft{}
	for _, d := range all {
		byID[d.ID] = d
	}
	want := map[string]bool{}
	for _, id := range req.IDs {
		if _, ok := byID[id]; !ok {
			return res, NotFound(fmt.Errorf("no draft %s", id))
		}
		for cur, i := id, 0; cur != "" && i < 64; i++ {
			d, ok := byID[cur]
			if !ok {
				break
			}
			want[cur] = true
			cur = d.Parent
		}
	}
	depth := func(d store.Draft) int {
		n := 0
		for cur := d.Parent; cur != "" && n < 64; n++ {
			p, ok := byID[cur]
			if !ok {
				break
			}
			cur = p.Parent
		}
		return n
	}
	// A draft another launch is starting is left to it: claimed here, so
	// it is never started twice.
	h.launchMu.Lock()
	if h.launching == nil {
		h.launching = map[string]bool{}
	}
	var mine []string
	for id := range want {
		if h.launching[id] {
			delete(want, id)
			continue
		}
		h.launching[id] = true
		mine = append(mine, id)
	}
	h.launchMu.Unlock()
	// One a launch that ended meanwhile started is a draft no more.
	if now, err := h.db.Drafts(); err == nil {
		still := map[string]bool{}
		for _, d := range now {
			still[d.ID] = true
		}
		for id := range want {
			if !still[id] {
				delete(want, id)
			}
		}
	}
	defer func() {
		h.launchMu.Lock()
		for _, id := range mine {
			delete(h.launching, id)
		}
		h.launchMu.Unlock()
	}()
	var order []store.Draft
	for _, d := range all {
		if want[d.ID] {
			order = append(order, d)
		}
	}
	// Parents first; an advisor after its team's members (it is told
	// about them), in the order they were made.
	slices.SortStableFunc(order, func(a, b store.Draft) int {
		da, db := depth(a), depth(b)
		if da != db {
			return da - db
		}
		return boolInt(a.Role == DraftAdvisor) - boolInt(b.Role == DraftAdvisor)
	})
	failed := map[string]bool{}
	for _, d := range order {
		if failed[d.Parent] {
			failed[d.ID] = true
			continue
		}
		parent := d.Parent
		if s, ok := res.Sessions[parent]; ok {
			parent = s
		}
		sid, err := h.launchDraft(ctx, d, parent, byID, req.Lang)
		if err != nil {
			failed[d.ID] = true
			res.Errors = append(res.Errors, fmt.Sprintf("%s: %v", FirstNonEmpty(d.Name, d.Agent), err))
			continue
		}
		res.Sessions[d.ID] = sid
		_ = h.db.DeleteDraft(d.ID)
		// The drafts under it (launched later or not) are under the
		// session now.
		x, _ := h.db.Session(sid)
		for id, o := range byID {
			if o.Parent == d.ID {
				o.Parent, o.Team = sid, x.Team
				byID[id] = o
				if !want[id] {
					_, _ = h.db.PutDraft(o)
				}
			}
		}
	}
	if len(res.Sessions) == 0 && len(res.Errors) > 0 {
		return res, BadRequest(errors.New(strings.Join(res.Errors, "; ")))
	}
	return res, nil
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// launchDraft starts one draft under parent (a session; "" for a new
// team) and returns its session.
func (h *Hub) launchDraft(ctx context.Context, d store.Draft, parent string, byID map[string]store.Draft, lang string) (string, error) {
	if _, isDraft := byID[parent]; isDraft {
		return "", errors.New("the agent it is under has not started")
	}
	mode := d.Mode
	if d.ReadOnly {
		mode = "plan"
	}
	spec := MemberSpec{Agent: d.Agent, Model: d.Model, Mode: mode, Effort: d.Effort, Name: d.Name, Device: d.Device, Dir: d.Dir, Brief: draftBrief(d)}
	var sid string
	switch {
	case parent == "":
		if d.Dir == "" {
			return "", errors.New("choose its project or folder")
		}
		tmpl := TemplateSingle
		for _, o := range byID {
			if o.Parent == d.ID && o.Role != DraftAdvisor {
				tmpl = TemplateLead // it will have members: it leads a team
			}
		}
		if d.MayDelegate {
			tmpl = TemplateLead
		}
		ts, err := h.CreateTeam(ctx, CreateTeamRequest{Title: FirstNonEmpty(d.Name, FirstLine(d.Task, 80)), Description: d.Task, Dir: d.Dir,
			Template: tmpl, Lead: spec, Lang: lang})
		if err != nil {
			return "", err
		}
		sid = ts.Lead
	case d.Role == DraftAdvisor:
		p, err := h.db.Session(parent)
		if err != nil {
			return "", fmt.Errorf("no agent %s", parent)
		}
		p = h.EnsureTeam(p)
		if _, ok := h.AdvisorOf(p.Team); ok {
			return "", errors.New("the team has an advisor already")
		}
		if _, err := h.AddAdvisor(ctx, p.Team, AdvisorSpec{Agent: d.Agent, Model: d.Model, Effort: d.Effort}); err != nil {
			return "", err
		}
		c, _ := h.AdvisorOf(p.Team)
		sid = c.Session
	default:
		p, err := h.db.Session(parent)
		if err != nil {
			return "", fmt.Errorf("no agent %s", parent)
		}
		p = h.EnsureTeam(p)
		if p.Team == "" {
			return "", errors.New("could not make a team of the agent it is under")
		}
		// A member works in a worktree of its parent's repository (here, or
		// that project's checkout on its machine); a folder of its own is
		// for a new tree only, for now.
		spec.Dir = ""
		nm := workerName{By: store.ToHuman}
		if d.Name != "" {
			nm.Name, nm.Source = h.UniqueName(p.Team, d.Name), store.NameUser
		} else {
			nm.Name, nm.Source = fallbackName(h.takenNames(store.Session{Team: p.Team}, ""), lang), store.NameFallback
		}
		role := DraftWorker
		if d.Role == DraftReviewer {
			role = DraftReviewer
		}
		x, _, err := h.spawnWorker(ctx, p, p.Team, spec, nm, role, d.Task, "delegate")
		if err != nil {
			return "", err
		}
		if nm.Source == store.NameFallback && d.Task != "" {
			h.autoName(x.ID, d.Task)
		}
		sid = x.ID
		if d.Role == DraftReviewer {
			if _, err := h.SetReviewRule(ctx, p.ID, ReviewRuleSpec{By: ReviewBy{Session: x.ID}}); err != nil {
				return sid, fmt.Errorf("started, but the review rule: %w", err)
			}
		}
	}
	h.putSeatSettings(sid, seatSettings{Reclaim: FirstNonEmpty(d.Reclaim, ReclaimIdle), NoDelegate: !d.MayDelegate && d.Role != DraftAdvisor})
	return sid, nil
}

// draftBrief is what a launched draft is told before its first prompt:
// its duty and what it may do.
func draftBrief(d store.Draft) string {
	var parts []string
	if d.Duty != "" {
		parts = append(parts, "Your duty on this team: "+d.Duty)
	}
	if d.Role == DraftAdvisor {
		return strings.Join(parts, "\n")
	}
	if d.ReadOnly {
		parts = append(parts, "You only read: do not change any file.")
	}
	if !d.MayDelegate {
		parts = append(parts, "Do not start teammates (the delegate tool is not yours): do the work yourself, or ask the agent you work under.")
	}
	if d.MayMerge {
		parts = append(parts, "Paddock merges your teammates' branches into yours when they report done; resolve a merge it could not do when you are told.")
	} else {
		parts = append(parts, "Do not merge other branches into yours: Paddock does, and the agent you work under or the person resolves what it could not.")
	}
	return "[Paddock team] The person set up your place on the team. " + strings.Join(parts, " ")
}

// seatSettings are what the person set on an agent launched from the Graph,
// kept on its seat (store.Seat): they stay when it is handed off.
type seatSettings struct {
	// Reclaim: ReclaimDone, ReclaimIdle or ReclaimKeep ("" for an agent
	// not launched from a draft: its origin decides, reclaim.go).
	Reclaim    string `json:"reclaim,omitempty"`
	NoDelegate bool   `json:"no_delegate,omitempty"`
}

func (h *Hub) putSeatSettings(session string, r seatSettings) {
	st, err := h.db.SeatOf(session)
	if err != nil {
		return
	}
	_, _ = h.db.UpdateSeat(st.ID, func(st *store.Seat) { st.Sleep, st.NoDelegate = r.Reclaim, r.NoDelegate })
}

// setSleep sets the sleep policy of session's seat.
func (h *Hub) setSleep(session, policy string) {
	if st, err := h.db.SeatOf(session); err == nil {
		_, _ = h.db.UpdateSeat(st.ID, func(st *store.Seat) { st.Sleep = policy })
	}
}

// rulesOf reads an agent's rules, from its seat (none for most).
func (h *Hub) seatSettingsOf(session string) seatSettings {
	st, err := h.db.SeatOf(session)
	if err != nil {
		return seatSettings{}
	}
	return seatSettings{Reclaim: st.Sleep, NoDelegate: st.NoDelegate}
}

// sleepsWhenDone says whether a member is put to sleep once it reports
// done: its seat's policy (a once-only delegate's is done), else, for a row
// from before seats, its origin.
func (h *Hub) sleepsWhenDone(x store.Session) bool {
	if p := h.seatSettingsOf(x.ID).Reclaim; p != "" {
		return p == ReclaimDone
	}
	return x.Origin == originDelegateOnce
}

func (h *Hub) draftRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/drafts", func(w http.ResponseWriter, r *http.Request) {
		v, err := h.Drafts()
		Reply(w, v, err)
	})
	mux.HandleFunc("POST /v1/drafts", func(w http.ResponseWriter, r *http.Request) {
		var d store.Draft
		if !Decode(w, r, &d) {
			return
		}
		d.ID = ""
		v, err := h.PutDraft(d)
		Reply(w, v, err)
	})
	mux.HandleFunc("PUT /v1/drafts/{id}", func(w http.ResponseWriter, r *http.Request) {
		var d store.Draft
		if !Decode(w, r, &d) {
			return
		}
		d.ID = r.PathValue("id")
		v, err := h.PutDraft(d)
		Reply(w, v, err)
	})
	mux.HandleFunc("DELETE /v1/drafts/{id}", func(w http.ResponseWriter, r *http.Request) {
		Reply(w, map[string]bool{"ok": true}, h.DeleteDraft(r.PathValue("id")))
	})
	mux.HandleFunc("POST /v1/drafts/launch", func(w http.ResponseWriter, r *http.Request) {
		var req LaunchRequest
		if !Decode(w, r, &req) {
			return
		}
		v, err := h.LaunchDrafts(context.WithoutCancel(r.Context()), req)
		Reply(w, v, err)
	})
}
