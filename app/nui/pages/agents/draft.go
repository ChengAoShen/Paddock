package agents

import (
	"errors"
	"math"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"paddock/app/client"
	"paddock/app/nui"
)

// list is short entries, one a line: a draft is compared whole.
type list string

func listOf(xs ...string) list { return list(strings.Join(xs, "\n")) }

// items are the entries, nil for none.
func (l list) items() []string {
	if l == "" {
		return nil
	}
	return strings.Split(string(l), "\n")
}

// add is l with x, once.
func (l list) add(x string) list {
	if x = strings.TrimSpace(x); x == "" || slices.Contains(l.items(), x) {
		return l
	}
	return listOf(append(l.items(), x)...)
}

// without is l less x.
func (l list) without(x string) list {
	return listOf(slices.DeleteFunc(l.items(), func(y string) bool { return y == x })...)
}

// draft is a program's working settings as they are edited: text as typed,
// saved together by a nui.Form.
type draft struct {
	compact       string  // "" the agent's own, "on", "off"
	custom        bool    // a threshold of Paddock's
	share         float64 // 50…95, percent of the window
	tokens        string  // a token count; Antigravity's also "80%"
	turns, budget string
	dirs          list
	instructions  string
	env           string // KEY=value lines
	args          string // one argument per line
	style         string // an output style: "", a built-in one, or custom
	styleText     string // the custom style's name
	allow, deny   list
	hooksOff      bool
	network       string // "" the agent's own, "on", "off"
	reviewer      string
	sandbox       bool
	credits       string
}

// styleCustom is the output-style choice for a style of the user's own.
const styleCustom = "~custom"

// outputStyles are Claude Code's built-in output styles besides its
// default (https://code.claude.com/docs/en/output-styles).
var outputStyles = []string{"Proactive", "Concise", "Explanatory", "Learning"}

func newDraft(cur client.AgentDefault, caps client.AgentCaps) draft {
	d := draft{share: 80, dirs: listOf(cur.Dirs...), instructions: cur.Instructions, args: strings.Join(cur.Args, "\n"),
		allow: listOf(cur.AllowedTools...), deny: listOf(cur.DisallowedTools...), hooksOff: cur.HooksOff,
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
func (d draft) apply(cur client.AgentDefault, caps client.AgentCaps, anyDirs, anyPrompt bool) (client.AgentDefault, error) {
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
		for _, p := range d.dirs.items() {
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
		out.AllowedTools, out.DisallowedTools = d.allow.items(), d.deny.items()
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

// copySettings sets dst's settings (what the draft edits) to src's.
func copySettings(dst *client.AgentDefault, src client.AgentDefault) {
	dst.Compact, dst.MaxTurns, dst.BudgetUSD = src.Compact, src.MaxTurns, src.BudgetUSD
	dst.Dirs, dst.Instructions, dst.Env, dst.Args = src.Dirs, src.Instructions, src.Env, src.Args
	dst.OutputStyle, dst.AllowedTools, dst.DisallowedTools, dst.HooksOff = src.OutputStyle, src.AllowedTools, src.DisallowedTools, src.HooksOff
	dst.NetworkAccess, dst.ApprovalsReviewer, dst.Sandbox, dst.MaxAICredits = src.NetworkAccess, src.ApprovalsReviewer, src.Sandbox, src.MaxAICredits
}

// key is the settings the draft makes for program pr, or why it makes
// none: what changes when the draft is edited.
func (d draft) key(pr client.Program) string {
	dirs, prompt := takes(pr)
	got, err := d.apply(client.AgentDefault{}, pr.Tunable, dirs, prompt)
	if err != nil {
		return "error: " + err.Error()
	}
	return keyOf(got)
}
