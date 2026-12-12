package newtask

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// The page's kinds of workflow, by newtask.tsx's ids. The team kinds are
// the client's template names (the backend maps them to single /
// lead_workers / versions); the others are client.Workflow* kinds.
const (
	kSolo        = "solo"
	kLeadWorkers = "lead-workers"
	kVariants    = "variants"
	kAdvised     = client.TemplateAdvised // an executor and its advisor (advisor.go)
	// kGoal starts one agent on a goal (the session's goal: the
	// program's own where it has one, else Paddock's rounds). Its id is the
	// "Loop until done" card's, which it replaces.
	kGoal     = "loop"
	kPipeline = "pipeline"
	// kAuto is the automatic rule's card: it opens the Rules page's
	// editor (rules.go autoRule). Schedules, event triggers and watches
	// are rules now.
	kAuto = "auto"
)

func isTeam(k string) bool { return k == kSolo || k == kLeadWorkers || k == kVariants || k == kAdvised }

var backendKind = map[string]string{
	kSolo: client.WorkflowSingle, kLeadWorkers: client.WorkflowLeadWorkers, kVariants: client.WorkflowVersions,
	kPipeline: client.WorkflowPipeline,
}

type stage struct {
	Name    string
	Members []client.Member
}

// preset is a saved custom workflow, kept between launches (prefs.go).
type preset struct {
	ID, Name string
	Shape    string
	Members  []client.Member
	Stages   []stage
	// Advisor is the team's advisor (nil: none, as in the templates saved
	// before there were advisors).
	Advisor *client.AdvisorSpec `json:",omitempty"`
	// Names and Duties are its agents' (one each of Members), saved from
	// the Graph's drafts; nil when saved from this page.
	Names  []string `json:",omitempty"`
	Duties []string `json:",omitempty"`
}

// presets are the templates saved.

type workflow struct {
	ID, Kind, Name, Desc string // Name and Desc in English
	Group                string // its group of cards: gShape, gGoal, gAuto
	Preset               *preset
}

// The card groups, by their labels (English).
const (
	gShape = "Team shape"
	gGoal  = "Goal"
	gAuto  = "Automatic"
)

// groups are the card groups in order.
var groups = []string{gShape, gGoal, gAuto}

var builtins = []workflow{
	{ID: kSolo, Kind: kSolo, Group: gShape, Name: "Single agent", Desc: "One agent and its sub-agents"},
	{ID: kLeadWorkers, Kind: kLeadWorkers, Group: gShape, Name: "Lead + workers", Desc: "A lead hands out work to workers of any vendor"},
	{ID: kVariants, Kind: kVariants, Group: gShape, Name: "Best of versions", Desc: "Several make a version, the lead picks the best"},
	{ID: kAdvised, Kind: kAdvised, Group: gShape, Name: "Executor + advisor", Desc: "A fast agent works. A strong one advises."},
	{ID: kPipeline, Kind: kPipeline, Group: gShape, Name: "Pipeline", Desc: "Stages in order, handing over by themselves"},
	{ID: kGoal, Kind: kGoal, Group: gGoal, Name: "Work toward a goal", Desc: "One agent keeps at it until the goal is met"},
	{ID: kAuto, Kind: kAuto, Group: gAuto, Name: "Automatic rule", Desc: "Starts work by itself: at a time, on an event, or when an agent finishes"},
}

func allWorkflows(a *nui.App) []workflow {
	out := append([]workflow{}, builtins...)
	for i := range pageStateOf(a).presets {
		p := &pageStateOf(a).presets[i]
		if !isTeam(p.Shape) && p.Shape != kPipeline {
			continue // a review loop, schedule… saved before they went
		}
		out = append(out, workflow{ID: "preset:" + p.ID, Kind: p.Shape, Group: gShape, Name: p.Name, Preset: p})
	}
	return out
}

func builtinName(kind string) string {
	for _, b := range builtins {
		if b.Kind == kind {
			return b.Name
		}
	}
	return kind
}

// image is a picture going with the prompt.
type image struct {
	data, mime string // base64
	img        ui.ImageSource
}

// form is the page's state (newtask.tsx's useStates).
type form struct {
	app    *nui.App
	inited bool
	// parent is the running agent the new ones work under and report to
	// (/new?parent=id: a tree row's "＋", "Add an agent…"); its project
	// is theirs, and they start as its teammates (client.TeamAPI.AddAgent).
	// asked is the query the form was set up for.
	parent, asked string

	title, prompt string
	check         string // the goal's optional check command
	images        []image
	project       string // a project id, or "new"
	newPath       string
	projQ         string           // the project list's search
	pick          nui.FolderPicker // the new project's folder (folders.go)
	branch        string
	wfID          string
	members       []client.Member
	stages        []stage
	adv           advisor    // the advisor: always with kAdvised, else when on (advisor.go)
	rev           reviewWhen // "Add a review" (review.go)

	saving    *string // the template's name while saving one
	renaming  *rename // a template's new name, while renaming it
	busy      bool
	err, note string
	created   *client.WorkflowInfo
}

