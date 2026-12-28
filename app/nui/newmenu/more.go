package newmenu

import (
	"cmp"
	"context"
	"errors"
	"reflect"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// How the task is done (one agent, a team, a pipeline, a saved template)
// and what is under More, folded by default: a deadline, pictures and
// files, a branch, how the agents run, a goal, a reviewer, an advisor.

// hows are the ways to do a task, a line of plain words each.
var hows = []struct{ shape, icon, label, hint string }{
	{kSolo, "person.crop.circle", "Alone", "One agent does it from start to end"},
	{kLeadWorkers, "circle.hexagongrid", "A lead with members", "A lead splits the work, hands it out and merges it"},
	{kVariants, "branch", "Several versions", "Each agent does its own version; the lead keeps the best"},
	{kAdvised, "suggest", "With an advisor", "One agent works and asks a stronger model when unsure"},
	{kPipeline, "arrow.right", "Pipeline", "Plan, build, test, review: each hands over to the next"},
}

// more is what the form says besides the project, the prompt and the agent
// (its fields: moreForm).
type more struct {
	tpl     string // a saved template's id ("" none)
	shape   string // one of hows ("" one agent); a template says its own
	count   int    // the members of a team, the versions (0: teamSize)
	branch  string
	ats     []nui.Attachment
	goal    bool
	check   string
	review  bool
	by      string // the reviewer: client.ReviewByAdvisor or a program
	advisor bool
	advProg string
	due     string // the deadline typed (deadline.go), "" none
}

// teamSize is how many members, or versions, a team starts with unasked.
const teamSize = 2

// how makes shape the way it is done, in place of a template or another.
func (x *more) how(shape string) {
	if x.shape == kAdvised || x.tpl != "" {
		x.advisor, x.advProg = false, "" // they came with it
	}
	x.tpl, x.shape = "", shape
}

// moreForm are the options' fields while the menu is open.
type moreForm struct {
	a                  *nui.App
	open               *ui.Signal[bool]
	branch, check, due *ui.Signal[string]
	ats                *nui.Attachments
	rest               *ui.Signal[more] // the others, chosen and not typed
}

func newMoreForm(a *nui.App) *moreForm {
	return &moreForm{a: a, open: ui.NewSignal(false), branch: ui.NewSignal(""), check: ui.NewSignal(""), due: ui.NewSignal(""),
		ats: nui.NewAttachments(), rest: ui.NewSignalFunc(more{}, func(a, b more) bool { return reflect.DeepEqual(a, b) })}
}

// get is what the fields say, followed, without the options that do not
// show.
func (f *moreForm) get() more {
	x := f.rest.Get()
	x.branch, x.check, x.due, x.ats = f.branch.Get(), f.check.Get(), f.due.Get(), f.ats.List.Get()
	return x.pruned(f.a)
}

// edit changes what was chosen; an option that no longer shows is cleared,
// it does not come back by itself.
func (f *moreForm) edit(fn func(x *more)) {
	x := f.get()
	fn(&x)
	x = x.pruned(f.a)
	f.check.Set(x.check)
	x.branch, x.check, x.due, x.ats = "", "", "", nil
	f.rest.Set(x)
}

// shape is how the form does the task, followed.
func (f *moreForm) shape() string { return f.get().shapeOf(f.a) }

// ownAgents: the agents are those of the form, not a saved pipeline's.
func (f *moreForm) ownAgents() bool { return f.get().tpl == "" || f.shape() != kPipeline }

// shapeOf is the shape the options start: a template's, else the one
// chosen (one agent by default).
func (x more) shapeOf(a *nui.App) string {
	if x.tpl != "" {
		if p := findPreset(a, x.tpl); p != nil {
			if p.Shape == kPipeline {
				return kPipeline
			}
			if len(p.Members) > 1 {
				return kLeadWorkers
			}
			return kSolo
		}
	}
	if x.shape == "" {
		return kSolo
	}
	return x.shape
}

// alone: one agent does it, with an advisor or not.
func alone(shape string) bool { return shape == kSolo || shape == kAdvised }

// launch is what Start sends the Hub, made of the menu's fields.
type launch struct {
	task *client.NewTask      // a team (CreateTask), else
	flow *client.WorkflowSpec // a pipeline (StartWorkflow)
	// goal is set for a goal: the lead's goal is set once it starts, with
	// its check and the pictures.
	goal, check string
	goalImages  []client.ImageInput
	// first is the first message sent once the lead starts, when it takes
	// files (NewTask takes only pictures).
	first *client.PromptInput
	// made is what an earlier Start of the same form already did (nil: a
	// fresh start): its conversation is reused, not made a second time.
	made *made
	// deadline is the plan event of its deadline (deadline.go), bound to
	// the task once it starts; nil without one.
	deadline *client.Deadline
}

// made is what a Start got done before it failed: the conversation it
// created (for the team key names) and whether the goal was set. Start
// again with the same project and team reuses the conversation and goes
// on from there; another project or team is a conversation of its own.
type made struct {
	key, id string
	task    string // its task
	goal    bool
	due     bool // its deadline's event is made
}

// madeKey is what a made conversation is: its project and its team's
// programs, in order.
func madeKey(nt *client.NewTask) string {
	k := nt.ProjectPath + "\x00" + nt.Template
	for _, m := range nt.Members {
		k += "\x00" + m.Program + "/" + m.Model + "/" + string(m.Role)
	}
	return k
}

// plan makes the launch of a task in dir: lead its first agent, whose
// program, model and way to run the others share, prompt its first message,
// x how it is done (none: one agent); an error says what is missing.
func plan(a *nui.App, w *client.Workspace, dir string, lead client.Member, prompt string, x more) (launch, error) {
	prompt = strings.TrimSpace(prompt)
	x = x.pruned(a)
	if dir == "" {
		return launch{}, errors.New(nui.T("Choose a project first."))
	}
	due, err := parseDue(x.due, client.ZoneOr(w, ""))
	if err != nil {
		return launch{}, errors.New(nui.T("Enter a deadline as YYYY-MM-DD HH:MM."))
	}
	var deadline *client.Deadline
	if !due.IsZero() {
		deadline = deadlineEvent(w, dir, prompt, due)
	}
	var images []client.ImageInput
	var files []client.FileInput
	for _, at := range x.ats {
		if at.Image() {
			images = append(images, client.ImageInput{Data: at.Data, Mime: at.Mime})
		} else {
			files = append(files, client.FileInput{Name: at.Name, Data: at.Data})
		}
	}
	shape := x.shapeOf(a)
	branch := strings.TrimSpace(x.branch)
	lead.Role = client.RoleLead
	if shape == kPipeline {
		if prompt == "" {
			return launch{}, errors.New(nui.T("Versions and pipelines need the task: write it in the prompt."))
		}
		if len(files) > 0 {
			return launch{}, errors.New(nui.T("A pipeline takes pictures, not files: add the files in a conversation."))
		}
		spec := client.WorkflowSpec{Kind: client.WorkflowPipeline, Prompt: prompt, Images: images, ProjectPath: dir, Branch: branch}
		for _, st := range stagesOf(a, w, x.tpl, lead) {
			spec.Stages = append(spec.Stages, client.StageSpec{Name: st.Name, Members: st.Members})
			spec.Members = append(spec.Members, st.Members...)
		}
		return launch{flow: &spec, deadline: deadline}, nil
	}
	members, tmpl := []client.Member{lead}, kSolo
	var advised *client.AdvisorSpec // a template's
	if p := findPreset(a, x.tpl); p != nil {
		// The lead is the form's, filled from the template.
		if members = templateMembers(p, w, lead); len(members) > 1 {
			tmpl = kLeadWorkers
		}
		lead.Name = cmp.Or(lead.Name, members[0].Name)
		members[0], advised = lead, p.Advisor
		if prompt != "" {
			prompt += p.duties()
		}
	} else if !alone(shape) {
		tmpl = shape
		for range x.members() {
			members = append(members, like(lead))
		}
	}
	if len(members) > 1 && prompt == "" {
		return launch{}, errors.New(nui.T("Say what the team should do."))
	}
	nt := client.NewTask{ProjectPath: dir, Branch: branch, Template: tmpl, Members: members, Prompt: prompt, Images: images}
	if x.advisor {
		adv := client.DefaultAdvisorSpec()
		adv.Program = x.advisorOn(w)
		adv.Model = strongestFor(w, adv.Program)
		if advised != nil && advised.Program == adv.Program && advised.Model != "" {
			adv.Model = advised.Model
		}
		adv.ReviewDone = x.review && x.reviewer(w, members[0].Program) == client.ReviewByAdvisor
		nt.Advisor = &adv
	}
	if x.review {
		by := x.reviewer(w, members[0].Program)
		if by == client.ReviewByAdvisor {
			nt.Review = &client.ReviewRuleInput{By: client.ReviewBy{Session: client.ReviewByAdvisor}, Rounds: client.DefaultReviewRounds}
		} else {
			nt.Review = &client.ReviewRuleInput{By: client.ReviewBy{Program: by, Model: fromDefaults(w, "", by).Model}, Rounds: client.DefaultReviewRounds}
		}
	}
	l := launch{task: &nt, deadline: deadline}
	switch {
	case x.goal && alone(shape) && x.tpl == "":
		// One agent, its goal set at start: as "Set a goal…" in a
		// conversation (its first turn is the goal's, the pictures go with
		// it).
		if prompt == "" {
			return launch{}, errors.New(nui.T("Say what should be true when it is done."))
		}
		if len(files) > 0 {
			return launch{}, errors.New(nui.T("A goal takes pictures, not files: add the files in its conversation."))
		}
		nt.Prompt, nt.Images = "", nil
		l.goal, l.check, l.goalImages = prompt, strings.TrimSpace(x.check), images
	case len(files) > 0 && len(members) == 1:
		// The files go with the first message, once the agent is there.
		l.first = &client.PromptInput{Text: prompt, Images: images, Files: files}
		nt.Prompt, nt.Images = "", nil
	case len(files) > 0:
		// A team starts on its task; the files follow it to the lead.
		l.first = &client.PromptInput{Text: nui.T("The files for this task."), Files: files}
	}
	return l, nil
}

// reviewer is who reviews: the one chosen, else the advisor when there is
// one, else an installed program of another vendor than the lead's.
func (x more) reviewer(w *client.Workspace, lead string) string {
	if x.by == client.ReviewByAdvisor && x.advisor {
		return x.by
	}
	if p := programOf(w, x.by); p != nil && p.Installed {
		return x.by
	}
	if x.advisor {
		return client.ReviewByAdvisor
	}
	progs := Installed(w)
	for _, p := range progs {
		if p.ID != lead {
			return p.ID
		}
	}
	if len(progs) > 0 {
		return progs[0].ID
	}
	return lead
}

// advisorOn is the advisor's program: the one chosen, else the default.
func (x more) advisorOn(w *client.Workspace) string {
	if programOf(w, x.advProg) != nil {
		return x.advProg
	}
	return advisorProgram(w)
}

// advisorProgram is the advisor's program with none chosen: Claude when
// installed, else the first installed.
func advisorProgram(w *client.Workspace) string {
	if p := programOf(w, "claude"); p != nil && p.Installed {
		return "claude"
	}
	return firstProgram(w)
}

// strongestFor is the strongest model a program offers (its default when
// it offers none).
func strongestFor(w *client.Workspace, program string) string {
	var ids []string
	for _, m := range client.RunnableModels(w, program) {
		ids = append(ids, m.ID)
	}
	if s := client.StrongestModel(ids); s != "" {
		return s
	}
	return fromDefaults(w, "", program).Model
}

// members is how many members, or versions, the team has besides its lead.
func (x more) members() int {
	if x.count == 0 {
		return teamSize
	}
	return x.count
}

// like is a worker that runs as m does.
func like(m client.Member) client.Member {
	m.Role, m.Name = client.RoleWorker, ""
	return m
}

// templateMembers are a saved team's agents, the first the lead; one of a
// program not installed runs as def does.
func templateMembers(p *preset, w *client.Workspace, def client.Member) []client.Member {
	if len(p.Members) == 0 {
		def.Role = client.RoleLead
		return []client.Member{def}
	}
	var out []client.Member
	for i, m := range p.Members {
		role := m.Role
		if programOf(w, m.Program) == nil {
			m = like(def)
		}
		switch {
		case i == 0:
			m.Role = client.RoleLead
		case role == client.RoleReviewer:
			m.Role = role
		default:
			m.Role = client.RoleWorker
		}
		if i < len(p.Names) {
			m.Name = p.Names[i]
		}
		out = append(out, m)
	}
	return out
}

// duties is what a template says each of its agents does, in words after
// the task; "" when it says nothing.
func (p *preset) duties() string {
	var b strings.Builder
	for i, d := range p.Duties {
		if d == "" {
			continue
		}
		name := nui.T("Worker {0}", i)
		if i == 0 {
			name = nui.T("Lead")
		}
		if i < len(p.Names) && p.Names[i] != "" {
			name = p.Names[i]
		}
		b.WriteString("\n- " + name + ": " + d)
	}
	if b.Len() == 0 {
		return ""
	}
	return "\n\n" + nui.T("Who does what:") + b.String()
}

// stagesOf are a pipeline's stages: a saved pipeline's, else Plan, Build,
// Test and Review, one agent that runs as def each.
func stagesOf(a *nui.App, w *client.Workspace, id string, def client.Member) []stage {
	if p := findPreset(a, id); p != nil && len(p.Stages) > 0 {
		var out []stage
		for _, s := range p.Stages {
			st := stage{Name: s.Name}
			for _, m := range s.Members {
				if programOf(w, m.Program) == nil {
					m = like(def)
				}
				st.Members = append(st.Members, m)
			}
			out = append(out, st)
		}
		return out
	}
	var out []stage
	for _, n := range []string{"Plan", "Build", "Test", "Review"} {
		out = append(out, stage{Name: nui.T(n), Members: []client.Member{like(def)}})
	}
	return out
}

// Start starts l; then is given the lead's id (the pipeline's first
// stage's lead), or an error. An answer with no conversation to open is
// an error, as StartConversation's. With l.made set, a conversation an
// earlier Start created is reused (its goal not set again when it was),
// and l.made learns what this one got done.
func (l launch) Start(a *nui.App, then func(id string, err error)) {
	var id, task string
	goalSet, dueSet := false, false
	if l.made != nil && l.made.id != "" && l.task != nil && l.made.key == madeKey(l.task) {
		id, task, goalSet, dueSet = l.made.id, l.made.task, l.made.goal, l.made.due
	}
	a.DoErr(func(ctx context.Context, src client.Source) (err error) {
		// The deadline's plan event, once the task is there (a named
		// result: it fails the start when it cannot be made).
		defer func() {
			if err == nil && l.deadline != nil && !dueSet && task != "" {
				err = bindDeadline(ctx, src, *l.deadline, task, id)
				dueSet = err == nil
			}
		}()
		if l.flow != nil {
			wf, ok := src.(client.WorkspaceAPI)
			if !ok {
				return client.ErrUnsupported
			}
			var info *client.WorkflowInfo
			info, err = wf.StartWorkflow(ctx, *l.flow)
			if err != nil {
				return err
			}
			if info != nil && info.TaskID != "" {
				task = info.TaskID
				if ws, err := src.Workspace(ctx); err == nil {
					for _, t := range ws.Tasks {
						if t.ID == info.TaskID {
							id = t.Lead
						}
					}
				}
			}
			return nil // a pipeline with no lead yet shows on the board
		}
		if id == "" {
			var t *client.Task
			t, err = src.CreateTask(ctx, *l.task)
			if err == nil && t != nil {
				id, task = t.Lead, t.ID
			}
			if err == nil && id == "" {
				err = errors.New(nui.T("The Hub did not start the agent"))
			}
			if err != nil {
				return err
			}
		}
		if l.goal != "" && !goalSet {
			sa, ok := src.(client.SessionAPI)
			switch {
			case !ok:
				err = client.ErrUnsupported
			case len(l.goalImages) > 0:
				err = sa.SetGoalWithImages(ctx, id, l.goal, l.check, l.goalImages)
			default:
				err = sa.ControlGoal(ctx, id, client.GoalSet, l.goal, l.check)
			}
			goalSet = err == nil
		}
		if err == nil && l.first != nil {
			err = src.Prompt(ctx, id, *l.first)
		}
		return err
	}, func(err error) {
		if l.made != nil && l.task != nil {
			*l.made = made{key: madeKey(l.task), id: id, task: task, goal: goalSet, due: dueSet}
		}
		then(id, err)
	})
}

// howField is how the task is done: the ways, then the saved templates; the
// one chosen says itself in a line under it.
func (m *menu) howField() {
	p, f := m.p, m.x
	const saved = "tpl:"
	nui.Dropdown(func() string {
		if x := f.get(); x.tpl != "" {
			return saved + x.tpl
		}
		return f.shape()
	}, func() []nui.Option {
		var out []nui.Option
		for _, h := range hows {
			out = append(out, nui.Option{Value: h.shape, Label: nui.T(h.label), Icon: h.icon, Hint: nui.T(h.hint)})
		}
		for _, t := range Templates(p.App) {
			out = append(out, nui.Option{Value: saved + t.ID, Label: t.Name, Icon: "stars_2", Hint: nui.T("Template")})
		}
		return out
	}, nui.DropdownOpts{Field: true}, func(v string) {
		if id, ok := strings.CutPrefix(v, saved); ok {
			m.setTemplate(id)
			return
		}
		f.edit(func(x *more) { x.how(v) })
	})
	nui.Faint(func() string {
		if t, ok := TemplateByID(p.App, f.get().tpl); ok {
			return templateLine(p.Workspace(), t)
		}
		for _, h := range hows {
			if h.shape == f.shape() {
				return nui.T(h.hint)
			}
		}
		return ""
	})
}

// moreOptions draws More: what a task may say besides.
func (m *menu) moreOptions() {
	k := nui.Tok()
	p, f := m.p, m.x
	count := func() int { return f.get().set(m.p.App) }
	b := ui.ButtonBase().Style(s.AlignSelf(s.Start), s.Gap(4), s.Padding(4, 2), s.Radius(nui.RBtn), s.Align(s.Center), s.TextColor(k.Text2)).
		Label(nui.T("More options")).Expanded(f.open)
	b.Children(func() {
		nui.Icon(func() string {
			if f.open.Get() {
				return "chevron.down"
			}
			return "chevron.right"
		}, 12)
		ui.Text(nui.T("More options")).Style(s.FontSize(nui.FSSm))
		ui.Show(func() bool { return count() > 0 && !f.open.Get() }, func() {
			ui.Text(func() string { return "· " + strconv.Itoa(count()) }).Style(s.FontSize(nui.FSSm), s.TextColor(k.Text3))
		})
	}).OnClick(func() { f.open.Set(!f.open.Peek()) })
	shape := f.shape
	tpl := func() string { return f.get().tpl }
	programs := func() []nui.Option { return programOptions(Installed(p.Workspace())) }
	ui.Show(f.open, func() {
		ui.Column().Style(s.Gap(6)).Children(func() {
			ui.Show(func() bool { return tpl() == "" && (shape() == kLeadWorkers || shape() == kVariants) }, func() {
				word := func() string {
					if shape() == kVariants {
						return nui.T("Versions")
					}
					return nui.T("Members")
				}
				ui.Row().Style(s.Gap(8), s.Align(s.Center), s.MinHeight(32)).Children(func() {
					ui.Text(word).Style(s.FontSize(nui.FSSm), s.TextColor(k.Text), s.Grow(1))
					nui.Seg(func() string { return strconv.Itoa(f.get().members()) }, nui.Opts("2", "2", "3", "3", "4", "4"), func(v string) {
						n, _ := strconv.Atoi(v)
						f.edit(func(x *more) { x.count = n })
					}).Label(word)
				})
			})
			ui.Show(f.ownAgents, func() {
				label(nui.T("Runs with"), nui.T("What it may do without asking, how hard it thinks, and the machine it works on."))
				runRow(p, m.member.Get, m.member.Set)
			})
			// Pictures and files, with the prompt.
			ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
				nui.Btn(nui.T("Attach images or files"), "paperclip", nui.BtnGhost, nui.BtnSm).OnClick(func() { f.ats.Pick(p.App, false) })
			})
			nui.AttachmentsView(f.ats)
			deadlineField(p, f.due)
			// Its branch.
			label(nui.T("Branch (optional)"), nui.T("The branch its work starts from; empty: the project's current one."))
			nui.TextBox(f.branch, func() string {
				if pr := projectByPath(p.Workspace(), m.proj.Get()); pr != nil && pr.Branch != "" {
					return pr.Branch
				}
				return "paddock/…"
			}).Style(s.Font(nui.Mono))

			ui.Show(func() bool { return alone(shape()) && tpl() == "" }, func() {
				goal := func() bool { return f.get().goal }
				toggle(goal, func(on bool) { f.edit(func(x *more) { x.goal = on }) }, nui.T("Work toward a goal"),
					nui.T("The prompt is the goal: it keeps at it, round after round, until the goal is met."))
				ui.Show(goal, func() {
					ui.Row().Style(s.Gap(2), s.Align(s.Center)).Children(func() {
						tip := nui.T("Run in this folder; the goal is met only when it exits 0.")
						nui.TextBox(f.check, nui.T("Check command (optional)")).Style(s.Font(nui.Mono), s.Grow(1), s.MinWidth(0)).Tooltip(tip)
						nui.Info(nui.T("Check command (optional)"), tip)
					})
				})
			})
			ui.Show(func() bool { return shape() != kPipeline }, func() {
				review, advisor := func() bool { return f.get().review }, func() bool { return f.get().advisor }
				by := func() string { return f.get().reviewer(p.Workspace(), m.member.Get().Program) }
				toggle(review, func(on bool) {
					f.edit(func(x *more) {
						if x.review = on; on {
							x.by = x.reviewer(p.Workspace(), m.member.Get().Program) // it stays, if an advisor is added after
						}
					})
				}, nui.T("Add a review"), nui.T("The reviewer looks when an agent reports done; its findings go back by themselves."))
				ui.Show(review, func() {
					nui.Dropdown(by, func() []nui.Option {
						if advisor() {
							return append([]nui.Option{{Value: client.ReviewByAdvisor, Label: nui.T("Advisor"), Icon: "bubble"}}, programs()...)
						}
						return programs()
					}, nui.DropdownOpts{Field: true, Label: nui.T("Reviewer")}, func(v string) { f.edit(func(x *more) { x.by = v }) })
				})
				// With an advisor already, by the way it is done, only whose.
				ui.Show(func() bool { return shape() != kAdvised }, func() {
					toggle(advisor, func(on bool) { f.edit(func(x *more) { x.advisor = on }) }, nui.T("Add an advisor"),
						nui.T("A strong model the team consults; it only reads, and changes nothing."))
				})
				ui.Show(advisor, func() {
					nui.Dropdown(func() string { return f.get().advisorOn(p.Workspace()) }, programs, nui.DropdownOpts{Field: true, Label: nui.T("Advisor")},
						func(v string) { f.edit(func(x *more) { x.advProg = v }) })
				})
			})
		})
	})
}

