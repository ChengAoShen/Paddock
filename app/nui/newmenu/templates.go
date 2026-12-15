package newmenu

import (
	"crypto/rand"
	"encoding/hex"
	"strconv"
	"strings"
	"time"

	"paddock/app/client"
	"paddock/app/nui"
)

// The saved team templates, kept between launches through the App's
// SavePref: the "＋ New" menus make their drafts, a Graph card's "Save as
// template" adds one. Their key and form are kept as they were first
// saved (pipelines included).

// The shapes a template was saved with.
const (
	kSolo        = "solo"
	kLeadWorkers = "lead-workers"
	kVariants    = "variants"
	kAdvised     = client.TemplateAdvised
	kPipeline    = "pipeline"
)

func isTeam(k string) bool { return k == kSolo || k == kLeadWorkers || k == kVariants || k == kAdvised }

type stage struct {
	Name    string
	Members []client.Member
}

// preset is a saved template, as kept.
type preset struct {
	ID, Name string
	Shape    string
	Members  []client.Member
	Stages   []stage
	Advisor  *client.AdvisorSpec `json:",omitempty"`
	Names    []string            `json:",omitempty"`
	Duties   []string            `json:",omitempty"`
	// Shared: pasted from someone else's (builtin.go), not made here.
	Shared bool `json:",omitempty"`
}

type store struct {
	loaded  bool
	presets []preset
}

func storeOf(a *nui.App) *store {
	return nui.StateOf[store](a, "newmenu.templates", nil)
}

const templatesPref = "newtask.templates"

// loadPresets reads the templates saved for a, once per App.
func loadPresets(a *nui.App) {
	if storeOf(a).loaded {
		return
	}
	storeOf(a).loaded = true
	var saved []preset
	if a.LoadPref(templatesPref, &saved) {
		storeOf(a).presets = saved
	}
}

func persistPresets(a *nui.App) {
	loadPresets(a)
	a.SavePref(templatesPref, storeOf(a).presets)
}

// newPresetID is a template's id: unique across launches (a counter
// started again each launch would give a saved one's id to the next).
func newPresetID() string {
	var b [6]byte
	if _, err := rand.Read(b[:]); err != nil {
		return strconv.FormatInt(time.Now().UnixNano(), 36)
	}
	return hex.EncodeToString(b[:])
}

func findPreset(a *nui.App, id string) *preset {
	for i := range storeOf(a).presets {
		if storeOf(a).presets[i].ID == id {
			return &storeOf(a).presets[i]
		}
	}
	return nil
}

// TemplateAgent is one agent of a template: how it runs, and its name and
// duty (the Graph's drafts have them; a menu's members do not).
type TemplateAgent struct {
	client.Member
	Name, Duty string
}

// Template is a saved template as other pages see it.
type Template struct {
	ID, Name string
	// Team: a team of agents, the first the lead of the rest (not a
	// pipeline of stages): the Graph can make its drafts.
	Team    bool
	Agents  []TemplateAgent
	Advisor *client.AdvisorSpec
	Shared  bool // pasted from someone else's
}

func (p *preset) template() Template {
	t := Template{ID: p.ID, Name: p.Name, Team: isTeam(p.Shape), Advisor: p.Advisor, Shared: p.Shared}
	for i, m := range p.Members {
		ta := TemplateAgent{Member: m}
		if i < len(p.Names) {
			ta.Name = p.Names[i]
		}
		if i < len(p.Duties) {
			ta.Duty = p.Duties[i]
		}
		t.Agents = append(t.Agents, ta)
	}
	return t
}

// Templates are the templates saved, in their order.
func Templates(a *nui.App) []Template {
	loadPresets(a)
	var out []Template
	for i := range storeOf(a).presets {
		p := &storeOf(a).presets[i]
		if isTeam(p.Shape) || p.Shape == kPipeline {
			out = append(out, p.template())
		}
	}
	return out
}

