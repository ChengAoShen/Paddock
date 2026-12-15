package agents

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// ── What the agent offers ───────────────────────────────────

// knownModes and knownEfforts stand in until a session of the agent has
// run and reported its own (Program.Reported): Claude Code's and Codex's
// are those of Paddock's drivers of them.
var knownModes = map[string][][2]string{
	"claude": {{"default", "Ask"}, {"acceptEdits", "Accept edits"}, {"plan", "Plan only"}, {"auto", "Auto"}, {"bypassPermissions", "Bypass"}},
	"codex":  {{"read-only", "Read only"}, {"auto", "Auto"}, {"agent", "Auto review"}, {"full-access", "Full access"}},
	// From the programs' documentation (GOOSE_MODE; agy --mode).
	"goose":       {{"auto", "Auto"}, {"approve", "Approve"}, {"smart_approve", "Smart approve"}},
	"antigravity": {{"accept-edits", "Accept edits"}, {"auto", "Auto"}, {"plan", "Plan only"}},
}

var knownEfforts = map[string][]string{
	"claude": {"low", "medium", "high", "xhigh", "max"},
	"codex":  {"low", "medium", "high", "xhigh", "max", "ultra"},
	// agy --effort: "low through max, depending on the model".
	"antigravity": {"low", "medium", "high", "max"},
}

// modesOf are the agent's own modes (id, label): as it last reported
// them, else the ones Paddock knows.
func modesOf(pr client.Program) [][2]string {
	if r := pr.Reported; r != nil && len(r.Modes) > 0 {
		out := make([][2]string, 0, len(r.Modes))
		for _, m := range r.Modes {
			name := m.Name
			if name == "" {
				name = m.ID
			}
			out = append(out, [2]string{m.ID, name})
		}
		return out
	}
	return knownModes[pr.ID]
}

// effortsOf are the agent's effort levels (id, label): its reported
// effort option's, else the ones it takes at launch, else the known ones.
func effortsOf(pr client.Program) [][2]string {
	if r := pr.Reported; r != nil {
		if o, ok := client.EffortOption(r.Options); ok && len(o.Choices) > 0 {
			out := make([][2]string, 0, len(o.Choices))
			for _, ch := range o.Choices {
				if ch.Value != "default" {
					out = append(out, [2]string{ch.Value, ch.Name})
				}
			}
			return out
		}
	}
	ids := pr.Tunable.Efforts
	if len(ids) == 0 {
		ids = knownEfforts[pr.ID]
	}
	out := make([][2]string, 0, len(ids))
	for _, id := range ids {
		out = append(out, [2]string{id, effortLabel(id)})
	}
	return out
}

// effortLabel is an effort level in the pages' language.
func effortLabel(id string) string {
	switch id {
	case "minimal":
		return nui.T("minimal")
	case "low":
		return nui.T("low")
	case "medium":
		return nui.T("medium")
	case "high":
		return nui.T("high")
	case "xhigh":
		return nui.T("extra high")
	case "max":
		return nui.T("max")
	case "ultra":
		return nui.T("ultra")
	}
	return id
}

func modeLabel(pr client.Program, mode string) string {
	for _, m := range modesOf(pr) {
		if m[0] == mode {
			return m[1]
		}
	}
	return mode
}

// ── The working settings ────────────────────────────────────

// draft is a program's working settings while they are edited: text as
// typed, saved together.
type draft struct {
	compact      string  // "" the agent's own, "on", "off"
	custom       bool    // a threshold of Paddock's
	share        float64 // 50…95, percent of the window
	tokens       string  // a token count; Antigravity's also "80%"
	turns        string
	budget       string
	dirs         []string
	dir          string // the path being added
	instructions string
	env          string // KEY=value lines
	args         string // one argument per line
	style        string // an output style: "", a built-in one, or custom
	styleText    string // the custom style's name
	allow, deny  []string
	allowIn      string // the rule being added to each
	denyIn       string
	hooksOff     bool
	network      string // "" the agent's own, "on", "off"
	reviewer     string
	sandbox      bool
	credits      string
	err          string
}

// styleCustom is the output-style choice for a style of the user's own.
const styleCustom = "~custom"