func newForm() form {
	return form{wfID: kSolo, adv: advisor{spec: client.DefaultAdvisorSpec()}}
}

func trim(s string) string { return strings.TrimSpace(s) }

func (f *form) workflow() workflow {
	for _, x := range allWorkflows(f.app) {
		if x.ID == f.wfID {
			return x
		}
	}
	return builtins[0]
}

// kind is the workflow the choices make: a team of one is a single agent,
// a single agent given workers is a lead with workers.
func (f *form) kind() string {
	wf := f.workflow()
	if !isTeam(wf.Kind) || wf.Kind == kAdvised {
		return wf.Kind
	}
	if len(f.members) <= 1 {
		return kSolo
	}
	if wf.Kind == kSolo {
		return kLeadWorkers
	}
	return wf.Kind
}

// team is the team each member row edits: the kind's; "" for the others.
func (f *form) team() string {
	if k := f.kind(); isTeam(k) {
		return k
	}
	return ""
}

// ── Agents by default ───────────────────────────────────────

var preferred = []string{"claude", "codex", "antigravity", "opencode", "kimi"}

// fromDefaults is a member as the program's defaults have it (the Agent
// programs page); its mode is one of Paddock's (ask when the program has
// none set).
func fromDefaults(w *client.Workspace, role, program string) client.Member {
	d := w.Defaults[program]
	m := client.Member{Role: client.Role(role), Program: program, Model: d.Model, Device: d.Device, Mode: nui.EffectiveMode(w, program, d.Mode),
		Effort: d.Effort, Direct: d.Direct}
	if p := programOf(w, program); p != nil {
		if m.Model == "" {
			m.Model = p.Model
		}
		if m.Device == "" {
			m.Device = p.Device
		}
	}
	return m
}

func installed(w *client.Workspace) []client.Program {
	var out []client.Program
	for _, p := range w.Programs {
		if p.Installed {
			out = append(out, p)
		}
	}
	return out
}

func picker(w *client.Workspace) func(i int) string {
	progs := installed(w)
	return func(i int) string {
		if i < len(preferred) {
			for _, p := range progs {
				if p.ID == preferred[i] {
					return p.ID
				}
			}
		}
		if len(progs) == 0 {
			return ""
		}
		return progs[i%len(progs)].ID
	}
}

// nth is the i-th installed program, round the list.
func nth(w *client.Workspace, i int) string {
	progs := installed(w)
	if len(progs) == 0 {
		return ""
	}
	return progs[i%len(progs)].ID
}

// worker is a new agent of program under lead: it takes the lead's mode,
// as far as the program takes it.
func worker(w *client.Workspace, lead []client.Member, program string) client.Member {
	m := fromDefaults(w, "worker", program)
	if len(lead) > 0 {
		m.Mode = nui.EffectiveMode(w, program, lead[0].Mode)
	}
	return m
}

// teamFor is a new team of kind; its workers take the lead's mode.
func teamFor(w *client.Workspace, kind string) []client.Member {
	ms := teamOf(w, kind)
	for i := 1; i < len(ms); i++ {
		ms[i].Mode = nui.EffectiveMode(w, ms[i].Program, ms[0].Mode)
	}
	return ms
}

func teamOf(w *client.Workspace, kind string) []client.Member {
	pick := picker(w)
	lead := fromDefaults(w, "lead", pick(0))
	switch kind {
	case kSolo:
		return []client.Member{lead}
	case kAdvised:
		// The executor: the second of the preferred, so that by default
		// another vendor than the advisor's does the work.
		return []client.Member{fromDefaults(w, "lead", pick(1))}
	case kLeadWorkers:
		return []client.Member{lead, fromDefaults(w, "worker", pick(1)), fromDefaults(w, "worker", pick(2))}
	}
	return []client.Member{lead, fromDefaults(w, "worker", pick(0)), fromDefaults(w, "worker", pick(1)), fromDefaults(w, "worker", pick(2))}
}

func membersFor(w *client.Workspace, wf workflow) []client.Member {
	if wf.Preset != nil {
		var out []client.Member
		for i, m := range wf.Preset.Members {
			if programOf(w, m.Program) != nil {
				out = append(out, m)
				continue
			}
			role := string(m.Role)
			if i == 0 {
				role = "lead"
			}
			out = append(out, fromDefaults(w, role, nth(w, 0)))
		}
		return out
	}
	pick := picker(w)
	switch wf.Kind {
	case kGoal:
		return []client.Member{fromDefaults(w, "lead", pick(0))}
	case kPipeline:
		return nil
	}
	return teamFor(w, wf.Kind)
}

