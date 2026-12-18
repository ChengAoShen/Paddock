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
	"time"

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
	"claude": {{"default", "Ask before changes"}, {"acceptEdits", "Accept edits"}, {"plan", "Plan only"}, {"auto", "Auto"}, {"bypassPermissions", "Bypass"}},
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

	// Saving as it is edited (FormSync's rule, for a value that is not
	// comparable): base is the settings as the Hub last confirmed them;
	// an edit rests saveDelay before it is saved; one save runs at a time;
	// the Hub's value replaces the draft only when nothing waits, none
	// runs and no field has the keyboard, and a value it replaced a moment
	// ago is an old read, passed over.
	base     client.AgentDefault
	seen     string    // the draft's settings at the last frame, to see an edit
	edited   time.Time // the last edit
	inFlight bool
	failed   string // the settings whose save failed: not tried again until edited
	focused  bool   // a field of the draft has the keyboard, this frame
	held     bool   // one had it in the last whole frame
	old      []client.AgentDefault
	oldUntil time.Time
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
		// A path still in its box is not one yet: Add (or Enter) makes it one.
		for _, p := range d.dirs {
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
		// A rule still in its box is not one yet: Add (or Enter) makes it one.
		out.AllowedTools, out.DisallowedTools = listOrNil(d.allow), listOrNil(d.deny)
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

// listOrNil is list, nil when empty.
func listOrNil(list []string) []string {
	if len(list) == 0 {
		return nil
	}
	return slices.Clone(list)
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

// groupOpen is whether the panel's fold is open: as the person left it
// (kept between launches), else def.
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

// morePart is the last row of the panel, folded until opened: everything
// used rarely, one setting a row: the machine, the program's own options
// (fast mode…), where it compacts (in its own unit), limits, the rest of
// its tools' access, extra directories, instructions, hooks, extra
// environment and arguments. What the program has no way to take is not
// shown; what Paddock has only the program's documentation for wears a
// "not verified" tag.
func morePart(c *ui.Context, p *nui.Page, st *state, w *client.Workspace, pr client.Program, cur client.AgentDefault, d *draft, save func(func(*client.AgentDefault))) {
	k := nui.Tok(c)
	caps := pr.Tunable
	anyDirs, anyPrompt := takes(pr)
	note := ""
	if caps.Unverified {
		note = pr.Name
	}
	// One setting a row, its control as wide as it is (a phone's, the row's).
	row := func(key, label, unverified string, build func()) {
		partPad(c, p, key, label, "", unverified, 6, func() {
			ui.Row(c).Wrap().Gap(10).AlignItems(ui.Center).MinWidth(0).Children(build)
		})
	}
	var own []client.ConfigOption
	if pr.Reported != nil {
		own = client.OtherOptions(pr.Reported.Options)
	}
	// What is in it, said on the fold.
	names := []string{nui.T("Machine")}
	for _, o := range own {
		names = append(names, o.Name)
	}
	names = append(names, nui.T("Context"))
	if caps.MaxTurns || caps.Budget || caps.MaxAICredits {
		names = append(names, nui.T("Limits"))
	}
	if caps.OutputStyle || anyPrompt {
		names = append(names, nui.T("Instructions"))
	}
	names = append(names, nui.T("Extra environment"))

	open := groupOpen(p, st, "more", false)
	ui.Row(c.Key("more")).Gap(6).Padding(10, 0).AlignItems(ui.Center).MinWidth(0).Children(func() {
		icon := "chevron.right"
		if open {
			icon = "chevron.down"
		}
		b := nui.Btn(c, nui.T("More"), icon, nui.BtnGhost, nui.BtnSm).Shrink(0)
		if p.Phone {
			b.Height(44)
		}
		if b.Clicked() {
			st.groups["more"] = !open
			p.App.SavePref("agent-groups", st.groups)
		}
		nui.Faint(c, strings.Join(names, nui.T(", "))).SingleLine().Shrink(1).MinWidth(0)
		if !p.Phone {
			ui.Box(c).Grow(1)
			nui.Faint(c, nui.T("Saved as you change it")).SingleLine().Shrink(0)
		}
	})
	if !open {
		return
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
		})
	}
	ui.Column(c.Key("more-body")).Gap(0).MinWidth(0).Children(func() {
		row("machine", nui.T("Machine"), "", func() {
			opts := []nui.Option{{Value: "", Label: nui.T("The Hub")}}
			for _, dv := range w.Devices {
				if dv.Perm == "" && dv.Kind != "phone" {
					opts = append(opts, nui.MachineOption(w, dv.Name))
				}
			}
			v := cur.Device
			if fit(p, nui.Dropdown(c, &v, opts, nui.DropdownOpts{Placeholder: v, Field: p.Phone})).Changed() {
				save(func(dd *client.AgentDefault) { dd.Device = v })
			}
		})
		// The agent's own options: chosen, saved.
		for _, o := range own {
			o := o
			row("opt-"+o.ID, o.Name, "", func() {
				if o.Type == "boolean" {
					v := ""
					if on, ok := cur.Options[o.ID].(bool); ok {
						v = "off"
						if on {
							v = "on"
						}
					}
					if fit(p, nui.Dropdown(c, &v, tri(), nui.DropdownOpts{Field: p.Phone})).Tooltip(o.Description).Changed() {
						if v == "" {
							setOption(o.ID, nil)
						} else {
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

		// Where it compacts, in the program's own unit.
		if caps.CompactToggle {
			row("autocompact", nui.T("Auto-compact"), note, func() {
				fit(p, nui.Dropdown(c, &d.compact, tri(), nui.DropdownOpts{Field: p.Phone}))
			})
		}
		switch caps.Compact {
		case "percent", "fraction":
			row("threshold", nui.T("Compact threshold"), note, func() {
				r := ui.Row(c).Gap(10).AlignItems(ui.Center).Wrap()
				if p.Phone {
					r.MinHeight(44)
				} else {
					r.MinHeight(32)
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
					sl := d.watch(ui.Slider(c, &d.share, 50, 95).Width(160).Label(nui.T("Compact threshold")))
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
					ui.Text(c, text).FontSize(nui.FSSm).TextColor(k.Text2)
				})
			})
		case "tokens":
			row("threshold", nui.T("Compact at (tokens)"), note, func() {
				fit(p, d.watch(nui.TextBox(c, &d.tokens, nui.T("The agent's own threshold")).Width(200).Font(nui.Mono)))
				nui.Faint(c, nui.T("{0} takes a token count, not a percentage", pr.Name))
			})
		case "tokens_or_percent":
			row("threshold", nui.T("Compact at (tokens or %)"), note, func() {
				fit(p, d.watch(nui.TextBox(c, &d.tokens, nui.T("The agent's own threshold")).Width(200).Font(nui.Mono)))
				nui.Faint(c, nui.T("Tokens like 700000, or a share like 80%"))
			})
		default:
			row("threshold", nui.T("Auto-compact"), "", func() {
				ui.Row(c).MinHeight(32).AlignItems(ui.Center).Children(func() {
					nui.Faint(c, nui.T("Set in {0}'s own settings.", pr.Name))
				})
			})
		}

		// Limits.
		if caps.MaxTurns {
			row("turns", nui.T("Max turns"), note, func() {
				fit(p, d.watch(nui.TextBox(c, &d.turns, nui.T("No limit")).Width(110).Font(nui.Mono)))
			})
		}
		if caps.Budget {
			row("budget", nui.T("Budget (USD)"), note, func() {
				fit(p, d.watch(nui.TextBox(c, &d.budget, nui.T("No limit")).Width(110).Font(nui.Mono)))
			})
		}
		if caps.MaxAICredits {
			row("credits", nui.T("AI credits per response"), note, func() {
				fit(p, d.watch(nui.TextBox(c, &d.credits, nui.T("No limit")).Width(110).Font(nui.Mono)))
				nui.Faint(c, nui.T("A soft limit that starts over with each message."))
			})
		}

		// The rest of its tools' access.
		if caps.WebSearch {
			row("websearch", nui.T("Web search"), "", func() {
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
			row("network", nui.T("Network access in the sandbox"), "", func() {
				fit(p, nui.Dropdown(c, &d.network, tri(), nui.DropdownOpts{Field: p.Phone}))
			})
		}
		if caps.ApprovalsReviewer {
			row("reviewer", nui.T("Approvals reviewer"), "", func() {
				opts := []nui.Option{{Value: "", Label: nui.T("Agent's default")}, {Value: "user", Label: nui.T("You")}, {Value: "auto_review", Label: nui.T("Auto review")}}
				fit(p, nui.Dropdown(c, &d.reviewer, opts, nui.DropdownOpts{Placeholder: d.reviewer, Field: p.Phone}))
			})
		}
		if caps.Sandbox {
			row("sandbox", nui.T("Shell sandbox"), note, func() {
				r := ui.Row(c).Gap(8).AlignItems(ui.Center)
				if p.Phone {
					r.MinHeight(44).Wrap()
				} else {
					r.MinHeight(32)
				}
				r.Children(func() {
					nui.Toggle(c, &d.sandbox).Label(nui.T("Run shell commands in the OS sandbox"))
				})
			})
		}
		if anyDirs {
			row("dirs", nui.T("Extra directories"), note, func() {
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
								d.dirs = append(slices.Clone(d.dirs), v)
							}
							d.dir = ""
						}
					})
				})
			})
		}

		// Instructions.
		if caps.OutputStyle {
			row("style", nui.T("Output style"), note, func() {
				ui.Row(c).Wrap().Gap(10).AlignItems(ui.Center).Children(func() {
					opts := []nui.Option{{Value: "", Label: nui.T("Agent's default")}}
					for _, s := range outputStyles {
						opts = append(opts, nui.Option{Value: s, Label: nui.T(s)})
					}
					opts = append(opts, nui.Option{Value: styleCustom, Label: nui.T("Custom style")})
					fit(p, nui.Dropdown(c, &d.style, opts, nui.DropdownOpts{Placeholder: d.style, Field: p.Phone}))
					if d.style == styleCustom {
						fit(p, d.watch(nui.TextBox(c, &d.styleText, nui.T("The style's name")).Width(200)))
					}
				})
			})
		}
		if anyPrompt {
			row("prompt", nui.T("Custom instructions"), note, func() {
				fitArea(p, d.watch(nui.TextAreaBox(c, &d.instructions, nui.T("Added to the agent's own system prompt")).Lines(3, 10).Width(520).MaxWidthPercent(100)))
			})
		}

		// Hooks, extra environment and arguments.
		if caps.HooksOff {
			row("hooks", nui.T("Hooks"), "", func() {
				r := ui.Row(c).Gap(8).AlignItems(ui.Center).Wrap()
				if p.Phone {
					r.MinHeight(44)
				} else {
					r.MinHeight(32)
				}
				r.Children(func() {
					nui.Toggle(c, &d.hooksOff).Label(nui.T("Hooks: off"))
					nui.Faint(c, nui.T("When off, your hooks and status line run as in your terminal"))
				})
			})
		}
		row("env", nui.T("Extra environment"), "", func() {
			fitArea(p, d.watch(nui.TextAreaBox(c, &d.env, "KEY=value").Lines(2, 8).Width(300).MaxWidthPercent(100).Font(nui.Mono)))
		})
		row("args", nui.T("Extra arguments"), "", func() {
			fitArea(p, d.watch(nui.TextAreaBox(c, &d.args, nui.T("One argument per line")).Lines(2, 8).Width(300).MaxWidthPercent(100).Font(nui.Mono)))
		})
	})
}

// takes is whether program pr takes extra directories and instructions.
func takes(pr client.Program) (dirs, prompt bool) {
	return pr.Tunable.Dirs || pr.Reported.Has("additionalDirectories"), pr.Tunable.Instructions || pr.Reported.Has("systemPrompt")
}

// copySettings sets dst's settings (what the draft edits) to src's.
func copySettings(dst *client.AgentDefault, src client.AgentDefault) {
	dst.Compact, dst.MaxTurns, dst.BudgetUSD = src.Compact, src.MaxTurns, src.BudgetUSD
	dst.Dirs, dst.Instructions, dst.Env, dst.Args = src.Dirs, src.Instructions, src.Env, src.Args
	dst.OutputStyle, dst.AllowedTools, dst.DisallowedTools, dst.HooksOff = src.OutputStyle, src.AllowedTools, src.DisallowedTools, src.HooksOff
	dst.NetworkAccess, dst.ApprovalsReviewer, dst.Sandbox, dst.MaxAICredits = src.NetworkAccess, src.ApprovalsReviewer, src.Sandbox, src.MaxAICredits
}

// settingsKey is a's settings (what the draft edits), to compare.
func settingsKey(a client.AgentDefault) string {
	var s client.AgentDefault
	copySettings(&s, a)
	b, _ := json.Marshal(s)
	return string(b)
}

// watch notes that a field of the draft has the keyboard (or a slider
// the pointer): the Hub's value stays out meanwhile. It returns e.
func (d *draft) watch(e ui.Element) ui.Element {
	if e.Focused() {
		d.focused = true
	}
	return e
}

// saveDelay is how long an edit rests before it is saved.
const saveDelay = nui.FormSyncDelay

// draftOf is program pr's draft: kept while edited or saved, made again
// from the Hub's value cur when that changed and nothing of the draft's
// waits.
func draftOf(st *state, pr client.Program, cur client.AgentDefault) *draft {
	d := st.drafts[pr.ID]
	if d == nil {
		d = newDraft(cur, pr.Tunable)
		d.base, d.seen = cur, d.key(cur, pr)
		st.drafts[pr.ID] = d
		return d
	}
	d.held, d.focused = d.focused, false
	if d.inFlight || d.held || d.waiting(pr) || settingsKey(cur) == settingsKey(d.base) {
		return d
	}
	if time.Now().Before(d.oldUntil) {
		for _, o := range d.old {
			if settingsKey(o) == settingsKey(cur) {
				return d // a read from before the save
			}
		}
	}
	nd := newDraft(cur, pr.Tunable)
	nd.base, nd.seen = cur, nd.key(cur, pr)
	nd.dir, nd.allowIn, nd.denyIn = d.dir, d.allowIn, d.denyIn
	st.drafts[pr.ID] = nd
	return nd
}

// key is the draft's settings on base, or its error: what changes when
// the draft is edited.
func (d *draft) key(base client.AgentDefault, pr client.Program) string {
	anyDirs, anyPrompt := takes(pr)
	next, err := d.apply(base, pr.Tunable, anyDirs, anyPrompt)
	if err != nil {
		return "error: " + err.Error()
	}
	return settingsKey(next)
}

// waiting is whether the draft has an edit the Hub has not confirmed.
func (d *draft) waiting(pr client.Program) bool {
	return d.key(d.base, pr) != settingsKey(d.base)
}

// autosave saves program pr's draft once an edit has rested: its
// settings on cur, the rest of cur as it is.
func autosave(c *ui.Context, p *nui.Page, st *state, pr client.Program, cur client.AgentDefault, d *draft) {
	now := c.Now()
	if k := d.key(d.base, pr); k != d.seen {
		d.seen, d.edited = k, now
	}
	anyDirs, anyPrompt := takes(pr)
	next, err := d.apply(cur, pr.Tunable, anyDirs, anyPrompt)
	rested := now.Sub(d.edited) >= saveDelay
	switch {
	case err != nil:
		if rested {
			d.err = err.Error()
		} else {
			c.After(saveDelay - now.Sub(d.edited))
		}
		return
	case !d.waiting(pr) || d.inFlight || d.failed == d.seen:
		d.err = ""
		return
	case !rested:
		c.After(saveDelay - now.Sub(d.edited))
		return
	}
	d.err = ""
	d.inFlight = true
	sent := d.seen
	id := pr.ID
	saveDefault(p, st, id, cur, func(dd *client.AgentDefault) { copySettings(dd, next) }, func(err error) {
		d.inFlight = false
		if err != nil {
			d.failed = sent
			return
		}
		d.old = append(d.old, d.base)
		if len(d.old) > 4 {
			d.old = d.old[len(d.old)-4:]
		}
		d.oldUntil = time.Now().Add(5 * time.Second)
		copySettings(&d.base, next)
	})
}

// saveOthers saves the edits waiting in the drafts of the programs whose
// panel does not show (another was chosen before they rested): at once.
func saveOthers(c *ui.Context, p *nui.Page, st *state, w *client.Workspace, shown string) {
	if w == nil {
		return
	}
	for id, d := range st.drafts {
		if id == shown || d.inFlight || !can(w, "full") {
			continue
		}
		i := slices.IndexFunc(w.Programs, func(pr client.Program) bool { return pr.ID == id })
		if i < 0 {
			continue
		}
		pr := w.Programs[i]
		d.edited = time.Time{} // rested: it is left
		autosave(c, p, st, pr, w.Defaults[id], d)
	}
}