// outputStyles are Claude Code's built-in output styles besides its
// default (https://code.claude.com/docs/en/output-styles).
var outputStyles = []string{"Proactive", "Concise", "Explanatory", "Learning"}

func newDraft(cur client.AgentDefault, caps client.AgentCaps) *draft {
	d := &draft{share: 80, dirs: slices.Clone(cur.Dirs), instructions: cur.Instructions, args: strings.Join(cur.Args, "\n"),
		allow: slices.Clone(cur.AllowedTools), deny: slices.Clone(cur.DisallowedTools), hooksOff: cur.HooksOff,
		reviewer: cur.ApprovalsReviewer, sandbox: cur.Sandbox}
	switch st := cur.OutputStyle; {
	case st == "":
	case slices.Contains(outputStyles, st):
		d.style = st
	default:
		d.style, d.styleText = styleCustom, st
	}
	if cur.NetworkAccess != nil {
		d.network = "off"
		if *cur.NetworkAccess {
			d.network = "on"
		}
	}
	if cur.MaxAICredits > 0 {
		d.credits = strconv.FormatFloat(cur.MaxAICredits, 'f', -1, 64)
	}
	if cp := cur.Compact; cp != nil {
		if cp.Auto != nil {
			d.compact = "off"
			if *cp.Auto {
				d.compact = "on"
			}
		}
		if cp.At > 0 {
			d.custom, d.share = true, math.Max(50, math.Min(95, math.Round(cp.At*100)))
		}
		if cp.Tokens > 0 {
			d.tokens = strconv.FormatInt(cp.Tokens, 10)
		} else if cp.At > 0 && caps.Compact == "tokens_or_percent" {
			d.tokens = strconv.Itoa(int(math.Round(cp.At*100))) + "%"
		}
	}
	if cur.MaxTurns > 0 {
		d.turns = strconv.Itoa(cur.MaxTurns)
	}
	if cur.BudgetUSD > 0 {
		d.budget = strconv.FormatFloat(cur.BudgetUSD, 'f', -1, 64)
	}
	keys := make([]string, 0, len(cur.Env))
	for k := range cur.Env {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for i, k := range keys {
		if i > 0 {
			d.env += "\n"
		}
		d.env += k + "=" + cur.Env[k]
	}
	return d
}

// tokenCount reads "150000", "150,000" or "150k".
func tokenCount(s string) (int64, error) {
	s = strings.ToLower(strings.NewReplacer(",", "", "_", "", " ", "").Replace(s))
	mul := int64(1)
	switch {
	case strings.HasSuffix(s, "k"):
		mul, s = 1000, strings.TrimSuffix(s, "k")
	case strings.HasSuffix(s, "m"):
		mul, s = 1000000, strings.TrimSuffix(s, "m")
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || f <= 0 {
		return 0, errors.New(nui.T("The token count must be a number, such as 150000 or 150k."))
	}
	return int64(f * float64(mul)), nil
}

// apply is cur with the draft's settings, as the program takes them.
func (d *draft) apply(cur client.AgentDefault, caps client.AgentCaps, anyDirs, anyPrompt bool) (client.AgentDefault, error) {
	out := cur
	cp := client.CompactDefault{}
	if caps.CompactToggle && d.compact != "" {
		on := d.compact == "on"
		cp.Auto = &on
	}
	tokens := strings.TrimSpace(d.tokens)
	switch caps.Compact {
	case "percent", "fraction":
		if d.custom {
			cp.At = math.Round(d.share) / 100
		}
	case "tokens":
		if tokens != "" {
			n, err := tokenCount(tokens)
			if err != nil {
				return out, err
			}
			cp.Tokens = n
		}
	case "tokens_or_percent":
		if pct, ok := strings.CutSuffix(tokens, "%"); ok {
			n, err := strconv.ParseFloat(strings.TrimSpace(pct), 64)
			if err != nil || n <= 0 || n > 100 {
				return out, errors.New(nui.T("The share must be between 1% and 100%."))
			}
			cp.At = n / 100
		} else if tokens != "" {
			n, err := tokenCount(tokens)
			if err != nil {
				return out, err
			}
			cp.Tokens = n
		}
	}
	out.Compact = nil
	if cp.Auto != nil || cp.At > 0 || cp.Tokens > 0 {
		out.Compact = &cp
	}
	out.MaxTurns, out.BudgetUSD = 0, 0
	if caps.MaxTurns && strings.TrimSpace(d.turns) != "" {
		n, err := strconv.Atoi(strings.TrimSpace(d.turns))
		if err != nil || n <= 0 {
			return out, errors.New(nui.T("Max turns must be a whole number."))
		}
		out.MaxTurns = n
	}
	if caps.Budget && strings.TrimSpace(d.budget) != "" {
		f, err := strconv.ParseFloat(strings.TrimPrefix(strings.TrimSpace(d.budget), "$"), 64)
		if err != nil || f <= 0 {
			return out, errors.New(nui.T("The budget must be an amount in dollars."))
		}
		out.BudgetUSD = f
	}
	out.Dirs = nil
	if anyDirs {
		dirs := slices.Clone(d.dirs)
		if p := strings.TrimSpace(d.dir); p != "" {
			dirs = append(dirs, p)
		}
		for _, p := range dirs {
			if !filepath.IsAbs(p) && !strings.HasPrefix(p, "/") && !(len(p) > 2 && p[1] == ':') {
				return out, errors.New(nui.T("{0} is not an absolute path.", p))
			}
			if !slices.Contains(out.Dirs, p) {
				out.Dirs = append(out.Dirs, p)
			}
		}
	}
	out.Instructions = ""
	if anyPrompt {
		out.Instructions = strings.TrimSpace(d.instructions)
	}
	out.OutputStyle, out.AllowedTools, out.DisallowedTools, out.HooksOff = "", nil, nil, false
	out.NetworkAccess, out.ApprovalsReviewer, out.Sandbox, out.MaxAICredits = nil, "", false, 0
	if caps.OutputStyle {
		out.OutputStyle = d.style
		if d.style == styleCustom {
			out.OutputStyle = strings.TrimSpace(d.styleText)
		}
	}
	if caps.Tools {
		out.AllowedTools, out.DisallowedTools = withPending(d.allow, d.allowIn), withPending(d.deny, d.denyIn)
	}
	out.HooksOff = caps.HooksOff && d.hooksOff
	if caps.NetworkAccess && d.network != "" {
		on := d.network == "on"
		out.NetworkAccess = &on
	}
	if caps.ApprovalsReviewer {
		out.ApprovalsReviewer = d.reviewer
	}
	out.Sandbox = caps.Sandbox && d.sandbox
	if caps.MaxAICredits && strings.TrimSpace(d.credits) != "" {
		f, err := strconv.ParseFloat(strings.TrimSpace(d.credits), 64)
		if err != nil || f <= 0 {
			return out, errors.New(nui.T("The AI credit limit must be a number of credits."))
		}
		out.MaxAICredits = f
	}
	out.Env = nil
	for _, line := range strings.Split(d.env, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if k = strings.TrimSpace(k); !ok || k == "" || strings.ContainsAny(k, " \t") {
			return out, errors.New(nui.T("Environment lines are KEY=value: {0}", line))
		}
		if out.Env == nil {
			out.Env = map[string]string{}
		}
		out.Env[k] = v
	}
	out.Args = nil
	for _, line := range strings.Split(d.args, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			out.Args = append(out.Args, line)
		}
	}
	return out, nil
}

// withPending is list with the entry still typed in its box, once.
func withPending(list []string, typed string) []string {
	out := slices.Clone(list)
	if v := strings.TrimSpace(typed); v != "" && !slices.Contains(out, v) {
		out = append(out, v)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func sameDefault(a, b client.AgentDefault) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return string(x) == string(y)
}

// fit makes a control of the editor a phone's: the column's width and
// 44pt high (a dropdown there is a field's, DropdownOpts.Field).
// Elsewhere it is as built.
func fit(p *nui.Page, e ui.Element) ui.Element {
	if p.Phone {
		e.Height(44).WidthPercent(100).MaxWidth(1e5)
	}
	return e
}

// fitArea is fit for a text area, which grows from 44pt.
func fitArea(p *nui.Page, e ui.Element) ui.Element {
	if p.Phone {
		e.MinHeight(44).WidthPercent(100)
	}
	return e
}

// editorRow is a row of the editor's fields: wrapping on a desktop, one
// field under another on a phone.
func editorRow(c *ui.Context, p *nui.Page, key string, top float32, build func()) {
	if p.Phone {
		ui.Column(c.Key(key)).Gap(12).Padding(top, 16, 14, 16).Children(build)
		return
	}
	ui.Row(c.Key(key)).Wrap().Gap(16).AlignItems(ui.End).Padding(top, 12, 12, 44).Children(build)
}

// editorField is a labelled field of the editor. Given a program's name
// as unverified it wears the tag saying Paddock has not run that program
// to see the setting work.
func editorField(c *ui.Context, p *nui.Page, label, unverified string, build func()) {
	col := ui.Column(c.Key(label)).Gap(4).MinWidth(0)
	if p.Phone {
		col.WidthPercent(100)
	}
	col.Children(func() {
		if unverified == "" {
			nui.SectLabel(c, label)
		} else {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				nui.SectLabel(c, label)
				unverifiedTag(c, unverified)
			})
		}
		build()
	})
}