func stagesFor(w *client.Workspace, wf workflow) []stage {
	if wf.Preset != nil && wf.Preset.Stages != nil {
		return copyStages(wf.Preset.Stages)
	}
	pick := picker(w)
	var out []stage
	for _, s := range []struct {
		name string
		i    int
	}{{"Plan", 0}, {"Build", 1}, {"Test", 0}, {"Review", 2}} {
		out = append(out, stage{Name: nui.T(s.name), Members: []client.Member{fromDefaults(w, "worker", pick(s.i))}})
	}
	return out
}

func copyStages(ss []stage) []stage {
	out := make([]stage, len(ss))
	for i, s := range ss {
		out[i] = stage{Name: s.Name, Members: append([]client.Member{}, s.Members...)}
	}
	return out
}

// ── Checks ──────────────────────────────────────────────────

// path is the project's folder.
func (f *form) path(w *client.Workspace) string {
	if f.project == "new" {
		return trim(f.newPath)
	}
	for _, p := range w.Projects {
		if p.ID == f.project {
			return p.Path
		}
	}
	return ""
}

// setAll gives every agent mode, as far as its program takes it.
func (f *form) setAll(w *client.Workspace, mode string) {
	for i := range f.members {
		f.members[i].Mode = nui.EffectiveMode(w, f.members[i].Program, mode)
	}
	for _, s := range f.stages {
		for i := range s.Members {
			s.Members[i].Mode = nui.EffectiveMode(w, s.Members[i].Program, mode)
		}
	}
}

// fixModes makes every agent's mode the one its row shows.
func (f *form) fixModes(w *client.Workspace) {
	for i := range f.members {
		f.members[i].Mode = nui.EffectiveMode(w, f.members[i].Program, f.members[i].Mode)
	}
	for _, s := range f.stages {
		for i := range s.Members {
			s.Members[i].Mode = nui.EffectiveMode(w, s.Members[i].Program, s.Members[i].Mode)
		}
	}
}

// permParts say the agents' permissions in one line: one word when
// they are all the same, else the lead's, then how many of the others
// have each ("lead Ask before changes · 2 agents Auto-allow edits").
func (f *form) permParts() []string {
	ms := f.flat()
	if len(ms) == 0 {
		return nil
	}
	id := func(m client.Member) string { return nui.PermModeOf(m.Mode).ID }
	same := true
	for _, m := range ms[1:] {
		same = same && id(m) == id(ms[0])
	}
	if same {
		return []string{nui.T(nui.PermModeOf(ms[0].Mode).Label)}
	}
	var parts []string
	rest := ms
	if f.kind() != kPipeline {
		parts, rest = append(parts, nui.T("lead")+" "+nui.T(nui.PermModeOf(ms[0].Mode).Label)), ms[1:]
	}
	for _, md := range nui.PermModes {
		n := 0
		for _, m := range rest {
			if id(m) == md.ID {
				n++
			}
		}
		switch {
		case n == 1:
			parts = append(parts, nui.T("{0} agent", n)+" "+nui.T(md.Label))
		case n > 1:
			parts = append(parts, nui.T("{0} agents", n)+" "+nui.T(md.Label))
		}
	}
	return parts
}

func (f *form) flat() []client.Member {
	if f.kind() != kPipeline {
		return f.members
	}
	var out []client.Member
	for _, s := range f.stages {
		out = append(out, s.Members...)
	}
	return out
}

// missing says what keeps the form from starting, "" when nothing.
func (f *form) missing(w *client.Workspace) string {
	k := f.kind()
	switch {
	case f.parent != "" && len(f.members) == 0:
		return nui.T("Add an agent.")
	case f.parent != "" && trim(f.prompt) == "":
		return nui.T("Say what it should do.")
	case f.parent != "":
		return "" // its project is the parent's, chosen by no one here
	case f.path(w) == "":
		return nui.T("Choose a project first.")
	case len(f.flat()) == 0:
		return nui.T("Add an agent.")
	case trim(f.prompt) == "" && k == kGoal:
		return nui.T("Say what should be true when it is done.")
	case trim(f.prompt) == "" && (k == kVariants || k == kPipeline):
		// each version, each stage is started on the task
		return nui.T("Versions and pipelines need the task: write it in the prompt.")
	}
	return ""
}

// spec is what the form starts, for the workflows that are not one team.
func (f *form) spec(w *client.Workspace) client.WorkflowSpec {
	k := f.kind()
	s := client.WorkflowSpec{Kind: backendKind[k], Title: f.title, Prompt: f.prompt, Images: f.imageInputs(),
		ProjectPath: f.path(w), Branch: trim(f.branch), Members: f.flat()}
	if k == kPipeline {
		for _, st := range f.stages {
			s.Stages = append(s.Stages, client.StageSpec{Name: st.Name, Members: st.Members})
		}
	}
	return s
}

func (f *form) imageInputs() []client.ImageInput {
	var out []client.ImageInput
	for _, im := range f.images {
		out = append(out, client.ImageInput{Data: im.data, Mime: im.mime})
	}
	return out
}
