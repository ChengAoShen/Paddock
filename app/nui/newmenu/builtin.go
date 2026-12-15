package newmenu

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"

	"paddock/app/client"
	"paddock/app/nui"
)

// The template area of "＋ New" (a team grows with its work; there is no
// shape to choose up front): four ready-made templates, the person's own
// saved ones, and the ones shared with them. A template makes drafts on
// the board, set up before they launch.

// Builtin is a ready-made template: its key and words.
type Builtin struct{ Key, Label, Hint, Icon string }

// Builtins are the four ready-made templates.
var Builtins = []Builtin{
	{"single", "Single", "One agent", "person.crop.circle"},
	{"lead", "Lead + workers", "A lead that hands work to two workers", "circle.hexagongrid"},
	{"versions", "Versions", "Two agents try the task; a lead keeps the best", "branch"},
	{"advised", "Executor + advisor", "An agent and an advisor it consults", "suggest"},
}

// BuiltinDrafts are the drafts a ready-made template makes, the first the
// lead of the rest.
func BuiltinDrafts(key string) []client.Draft {
	switch key {
	case "single":
		return []client.Draft{{}}
	case "lead":
		return []client.Draft{{Name: nui.T("Lead"), MayDelegate: true, MayMerge: true, Duty: nui.T("Splits the work, hands it out and merges it.")},
			{Name: nui.T("Worker 1")}, {Name: nui.T("Worker 2")}}
	case "advised":
		return []client.Draft{{Name: nui.T("Executor")},
			{Name: nui.T("Advisor"), Role: client.DraftAdvisor, Mode: "plan", ReadOnly: true, Duty: nui.T("Reads its work and advises; changes nothing.")}}
	case "versions":
		return []client.Draft{{Name: nui.T("Lead"), MayDelegate: true, MayMerge: true, Duty: nui.T("Compares the versions and keeps the best.")},
			{Name: nui.T("Version A"), Duty: nui.T("Tries its own version of the task.")},
			{Name: nui.T("Version B"), Duty: nui.T("Tries its own version of the task.")}}
	}
	return nil
}

// ── Sharing ──
//
// A saved template is shared as a line of text (copied, sent any way,
// pasted in ＋ New): its agents' programs, models, roles, names and
// duties, its advisor. Never a machine, a secret or the bypass mode: the
// person who pastes it sets those up.

const sharePrefix = "paddock-template:"

// shared is a template as it travels.
type shared struct {
	V       int           `json:"v"`
	Name    string        `json:"name"`
	Agents  []sharedAgent `json:"agents"`
	Advisor *sharedAgent  `json:"advisor,omitempty"`
}

type sharedAgent struct {
	Program string `json:"program,omitempty"`
	Model   string `json:"model,omitempty"`
	Effort  string `json:"effort,omitempty"`
	Mode    string `json:"mode,omitempty"`
	Role    string `json:"role,omitempty"`
	Name    string `json:"name,omitempty"`
	Duty    string `json:"duty,omitempty"`
}

// safeMode is a mode a template may carry: never bypass (免审批).
func safeMode(m string) string {
	if client.PermMode(m) == "bypass" {
		return ""
	}
	return m
}

// ShareCode is a saved team template as one line to send.
func ShareCode(t Template) string {
	s := shared{V: 1, Name: t.Name}
	for _, a := range t.Agents {
		s.Agents = append(s.Agents, sharedAgent{Program: a.Program, Model: a.Model, Effort: a.Effort, Mode: safeMode(a.Mode),
			Role: string(a.Role), Name: a.Name, Duty: a.Duty})
	}
	if t.Advisor != nil {
		s.Advisor = &sharedAgent{Program: t.Advisor.Program, Model: t.Advisor.Model}
	}
	b, _ := json.Marshal(s)
	return sharePrefix + base64.RawURLEncoding.EncodeToString(b)
}

// errNotTemplate is what a paste that holds no template says.
var errNotTemplate = errors.New("not a template")

// readShareCode reads a line ShareCode made (spaces and a line break
// around it are fine).
func readShareCode(text string) (shared, error) {
	var s shared
	text = strings.TrimSpace(text)
	i := strings.Index(text, sharePrefix)
	if i < 0 {
		return s, errNotTemplate
	}
	code := strings.Fields(text[i+len(sharePrefix):])
	if len(code) == 0 {
		return s, errNotTemplate
	}
	b, err := base64.RawURLEncoding.DecodeString(code[0])
	if err != nil || json.Unmarshal(b, &s) != nil || len(s.Agents) == 0 || len(s.Agents) > 64 {
		return shared{}, errNotTemplate
	}
	s.Name = strings.TrimSpace(s.Name)
	if s.Name == "" {
		s.Name = nui.T("Shared template")
	}
	return s, nil
}

// ImportTemplate saves a pasted template among the person's, marked as
// shared with them; its id.
func ImportTemplate(a *nui.App, text string) (string, error) {
	s, err := readShareCode(text)
	if err != nil {
		return "", errors.New(nui.T("The clipboard holds no Paddock template. Copy the whole line that starts with paddock-template:"))
	}
	var agents []TemplateAgent
	for _, x := range s.Agents {
		agents = append(agents, TemplateAgent{Member: client.Member{Program: x.Program, Model: x.Model, Effort: x.Effort, Mode: safeMode(x.Mode),
			Role: client.Role(x.Role)}, Name: x.Name, Duty: x.Duty})
	}
	var adv *client.AdvisorSpec
	if s.Advisor != nil {
		spec := client.DefaultAdvisorSpec()
		spec.Program, spec.Model = s.Advisor.Program, s.Advisor.Model
		adv = &spec
	}
	id := SaveTemplate(a, s.Name, agents, adv)
	if p := findPreset(a, id); p != nil {
		p.Shared = true
		persistPresets(a)
	}
	return id, nil
}