// unverifiedTag is the faint mark on a setting taken from a program's
// documentation only.
func unverifiedTag(c *ui.Context, program string) {
	kit.Chip(c, nui.T("not verified by Paddock")).
		Tooltip(nui.T("Taken from {0}'s documentation, not tested by Paddock", program))
}

// groupOpen is whether the editor's group is unfolded: as the person left
// it (kept between launches), else def.
func groupOpen(p *nui.Page, st *state, key string, def bool) bool {
	if st.groups == nil {
		st.groups = map[string]bool{}
		p.App.LoadPref("agent-groups", &st.groups)
	}
	if v, ok := st.groups[key]; ok {
		return v
	}
	return def
}

// group is a fold of the editor's fields under its title: a ghost button
// that remembers whether it is open.
func group(c *ui.Context, p *nui.Page, st *state, key, title string, def bool, build func()) {
	open := groupOpen(p, st, key, def)
	icon := "chevron.right"
	if open {
		icon = "chevron.down"
	}
	row := ui.Row(c.Key("group-" + key)).AlignItems(ui.Center)
	if p.Phone {
		row.Padding(8, 8, 0, 8)
	} else {
		row.Padding(8, 12, 0, 34)
	}
	row.Children(func() {
		if fit(p, nui.Btn(c, title, icon, nui.BtnGhost, nui.BtnSm)).Clicked() {
			st.groups[key] = !open
			p.App.SavePref("agent-groups", st.groups)
		}
	})
	if open {
		build()
	}
}

