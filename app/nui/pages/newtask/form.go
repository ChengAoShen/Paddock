package newtask

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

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
	kReview   = "review"
	kPipeline = "pipeline"
	// kAuto is the automatic rule's card: it opens the Rules page's
	// editor (rules.go autoRule). Schedules, event triggers and watches
	// are rules now; their kinds stay for the steps that still draw them.
	kAuto     = "auto"
	kSchedule = "schedule"
	kTrigger  = "trigger"
	kWatch    = "watch"
)

func isTeam(k string) bool { return k == kSolo || k == kLeadWorkers || k == kVariants || k == kAdvised }

var backendKind = map[string]string{
	kSolo: client.WorkflowSingle, kLeadWorkers: client.WorkflowLeadWorkers, kVariants: client.WorkflowVersions,
	kReview: client.WorkflowReview, kPipeline: client.WorkflowPipeline,
	kSchedule: client.WorkflowSchedule, kTrigger: client.WorkflowTrigger, kWatch: client.WorkflowWatch,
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
}

// presets are the templates saved.
var presets []preset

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
	// Left as they are until reviews (one action) and rules replace them.
	{ID: kReview, Kind: kReview, Group: gShape, Name: "Implement + review loop", Desc: "One writes, another reviews, until it passes"},
	{ID: kPipeline, Kind: kPipeline, Group: gShape, Name: "Pipeline", Desc: "Stages in order, handing over by themselves"},
	{ID: kGoal, Kind: kGoal, Group: gGoal, Name: "Work toward a goal", Desc: "One agent keeps at it until the goal is met"},
	{ID: kAuto, Kind: kAuto, Group: gAuto, Name: "Automatic rule", Desc: "Starts work by itself: at a time, on an event, or when an agent finishes"},
}