// pruned is x without the options the way or template hides, so none is
// started, or counted, unseen: a template has its own team; a goal is for
// one agent with no template; a pipeline has no reviewer or advisor; the
// way with an advisor has one. A template since deleted is no template.
func (x more) pruned(a *nui.App) more {
	if x.tpl != "" && findPreset(a, x.tpl) == nil {
		x.tpl = ""
	}
	if x.tpl != "" {
		x.shape = ""
	}
	shape := x.shapeOf(a)
	if shape == kSolo {
		x.shape = ""
	}
	if !alone(shape) || x.tpl != "" {
		x.goal, x.check = false, ""
	}
	if x.tpl != "" || shape != kLeadWorkers && shape != kVariants {
		x.count = 0
	}
	switch shape {
	case kPipeline:
		x.review, x.by, x.advisor, x.advProg = false, "", false, ""
	case kAdvised:
		x.advisor = true
	}
	return x
}

// set is how many of More's options are set, shown by the folded
// disclosure.
func (x more) set(a *nui.App) int {
	x = x.pruned(a)
	n := len(x.ats)
	for _, on := range []bool{strings.TrimSpace(x.branch) != "", strings.TrimSpace(x.due) != "", x.goal, x.review, x.advisor && x.shapeOf(a) != kAdvised} {
		if on {
			n++
		}
	}
	return n
}

// label is a field's label, its meaning behind the ⓘ beside it (SPEC
// §11.3): a hover tip on a computer, a sheet on a tap on a phone.
func label(text, tip string) {
	if tip == "" {
		nui.SectLabel(text)
		return
	}
	ui.Row().Style(s.Gap(2), s.Align(s.Center)).Children(func() {
		nui.SectLabel(text)
		nui.Info(text, tip)
	})
}

// toggle is a switch with its sentence, its meaning behind the ⓘ.
func toggle(on func() bool, set func(bool), text, tip string) {
	ui.Row().Style(s.Gap(4), s.MinHeight(32), s.Align(s.Center)).Children(func() {
		ui.Text(text).Style(s.FontSize(nui.FSSm), s.TextColor(nui.Tok().Text), s.Shrink(1), s.MinWidth(0))
		nui.Info(text, tip)
		ui.Spacer()
		nui.Toggle(on, set).Label(text)
	})
}

func projectByPath(w *client.Workspace, dir string) *client.Project {
	if w == nil {
		return nil
	}
	for i := range w.Projects {
		if w.Projects[i].Path == dir {
			return &w.Projects[i]
		}
	}
	return nil
}