// chipList edits a list of short entries (tool rules): each a chip with
// its remove button, and a box to add one.
func chipList(c *ui.Context, p *nui.Page, list *[]string, typed *string, placeholder string) {
	k := nui.Tok(c)
	chipH := float32(24)
	if p.Phone {
		chipH = 44
	}
	ui.Column(c).Gap(6).Width(520).MaxWidthPercent(100).Children(func() {
		if len(*list) > 0 {
			ui.Row(c).Wrap().Gap(6).Children(func() {
				for i, x := range *list {
					i, x := i, x
					kit.Well(c, ui.Row(c.Key("chip"+x)).Height(chipH).Padding(0, 4, 0, 8).Gap(4).AlignItems(ui.Center), nui.RTag).Children(func() {
						ui.Text(c, x).Font(nui.Mono).FontSize(nui.FSSm).TextColor(k.Text).SingleLine()
						if nui.IconBtn(c, "xmark", nui.T("Remove {0}", x), 10).Clicked() {
							*list = slices.Delete(slices.Clone(*list), i, i+1)
						}
					})
				}
			})
		}
		ui.Row(c).Gap(6).Children(func() {
			in := nui.TextBox(c, typed, placeholder).Grow(1).MinWidth(0).Font(nui.Mono)
			add := nui.Btn(c, nui.T("Add"), "", nui.BtnDefault, nui.BtnSm).Disabled(strings.TrimSpace(*typed) == "")
			if p.Phone {
				in.Height(44)
				add.Height(44)
			}
			if (in.Submitted() || add.Clicked()) && strings.TrimSpace(*typed) != "" {
				if v := strings.TrimSpace(*typed); !slices.Contains(*list, v) {
					*list = append(slices.Clone(*list), v)
				}
				*typed = ""
			}
		})
	})
}

