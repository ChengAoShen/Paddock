package newmenu

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// New conversation's "More options", folded by default: what the start
// page there was had and the small menu did not (owner, 2026-12-13). A
// branch, pictures and files, a goal, a reviewer, an advisor, a team of a
// lead and workers, a pipeline, a saved template. Folded, the menu starts
// one agent as before.

// more is the folded options' state.
type more struct {
	open    bool
	tpl     string // a saved template's id ("" none)
	shape   string // kSolo, kLeadWorkers or kPipeline
	workers int    // Lead + workers: how many workers
	branch  string
	ats     nui.Attachments
	goal    bool
	check   string
	review  bool
	by      string // the reviewer: client.ReviewByAdvisor or a program
	advisor bool
	advProg string
}

// shapeOf is the shape the options start: a template's, else the one
// chosen (one agent by default).
func (x *more) shapeOf(a *nui.App) string {
	if x.tpl != "" {
		loadPresets(a)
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
	switch x.shape {
	case kLeadWorkers, kPipeline:
		return x.shape
	}
	return kSolo
}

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
}

// made is what a Start got done before it failed: the conversation it
// created (for the team key names) and whether the goal was set. Start
// again with the same project and team reuses the conversation and goes
// on from there; another project or team is a conversation of its own.
type made struct {
	key, id string
	goal    bool
}

// madeKey is what a made conversation is: its project and its team's
// programs, in order.
func madeKey(nt *client.NewTask) string {
	k := nt.ProjectPath + "\x00" + nt.Template
	for _, m := range nt.Members {
		k += "\x00" + m.Program + "/" + string(m.Role)
	}
	return k
}

// plan makes the launch of a conversation in dir with prog, prompt its
// first message, x its options (nil: one agent); an error says what is
// missing.
func plan(a *nui.App, w *client.Workspace, dir, prog, prompt string, x *more) (launch, error) {
	prompt = strings.TrimSpace(prompt)
	if x == nil {
		x = &more{}
	}
	x.prune(a)
	if dir == "" {
		return launch{}, errors.New(nui.T("Choose a project first."))
	}
	var images []client.ImageInput
	var files []client.FileInput
	for _, at := range x.ats.List {
		if at.Image() {
			images = append(images, client.ImageInput{Data: at.Data, Mime: at.Mime})
		} else {
			files = append(files, client.FileInput{Name: at.Name, Data: at.Data})
		}
	}
	shape := x.shapeOf(a)
	branch := strings.TrimSpace(x.branch)
	lead := DefaultMember(w, prog)
	lead.Role = client.RoleLead
	if shape == kPipeline {
		if prompt == "" {
			return launch{}, errors.New(nui.T("Versions and pipelines need the task: write it in the prompt."))
		}
		if len(files) > 0 {
			return launch{}, errors.New(nui.T("A pipeline takes pictures, not files: add the files in a conversation."))
		}
		spec := client.WorkflowSpec{Kind: client.WorkflowPipeline, Prompt: prompt, Images: images, ProjectPath: dir, Branch: branch}
		for _, st := range stagesOf(a, w, x.tpl, prog) {
			spec.Stages = append(spec.Stages, client.StageSpec{Name: st.Name, Members: st.Members})
			spec.Members = append(spec.Members, st.Members...)
		}
		return launch{flow: &spec}, nil
	}
	members := []client.Member{lead}
	switch {
	case x.tpl != "":
		members = templateMembers(a, w, x.tpl, prog)
	case shape == kLeadWorkers:
		n := x.workers
		if n <= 0 {
			n = 2
		}
		for range n {
			m := DefaultMember(w, prog)
			m.Role = client.RoleWorker
			members = append(members, m)
		}
	}
	tmpl := kSolo
	if len(members) > 1 {
		tmpl = kLeadWorkers
	}
	nt := client.NewTask{ProjectPath: dir, Branch: branch, Template: tmpl, Members: members, Prompt: prompt, Images: images}
	if x.advisor {
		s := client.DefaultAdvisorSpec()
		s.Program = x.advProg
		if programOf(w, s.Program) == nil {
			s.Program = advisorProgram(w)
		}
		s.Model = strongestFor(w, s.Program)
		s.ReviewDone = x.review && x.reviewer(w, members[0].Program) == client.ReviewByAdvisor
		nt.Advisor = &s
	}
	if x.review {
		by := x.reviewer(w, members[0].Program)
		if by == client.ReviewByAdvisor {
			nt.Review = &client.ReviewRuleInput{By: client.ReviewBy{Session: client.ReviewByAdvisor}, Rounds: client.DefaultReviewRounds}
		} else {
			nt.Review = &client.ReviewRuleInput{By: client.ReviewBy{Program: by, Model: fromDefaults(w, "", by).Model}, Rounds: client.DefaultReviewRounds}
		}
	}
	l := launch{task: &nt}
	switch {
	case x.goal && shape == kSolo && x.tpl == "":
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
		// A team starts on its task (it needs one); the files follow it
		// to the lead.
		if prompt == "" {
			return launch{}, errors.New(nui.T("Say what the team should do."))
		}
		l.first = &client.PromptInput{Text: nui.T("The files for this task."), Files: files}
	}
	return l, nil
}