func allWorkflows() []workflow {
	out := append([]workflow{}, builtins...)
	for i := range presets {
		p := &presets[i]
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
	bmp        *ui.Bitmap
}

// form is the page's state (newtask.tsx's useStates).
type form struct {
	inited bool

	title, prompt string
	images        []image
	project       string // a project id, or "new"
	newPath       string
	pick          *folderPicker // the folder picker, while open (folders.go)
	noPicker      bool          // the Hub cannot list folders: the path is typed
	branch        string
	wfID          string
	members       []client.Member
	stages        []stage
	perm          string
	adv           advisor // the advisor: always with kAdvised, else when on (advisor.go)

	// Workflow rules.
	maxRounds                   string // as typed; "" is no limit
	starts                      string // the team a schedule or trigger starts
	mode                        string // the schedule builder: daily | weekdays | hours | raw
	at                          time.Time
	hours, raw                  string
	missed, tz                  string
	source, filter, target, ref string
	saving                      *string // the template's name while saving one
	busy                        bool
	err, note                   string
	created                     *client.WorkflowInfo
}

func newForm() form {
	now := time.Now()
	return form{
		wfID: kSolo, perm: "auto-edit", maxRounds: "5",
		starts: kSolo, mode: "daily", at: time.Date(now.Year(), now.Month(), now.Day(), 3, 0, 0, 0, time.Local),
		hours: "6", raw: "0 3 * * *", missed: "skip", tz: localZone(), source: "ci_failed", target: "pr",
		adv: advisor{spec: client.DefaultAdvisorSpec()},
	}
}

func trim(s string) string { return strings.TrimSpace(s) }

func atoi(s string) int {
	n, err := strconv.Atoi(trim(s))
	if err != nil || n < 0 {
		return 0
	}
	return n
}

func (f *form) workflow() workflow {
	for _, x := range allWorkflows() {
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

// team is the team each member row edits: the kind's, or what a schedule
// or trigger starts; "" for the others.
func (f *form) team() string {
	k := f.kind()
	switch {
	case isTeam(k):
		return k
	case k == kSchedule || k == kTrigger:
		if len(f.members) <= 1 {
			return kSolo
		}
		if f.starts == kSolo {
			return kLeadWorkers
		}
		return f.starts
	}
	return ""
}

// ── Agents by default ───────────────────────────────────────

var preferred = []string{"claude", "codex", "antigravity", "opencode", "kimi"}

// fromDefaults is a member as the program's defaults have it (the Agent
// programs page).
func fromDefaults(w *client.Workspace, role, program string) client.Member {
	d := w.Defaults[program]
	m := client.Member{Role: client.Role(role), Program: program, Model: d.Model, Device: d.Device, Mode: d.Mode, Effort: d.Effort, Direct: d.Direct}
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

func teamFor(w *client.Workspace, kind string) []client.Member {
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

func membersFor(w *client.Workspace, wf workflow, starts string) []client.Member {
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
	case kGoal, kWatch:
		return []client.Member{fromDefaults(w, "lead", pick(0))}
	case kReview:
		return []client.Member{fromDefaults(w, "lead", pick(1)), fromDefaults(w, "reviewer", pick(0))}
	case kPipeline:
		return nil
	case kSchedule, kTrigger:
		return teamFor(w, starts)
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

// ── The schedule ────────────────────────────────────────────

// cron is the builder's expression (cron.ts planCron).
func (f *form) cron() string {
	h, m := f.at.Hour(), f.at.Minute()
	switch f.mode {
	case "daily":
		return fmt.Sprintf("%d %d * * *", m, h)
	case "weekdays":
		return fmt.Sprintf("%d %d * * 1-5", m, h)
	case "hours":
		n := min(23, max(1, atoi(f.hours)))
		return fmt.Sprintf("0 */%d * * *", n)
	}
	return trim(f.raw)
}

// cronErr says what is wrong with the expression, "" when nothing.
func (f *form) cronErr() string {
	expr := f.cron()
	if len(strings.Fields(expr)) != 5 {
		return nui.T("A cron expression has 5 fields: minute hour day month weekday.")
	}
	if _, err := client.ParseCron(expr); err != nil {
		return err.Error()
	}
	return ""
}

// nextRuns are the expression's next n times, in the machine's time.
func (f *form) nextRuns(n int) []time.Time {
	c, err := client.ParseCron(f.cron())
	if err != nil {
		return nil
	}
	var out []time.Time
	t := time.Now()
	for len(out) < n {
		t = c.Next(t)
		if t.IsZero() {
			break
		}
		out = append(out, t)
	}
	return out
}

// localZone is the machine's time zone by its IANA name.
func localZone() string {
	if tz := os.Getenv("TZ"); tz != "" && !strings.HasPrefix(tz, ":") {
		return tz
	}
	if l, err := os.Readlink("/etc/localtime"); err == nil {
		if i := strings.Index(l, "zoneinfo/"); i >= 0 {
			return l[i+len("zoneinfo/"):]
		}
	}
	if n := time.Local.String(); n != "Local" && n != "" {
		return n
	}
	return "UTC"
}

// zones are the time zones a schedule can use: the machine's, then the
// common ones.
func zones() []string {
	list := []string{"UTC", "America/Los_Angeles", "America/Denver", "America/Chicago", "America/New_York", "America/Sao_Paulo",
		"Europe/London", "Europe/Paris", "Europe/Berlin", "Europe/Moscow", "Africa/Cairo", "Asia/Dubai", "Asia/Kolkata",
		"Asia/Singapore", "Asia/Shanghai", "Asia/Hong_Kong", "Asia/Taipei", "Asia/Tokyo", "Asia/Seoul", "Australia/Sydney", "Pacific/Auckland"}
	lz := localZone()
	for _, z := range list {
		if z == lz {
			return list
		}
	}
	return append([]string{lz}, list...)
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
	case f.path(w) == "":
		return nui.T("Choose a project first.")
	case len(f.flat()) == 0:
		return nui.T("Add an agent.")
	case k == kSchedule && f.cronErr() != "":
		return f.cronErr()
	case k == kWatch && trim(f.ref) == "":
		return nui.T("Say what to watch.")
	case trim(f.prompt) == "" && k != kSolo:
		return nui.T("Write a prompt to start.")
	}
	return ""
}

// spec is what the form starts, for the workflows that are not one team.
func (f *form) spec(w *client.Workspace) client.WorkflowSpec {
	k := f.kind()
	s := client.WorkflowSpec{Kind: backendKind[k], Title: f.title, Prompt: f.prompt, Images: f.imageInputs(),
		ProjectPath: f.path(w), Branch: trim(f.branch), Permission: f.perm, Members: f.flat()}
	switch k {
	case kReview:
		s.Limits = &client.WorkflowLimits{MaxRounds: atoi(f.maxRounds)}
	case kPipeline:
		for _, st := range f.stages {
			s.Stages = append(s.Stages, client.StageSpec{Name: st.Name, Members: st.Members})
		}
	case kSchedule:
		s.Cron, s.Missed, s.TZ = f.cron(), f.missed, f.tz
	case kTrigger:
		s.Trigger = &client.TriggerSpec{Source: f.source, Filter: trim(f.filter)}
	case kWatch:
		s.Watch = &client.WatchSpec{Target: f.target, Ref: trim(f.ref), OnChange: f.prompt}
	}
	if k == kSchedule || k == kTrigger {
		t := f.team()
		if t == "" {
			t = kSolo
		}
		s.Starts = backendKind[t]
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