// tri is a setting left to the agent, on, or off.
func tri() []nui.Option {
	return []nui.Option{{Value: "", Label: nui.T("Agent's default")}, {Value: "on", Label: nui.T("On")}, {Value: "off", Label: nui.T("Off")}}
}

// settingsEditor is the working settings of a program, in groups that
// fold and remember it: Model & mode (top, then the options the agent
// reports), Context (where it compacts, in the program's own unit),
// Limits, Tools, Instructions, and an Advanced fold of hooks, extra
// environment and arguments. What the program has no way to take is not
// shown; what Paddock has only the program's documentation for wears a
// "not verified" tag.
func settingsEditor(c *ui.Context, p *nui.Page, st *state, pr client.Program, cur client.AgentDefault, top func(), save func(change func(d *client.AgentDefault), done func())) {
	k := nui.Tok(c)
	caps := pr.Tunable
	d := st.drafts[pr.ID]
	if d == nil {
		d = newDraft(cur, caps)
		st.drafts[pr.ID] = d
	}
	anyDirs := caps.Dirs || pr.Reported.Has("additionalDirectories")
	anyPrompt := caps.Instructions || pr.Reported.Has("systemPrompt")
	note := ""
	if caps.Unverified {
		note = pr.Name
	}
	field := func(label string, build func()) { editorField(c, p, label, note, build) }
	plain := func(label string, build func()) { editorField(c, p, label, "", build) }
	row := func(key string, build func()) { editorRow(c, p, key, 0, build) }

	// The agent's own options: chosen, saved.
	var own []client.ConfigOption
	if pr.Reported != nil {
		own = client.OtherOptions(pr.Reported.Options)
	}
	setOption := func(id string, v any) {
		save(func(dd *client.AgentDefault) {
			opts := map[string]any{}
			for k, x := range dd.Options {
				opts[k] = x
			}
			if v == nil {
				delete(opts, id)
			} else {
				opts[id] = v
			}
			dd.Options = opts
			if len(opts) == 0 {
				dd.Options = nil
			}
		}, nil)
	}
	group(c, p, st, "model", nui.T("Model & mode"), true, func() {
		top()
		if len(own) == 0 {
			return
		}
		row("options", func() {
			for _, o := range own {
				o := o
				plain(o.Name, func() {
					if o.Type == "boolean" {
						v := ""
						if on, ok := cur.Options[o.ID].(bool); ok {
							v = "off"
							if on {
								v = "on"
							}
						}
						if fit(p, nui.Dropdown(c, &v, tri(), nui.DropdownOpts{Field: p.Phone})).Tooltip(o.Description).Changed() {
							switch v {
							case "":
								setOption(o.ID, nil)
							default:
								setOption(o.ID, v == "on")
							}
						}
						return
					}
					opts := []nui.Option{{Value: "", Label: nui.T("Agent's default")}}
					for _, ch := range o.Choices {
						opts = append(opts, nui.Option{Value: ch.Value, Label: nui.AgentChoice(ch.Value, ch.Name)})
					}
					v, _ := cur.Options[o.ID].(string)
					if fit(p, nui.Dropdown(c, &v, opts, nui.DropdownOpts{Placeholder: v, Field: p.Phone})).Tooltip(o.Description).Changed() {
						if v == "" {
							setOption(o.ID, nil)
						} else {
							setOption(o.ID, v)
						}
					}
				})
			}
		})
	})

	// How Claude Code runs: Save mode (its interactive mode) or Compatible
	// mode (-p). The account decides by default.
	if caps.RunMode {
		group(c, p, st, "runmode", nui.T("Run mode"), true, func() {
			row("runmode", func() {
				plain(nui.T("Run mode"), func() {
					ui.Column(c).Gap(4).AlignItems(ui.Start).Children(func() {
						v := cur.RunMode
						opts := []nui.Option{{Value: "", Label: nui.T("By account type")}, {Value: "save", Label: nui.T("Save mode")}, {Value: "compat", Label: nui.T("Compatible mode")}}
						if fit(p, nui.Dropdown(c, &v, opts, nui.DropdownOpts{Field: p.Phone})).Changed() {
							save(func(dd *client.AgentDefault) { dd.RunMode = v }, nil)
						}
						nui.Faint(c, nui.T("Save mode: Claude Code's own interactive mode. Replies show a paragraph at a time."))
						nui.Faint(c, nui.T("Compatible mode: replies show word by word. It may use more of your plan."))
						nui.Faint(c, nui.T("By account type: subscriptions use Save mode. API keys always use Compatible mode."))
					})
				})
			})
		})
	}

	// Where it compacts, in the program's own unit.
	group(c, p, st, "context", nui.T("Context"), true, func() {
		row("context", func() {
			if caps.CompactToggle {
				field(nui.T("Auto-compact"), func() {
					fit(p, nui.Dropdown(c, &d.compact, tri(), nui.DropdownOpts{Field: p.Phone}))
				})
			}
			switch caps.Compact {
			case "percent", "fraction":
				field(nui.T("Compact threshold"), func() {
					r := ui.Row(c).Gap(10).AlignItems(ui.Center)
					if p.Phone {
						r.MinHeight(44).Wrap()
					} else {
						r.Height(32)
					}
					r.Children(func() {
						nui.Toggle(c, &d.custom).Label(nui.T("Set where it compacts"))
						if !d.custom {
							if caps.CompactVia != "" {
								nui.Faint(c, nui.T("Not compacted unless you ask"))
							} else {
								nui.Faint(c, nui.T("The agent's own threshold"))
							}
							return
						}
						sl := ui.Slider(c, &d.share, 50, 95).Width(160).Label(nui.T("Compact threshold"))
						if p.Phone {
							sl.Height(44).Grow(1)
						}
						d.share = math.Round(d.share)
						text := nui.T("Compact at {0}% of the window", int(d.share))
						if caps.Compact == "fraction" {
							text = nui.T("Compact at {0} of the window", fmt.Sprintf("%.2f", d.share/100))
						}
						if caps.CompactVia != "" {
							// The program has no threshold: Paddock runs its command.
							text = nui.T("Compact at {0}% of the window by running {1}", int(d.share), "/"+caps.CompactVia)
						}
						ui.Text(c, text).FontSize(nui.FSSm).TextColor(k.Text2).SingleLine()
					})
				})
			case "tokens":
				field(nui.T("Compact at (tokens)"), func() {
					ui.Row(c).Wrap().Gap(10).AlignItems(ui.Center).Children(func() {
						fit(p, nui.TextBox(c, &d.tokens, nui.T("The agent's own threshold")).Width(200).Font(nui.Mono))
						nui.Faint(c, nui.T("{0} takes a token count, not a percentage", pr.Name))
					})
				})
			case "tokens_or_percent":
				field(nui.T("Compact at (tokens or %)"), func() {
					ui.Row(c).Wrap().Gap(10).AlignItems(ui.Center).Children(func() {
						fit(p, nui.TextBox(c, &d.tokens, nui.T("The agent's own threshold")).Width(200).Font(nui.Mono))
						nui.Faint(c, nui.T("Tokens like 700000, or a share like 80%"))
					})
				})
			default:
				plain(nui.T("Auto-compact"), func() {
					ui.Row(c).Height(32).AlignItems(ui.Center).Children(func() {
						nui.Faint(c, nui.T("Set in {0}'s own settings.", pr.Name))
					})
				})
			}
		})
	})

	if caps.MaxTurns || caps.Budget || caps.MaxAICredits {
		group(c, p, st, "limits", nui.T("Limits"), true, func() {
			row("limits", func() {
				if caps.MaxTurns {
					field(nui.T("Max turns"), func() {
						fit(p, nui.TextBox(c, &d.turns, nui.T("No limit")).Width(110).Font(nui.Mono))
					})
				}
				if caps.Budget {
					field(nui.T("Budget (USD)"), func() {
						fit(p, nui.TextBox(c, &d.budget, nui.T("No limit")).Width(110).Font(nui.Mono))
					})
				}
				if caps.MaxAICredits {
					field(nui.T("AI credits per response"), func() {
						ui.Row(c).Wrap().Gap(10).AlignItems(ui.Center).Children(func() {
							fit(p, nui.TextBox(c, &d.credits, nui.T("No limit")).Width(110).Font(nui.Mono))
							nui.Faint(c, nui.T("A soft limit that starts over with each message."))
						})
					})
				}
			})
		})
	}

	if caps.WebSearch || caps.Tools || caps.NetworkAccess || caps.ApprovalsReviewer || caps.Sandbox || anyDirs {
		group(c, p, st, "tools", nui.T("Tools"), true, func() {
			if caps.WebSearch || caps.NetworkAccess || caps.ApprovalsReviewer || caps.Sandbox {
				row("access", func() {
					if caps.WebSearch {
						plain(nui.T("Web search"), func() {
							v, _ := cur.Options["web_search"].(string)
							opts := []nui.Option{{Value: "", Label: nui.T("Agent's default")}, {Value: "disabled", Label: nui.T("Off")},
								{Value: "cached", Label: nui.T("Cached")}, {Value: "live", Label: nui.T("Live")}}
							if fit(p, nui.Dropdown(c, &v, opts, nui.DropdownOpts{Placeholder: v, Field: p.Phone})).Changed() {
								if v == "" {
									setOption("web_search", nil)
								} else {
									setOption("web_search", v)
								}
							}
						})
					}
					if caps.NetworkAccess {
						plain(nui.T("Network access in the sandbox"), func() {
							fit(p, nui.Dropdown(c, &d.network, tri(), nui.DropdownOpts{Field: p.Phone}))
						})
					}
					if caps.ApprovalsReviewer {
						plain(nui.T("Approvals reviewer"), func() {
							opts := []nui.Option{{Value: "", Label: nui.T("Agent's default")}, {Value: "user", Label: nui.T("You")}, {Value: "auto_review", Label: nui.T("Auto review")}}
							fit(p, nui.Dropdown(c, &d.reviewer, opts, nui.DropdownOpts{Placeholder: d.reviewer, Field: p.Phone}))
						})
					}
					if caps.Sandbox {
						field(nui.T("Shell sandbox"), func() {
							r := ui.Row(c).Gap(8).AlignItems(ui.Center)
							if p.Phone {
								r.MinHeight(44).Wrap()
							} else {
								r.Height(32)
							}
							r.Children(func() {
								nui.Toggle(c, &d.sandbox).Label(nui.T("Run shell commands in the OS sandbox"))
							})
						})
					}
				})
			}
			if caps.Tools {
				row("allow", func() {
					field(nui.T("Allowed tools"), func() {
						chipList(c, p, &d.allow, &d.allowIn, nui.T("A tool or rule, such as Bash(git diff:*) or WebSearch"))
						nui.Faint(c, nui.T("Run without asking."))
					})
				})
				row("deny", func() {
					field(nui.T("Disallowed tools"), func() {
						chipList(c, p, &d.deny, &d.denyIn, nui.T("A tool or rule, such as Edit or Bash(rm *)"))
						nui.Faint(c, nui.T("Refused."))
					})
				})
			}
			if anyDirs {
				row("dirs", func() {
					field(nui.T("Extra directories"), func() {
						ui.Column(c).Gap(4).Width(520).MaxWidthPercent(100).Children(func() {
							for i, dir := range d.dirs {
								i, dir := i, dir
								dr := ui.Row(c.Key("d" + dir)).Gap(6).AlignItems(ui.Center)
								if p.Phone {
									dr.MinHeight(44)
								}
								dr.Children(func() {
									nui.Icon(c, "folder", 13).TextColor(k.Text3)
									ui.Text(c, dir).Font(nui.Mono).FontSize(nui.FSSm).TextColor(k.Text).SingleLine().Grow(1).Shrink(1)
									if nui.IconBtn(c, "xmark", nui.T("Remove {0}", dir), 12).Clicked() {
										d.dirs = slices.Delete(slices.Clone(d.dirs), i, i+1)
									}
								})
							}
							ui.Row(c).Gap(6).Children(func() {
								in := nui.TextBox(c, &d.dir, nui.T("An absolute path on the agent's machine")).Grow(1).MinWidth(0).Font(nui.Mono)
								add := nui.Btn(c, nui.T("Add"), "", nui.BtnDefault, nui.BtnSm).Disabled(strings.TrimSpace(d.dir) == "")
								if p.Phone {
									in.Height(44)
									add.Height(44)
								}
								if (in.Submitted() || add.Clicked()) && strings.TrimSpace(d.dir) != "" {
									if v := strings.TrimSpace(d.dir); !slices.Contains(d.dirs, v) {
										d.dirs = append(d.dirs, v)
									}
									d.dir = ""
								}
							})
						})
					})
				})
			}
		})
	}

	if caps.OutputStyle || anyPrompt {
		group(c, p, st, "instructions", nui.T("Instructions"), true, func() {
			if caps.OutputStyle {
				row("style", func() {
					field(nui.T("Output style"), func() {
						ui.Row(c).Wrap().Gap(10).AlignItems(ui.Center).Children(func() {
							opts := []nui.Option{{Value: "", Label: nui.T("Agent's default")}}
							for _, s := range outputStyles {
								opts = append(opts, nui.Option{Value: s, Label: nui.T(s)})
							}
							opts = append(opts, nui.Option{Value: styleCustom, Label: nui.T("Custom style")})
							fit(p, nui.Dropdown(c, &d.style, opts, nui.DropdownOpts{Placeholder: d.style, Field: p.Phone}))
							if d.style == styleCustom {
								fit(p, nui.TextBox(c, &d.styleText, nui.T("The style's name")).Width(200))
							}
						})
					})
				})
			}
			if anyPrompt {
				row("prompt", func() {
					field(nui.T("Custom instructions"), func() {
						fitArea(p, nui.TextAreaBox(c, &d.instructions, nui.T("Added to the agent's own system prompt")).Lines(3, 10).Width(520).MaxWidthPercent(100))
					})
				})
			}
		})
	}

	group(c, p, st, "advanced", nui.T("Advanced"), len(cur.Env) > 0 || len(cur.Args) > 0 || cur.HooksOff, func() {
		row("advanced", func() {
			if caps.HooksOff {
				plain(nui.T("Hooks"), func() {
					r := ui.Row(c).Gap(8).AlignItems(ui.Center)
					if p.Phone {
						r.MinHeight(44).Wrap()
					} else {
						r.MinHeight(32)
					}
					r.Children(func() {
						nui.Toggle(c, &d.hooksOff).Label(nui.T("Hooks: off"))
						nui.Faint(c, nui.T("When off, your hooks and status line run as in your terminal"))
					})
				})
			}
			plain(nui.T("Extra environment"), func() {
				fitArea(p, nui.TextAreaBox(c, &d.env, "KEY=value").Lines(2, 8).Width(300).Font(nui.Mono))
			})
			plain(nui.T("Extra arguments"), func() {
				fitArea(p, nui.TextAreaBox(c, &d.args, nui.T("One argument per line")).Lines(2, 8).Width(300).Font(nui.Mono))
			})
		})
	})

	next, err := d.apply(cur, caps, anyDirs, anyPrompt)
	dirty := err != nil || !sameDefault(next, cur)
	row("save", func() {
		if fit(p, nui.Btn(c, nui.T("Save settings"), "", nui.BtnPrimary, nui.BtnSm)).Disabled(!dirty).Clicked() && dirty {
			if err != nil {
				d.err = err.Error()
			} else {
				d.err = ""
				id := pr.ID
				save(func(dd *client.AgentDefault) {
					dd.Compact, dd.MaxTurns, dd.BudgetUSD = next.Compact, next.MaxTurns, next.BudgetUSD
					dd.Dirs, dd.Instructions, dd.Env, dd.Args = next.Dirs, next.Instructions, next.Env, next.Args
					dd.OutputStyle, dd.AllowedTools, dd.DisallowedTools, dd.HooksOff = next.OutputStyle, next.AllowedTools, next.DisallowedTools, next.HooksOff
					dd.NetworkAccess, dd.ApprovalsReviewer, dd.Sandbox, dd.MaxAICredits = next.NetworkAccess, next.ApprovalsReviewer, next.Sandbox, next.MaxAICredits
				}, func() { delete(st.drafts, id) })
			}
		}
		if dirty {
			if fit(p, nui.Btn(c, nui.T("Revert"), "", nui.BtnDefault, nui.BtnSm)).Clicked() {
				delete(st.drafts, pr.ID)
			}
		}
		if d.err != "" {
			nui.ErrorText(c, d.err)
		} else {
			nui.Faint(c, nui.T("New conversations start with these"))
		}
	})
}