// reviewer is who reviews: the one chosen, else the advisor when there is
// one, else an installed program of another vendor than the lead's.
func (x *more) reviewer(w *client.Workspace, lead string) string {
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

// templateMembers are a saved team's agents, the first the lead; one of a
// program not installed takes prog's defaults.
func templateMembers(a *nui.App, w *client.Workspace, id, prog string) []client.Member {
	loadPresets(a)
	p := findPreset(a, id)
	if p == nil || len(p.Members) == 0 {
		m := DefaultMember(w, prog)
		m.Role = client.RoleLead
		return []client.Member{m}
	}
	var out []client.Member
	for i, m := range p.Members {
		if programOf(w, m.Program) == nil {
			role := m.Role
			m = DefaultMember(w, prog)
			m.Role = role
		}
		if i == 0 {
			m.Role = client.RoleLead
		} else if m.Role != client.RoleReviewer {
			m.Role = client.RoleWorker
		}
		out = append(out, m)
	}
	return out
}

// stagesOf are a pipeline's stages: a saved pipeline's, else Plan, Build,
// Test and Review, one agent of prog each.
func stagesOf(a *nui.App, w *client.Workspace, id, prog string) []stage {
	if id != "" {
		loadPresets(a)
		if p := findPreset(a, id); p != nil && len(p.Stages) > 0 {
			var out []stage
			for _, s := range p.Stages {
				st := stage{Name: s.Name}
				for _, m := range s.Members {
					if programOf(w, m.Program) == nil {
						m = DefaultMember(w, prog)
					}
					st.Members = append(st.Members, m)
				}
				out = append(out, st)
			}
			return out
		}
	}
	var out []stage
	for _, n := range []string{"Plan", "Build", "Test", "Review"} {
		out = append(out, stage{Name: nui.T(n), Members: []client.Member{DefaultMember(w, prog)}})
	}
	return out
}

// Start starts l; then is given the lead's id (the pipeline's first
// stage's lead), or an error. An answer with no conversation to open is
// an error, as StartConversation's. With l.made set, a conversation an
// earlier Start created is reused (its goal not set again when it was),
// and l.made learns what this one got done.
func (l launch) Start(a *nui.App, then func(id string, err error)) {
	var id string
	goalSet := false
	if l.made != nil && l.made.id != "" && l.task != nil && l.made.key == madeKey(l.task) {
		id, goalSet = l.made.id, l.made.goal
	}
	a.DoErr(func(ctx context.Context, src client.Source) error {
		var err error
		if l.flow != nil {
			wf, ok := src.(client.WorkspaceAPI)
			if !ok {
				return client.ErrUnsupported
			}
			info, err := wf.StartWorkflow(ctx, *l.flow)
			if err != nil {
				return err
			}
			if info != nil && info.TaskID != "" {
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
			t, err := src.CreateTask(ctx, *l.task)
			if err == nil && t != nil {
				id = t.Lead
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
			*l.made = made{key: madeKey(l.task), id: id, goal: goalSet}
		}
		then(id, err)
	})
}

// moreOptions draws the folded options under New conversation's prompt.
func (s *Menu) moreOptions(c *ui.Context, p *nui.Page, w *client.Workspace) {
	k := nui.Tok(c)
	x := &s.x
	icon := "chevron.right"
	if x.open {
		icon = "chevron.down"
	}
	b := ui.ButtonBase(c.Key("newmenu-more")).AlignSelf(ui.Start).Gap(4).Padding(4, 2).Radius(nui.RBtn).AlignItems(ui.Center).
		Label(nui.T("More options")).Expanded(x.open)
	b.Children(func() {
		nui.Icon(c, icon, 12).TextColor(k.Text2)
		ui.Text(c, nui.T("More options")).FontSize(nui.FSSm).TextColor(k.Text2)
		if n := x.count(p.App); n > 0 && !x.open {
			ui.Text(c, "· "+strconv.Itoa(n)).FontSize(nui.FSSm).TextColor(k.Text3)
		}
	})
	if b.Clicked() {
		x.open = !x.open
	}
	if !x.open {
		return
	}
	x.prune(p.App)
	shape := x.shapeOf(p.App)
	ui.Column(c.Key("newmenu-more-body")).Gap(6).Children(func() {
		// Pictures and files, with the prompt.
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			if nui.Btn(c, nui.T("Attach images or files"), "paperclip", nui.BtnGhost, nui.BtnSm).Clicked() {
				x.ats.Pick(p.App, false)
			}
		})
		nui.AttachmentsView(c, &x.ats)

		// The team: a saved template, else a shape.
		tpls := allPresets(p.App)
		if len(tpls) > 0 {
			opts := []nui.Option{{Value: "", Label: nui.T("No template")}}
			for _, t := range tpls {
				opts = append(opts, nui.Option{Value: t.ID, Label: t.Name})
			}
			label(c, nui.T("Template"), "")
			if x.tpl != "" && s.rename == x.tpl {
				s.renameRow(c, p)
			} else {
				// The chosen template's ⋯ renames or deletes it here too:
				// a phone's list has no template rows to hold one.
				ui.Row(c).Gap(4).AlignItems(ui.Center).MinWidth(0).Children(func() {
					nui.Dropdown(c.Key("newmenu-tpl"), &x.tpl, opts, nui.DropdownOpts{Field: true}).Grow(1).MinWidth(0)
					if pr := findPreset(p.App, x.tpl); pr != nil {
						s.templateMenu(c, p, pr.ID, pr.Name)
					}
				})
			}
		}
		// Its branch.
		ph := "paddock/…"
		if pr := projectByPath(w, s.proj); pr != nil && pr.Branch != "" {
			ph = pr.Branch
		}
		label(c, nui.T("Branch (optional)"), nui.T("The branch its work starts from; empty: the project's current one."))
		nui.TextBox(c.Key("newmenu-branch"), &x.branch, ph).Font(nui.Mono)

		if shape == kSolo && x.tpl == "" {
			toggle(c, "newmenu-goal", &x.goal, nui.T("Work toward a goal"),
				nui.T("The prompt is the goal: it keeps at it, round after round, until the goal is met."))
			if x.goal {
				ui.Row(c).Gap(2).AlignItems(ui.Center).Children(func() {
					nui.TextBox(c.Key("newmenu-check"), &x.check, nui.T("Check command (optional)")).Font(nui.Mono).Grow(1).MinWidth(0).
						Tooltip(nui.T("Run in this folder; the goal is met only when it exits 0."))
					nui.Info(c, nui.T("Check command (optional)"), nui.T("Run in this folder; the goal is met only when it exits 0."))
				})
			}
		}
		if shape != kPipeline {
			toggle(c, "newmenu-review", &x.review, nui.T("Add a review"),
				nui.T("The reviewer looks when an agent reports done; its findings go back by themselves."))
			if x.review {
				var opts []nui.Option
				if x.advisor {
					opts = append(opts, nui.Option{Value: client.ReviewByAdvisor, Label: nui.T("Advisor"), Icon: "bubble"})
				}
				for _, pr := range Installed(w) {
					opts = append(opts, nui.Option{Value: pr.ID, Label: pr.Name, Logo: pr.Icon})
				}
				x.by = x.reviewer(w, s.prog)
				nui.Dropdown(c.Key("newmenu-by"), &x.by, opts, nui.DropdownOpts{Field: true, Label: nui.T("Reviewer")})
			}
			toggle(c, "newmenu-advisor", &x.advisor, nui.T("Add an advisor"),
				nui.T("A strong model the team consults; it only reads, and changes nothing."))
			if x.advisor {
				if programOf(w, x.advProg) == nil {
					x.advProg = advisorProgram(w)
				}
				var opts []nui.Option
				for _, pr := range Installed(w) {
					opts = append(opts, nui.Option{Value: pr.ID, Label: pr.Name, Logo: pr.Icon})
				}
				nui.Dropdown(c.Key("newmenu-adv"), &x.advProg, opts, nui.DropdownOpts{Field: true, Label: nui.T("Advisor")})
			}
		}
	})
}

// prune clears the options the team's type or template hides, so none
// is started, or counted, unseen: with a template there is no shape or
// worker count; a goal is for one agent with no template; a pipeline has
// no reviewer or advisor. A template since deleted is no template.
func (x *more) prune(a *nui.App) {
	if x.tpl != "" {
		loadPresets(a)
		if findPreset(a, x.tpl) == nil {
			x.tpl = ""
		}
	}
	if x.tpl != "" {
		x.shape, x.workers = "", 0
	}
	shape := x.shapeOf(a)
	if shape != kLeadWorkers {
		x.workers = 0
	}
	if shape != kSolo || x.tpl != "" {
		x.goal, x.check = false, ""
	}
	if shape == kPipeline {
		x.review, x.by, x.advisor, x.advProg = false, "", false, ""
	}
}

// count is how many options are set (and shown, once opened), shown by
// the folded disclosure.
func (x *more) count(a *nui.App) int {
	x.prune(a)
	n := len(x.ats.List)
	for _, on := range []bool{x.tpl != "", x.shape != "" && x.shape != kSolo, strings.TrimSpace(x.branch) != "", x.goal, x.review, x.advisor} {
		if on {
			n++
		}
	}
	return n
}

// label is a field's label, its meaning behind the ⓘ beside it (SPEC
// §11.3): a hover tip on a computer, a sheet on a tap on a phone.
func label(c *ui.Context, text, tip string) {
	if tip == "" {
		nui.SectLabel(c, text)
		return
	}
	ui.Row(c).Gap(2).AlignItems(ui.Center).Children(func() {
		nui.SectLabel(c, text)
		nui.Info(c, text, tip)
	})
}

// toggle is a switch with its sentence, its meaning behind the ⓘ.
func toggle(c *ui.Context, key string, on *bool, text, tip string) {
	k := nui.Tok(c)
	ui.Row(c.Key(key)).Gap(4).MinHeight(32).AlignItems(ui.Center).Children(func() {
		ui.Text(c, text).FontSize(nui.FSSm).TextColor(k.Text).Shrink(1).MinWidth(0)
		if tip != "" {
			nui.Info(c, text, tip)
		}
		ui.Spacer(c)
		nui.Toggle(c, on).Label(text)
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

// allPresets are the saved templates the conversation can start from:
// teams and pipelines.
func allPresets(a *nui.App) []preset {
	loadPresets(a)
	var out []preset
	for _, p := range storeOf(a).presets {
		if isTeam(p.Shape) || p.Shape == kPipeline {
			out = append(out, p)
		}
	}
	return out
}

// shapeRow is the choice of what a conversation is: one agent, a lead with
// workers, or a pipeline, in view (not under More options). A saved
// template decides it instead, and the row is left out.
func (s *Menu) shapeRow(c *ui.Context, p *nui.Page) {
	x := &s.x
	if x.tpl != "" {
		return
	}
	cur := x.shapeOf(p.App)
	label(c, nui.T("Team"), nui.T("One agent; a lead that hands work to workers; or stages in order, each handing over by itself."))
	if nui.SegFull(c.Key("newmenu-shape"), &cur, []nui.Option{
		{Value: kSolo, Label: nui.T("Single agent")},
		{Value: kLeadWorkers, Label: nui.T("Lead + workers")},
		{Value: kPipeline, Label: nui.T("Pipeline")},
	}).Changed() {
		x.shape = cur
		x.prune(p.App)
	}
	if cur == kLeadWorkers {
		n := strconv.Itoa(max(x.workers, 2))
		var opts []nui.Option
		for i := 1; i <= 5; i++ {
			opts = append(opts, nui.Option{Value: strconv.Itoa(i), Label: nui.T("{0} workers", i)})
		}
		if nui.Dropdown(c.Key("newmenu-workers"), &n, opts, nui.DropdownOpts{Field: true}).Changed() {
			x.workers, _ = strconv.Atoi(n)
		}
	}
}