// SaveTemplate saves a team as a new template ("Save as template…" on a
// team); its id. A template keeps how its agents run, never where (the
// machine) nor the bypass mode: whoever starts it sets those.
func SaveTemplate(a *nui.App, name string, agents []TemplateAgent, advisor *client.AdvisorSpec) string {
	loadPresets(a)
	pr := preset{ID: newPresetID(), Name: strings.TrimSpace(name), Shape: kSolo, Advisor: advisor}
	named := false
	for i, ag := range agents {
		m := ag.Member
		m.Mode = safeMode(m.Mode)
		switch {
		case i == 0:
			m.Role = client.RoleLead
		case m.Role != client.RoleReviewer:
			m.Role = client.RoleWorker
		}
		pr.Members = append(pr.Members, m)
		pr.Names = append(pr.Names, ag.Name)
		pr.Duties = append(pr.Duties, ag.Duty)
		named = named || ag.Name != "" || ag.Duty != ""
	}
	if !named {
		pr.Names, pr.Duties = nil, nil
	}
	switch {
	case len(pr.Members) > 1:
		pr.Shape = kLeadWorkers
	case advisor != nil:
		pr.Shape = kAdvised
	}
	storeOf(a).presets = append(storeOf(a).presets, pr)
	a.SavePref(templatesPref, storeOf(a).presets)
	return pr.ID
}

// TemplateByID is a saved template by its id.
func TemplateByID(a *nui.App, id string) (Template, bool) {
	loadPresets(a)
	if p := findPreset(a, id); p != nil {
		return p.template(), true
	}
	return Template{}, false
}

// RenameTemplate renames a saved template.
func RenameTemplate(a *nui.App, id, name string) bool {
	loadPresets(a)
	name = strings.TrimSpace(name)
	p := findPreset(a, id)
	if p == nil || name == "" {
		return false
	}
	p.Name = name
	a.SavePref(templatesPref, storeOf(a).presets)
	return true
}

// DeleteTemplate removes a saved template.
func DeleteTemplate(a *nui.App, id string) {
	loadPresets(a)
	removePreset(a, id)
	a.SavePref(templatesPref, storeOf(a).presets)
}

func removePreset(a *nui.App, id string) {
	out := storeOf(a).presets[:0:0]
	for _, p := range storeOf(a).presets {
		if p.ID != id {
			out = append(out, p)
		}
	}
	storeOf(a).presets = out
}

// TemplateDrafts are the drafts a team template makes, for the Graph: the
// first the lead of the rest, its advisor last. A program not installed
// is left empty (the Graph gives those its default).
func TemplateDrafts(w *client.Workspace, t Template) []client.Draft {
	if !t.Team {
		return nil
	}
	var ds []client.Draft
	for i, ag := range t.Agents {
		m := ag.Member
		d := client.Draft{Name: ag.Name, Duty: ag.Duty, Program: m.Program, Model: m.Model, Effort: m.Effort, Device: m.Device, Mode: m.Mode}
		if programOf(w, m.Program) == nil {
			d.Program, d.Model, d.Effort, d.Device = "", "", "", ""
		}
		switch {
		case i == 0 && len(t.Agents) > 1:
			d.MayDelegate, d.MayMerge = true, true
		case m.Role == client.RoleReviewer:
			d.Role, d.ReadOnly = client.DraftReviewer, true
		}
		ds = append(ds, d)
	}
	if a := t.Advisor; a != nil && len(ds) > 0 {
		d := client.Draft{Name: nui.T("Advisor"), Role: client.DraftAdvisor, Mode: "plan", ReadOnly: true,
			Duty: nui.T("Reads its work and advises; changes nothing."), Program: a.Program, Model: a.Model}
		if programOf(w, a.Program) == nil {
			d.Program, d.Model = "", ""
		}
		ds = append(ds, d)
	}
	return ds
}

// TemplateHint lists a template's agents: their names, else programs.
func TemplateHint(w *client.Workspace, t Template) string {
	var names []string
	for _, a := range t.Agents {
		n := a.Name
		if n == "" {
			n = a.Program
			if p := programOf(w, a.Program); p != nil && p.Name != "" {
				n = p.Name
			}
		}
		names = append(names, n)
	}
	if t.Advisor != nil {
		names = append(names, nui.T("Advisor"))
	}
	return strings.Join(names, " · ")
}
