package providers

import (
	"regexp"
	"strconv"
	"strings"
)

// What a Claude subscription offers beyond its models, as Claude Code's
// documentation tells it (code.claude.com/docs/en/model-config, "Extended
// context"; code.claude.com/docs/en/fast-mode):
//
//   - The 1M context window: Fable, Sonnet 5 and later, Haiku 5.5 and
//     Opus 4.7 and later have it natively, no [1m] needed. Opus 4.6 and
//     Sonnet 4.6 reach it only through their [1m] variant ("opus[1m]",
//     "claude-opus-4-6[1m]"), which Opus 4.6 has included on Max, Ultra,
//     Team and Enterprise and on usage credits on Pro, and Sonnet 4.6 on
//     usage credits on every plan. Older models have no 1M window.
//   - Fast mode: Fable 5.2, Opus 5.5 and Opus 5, on every subscription
//     plan but only on usage credits (never the plan's own allowance);
//     a Team or Enterprise owner must turn it on. It is asked with
//     `--settings '{"fastMode":true}'`; where it is refused Claude Code
//     runs at standard speed itself.
//
// Paddock cannot see whether an account has usage credits on, so a 1M
// variant the plan does not include is not asked for (the request runs
// with the standard window, and says so): it would bill the credits
// without the person choosing it. Fast mode is a choice to pay more, so
// it is asked for wherever the model has it, and Claude Code's own
// fallback is reported.

// Long-context support of a Claude model on a plan.
const (
	longNative   = "native"   // the model has 1M without [1m]
	longIncluded = "included" // its [1m] variant is in the plan
	longCredits  = "credits"  // its [1m] variant is on usage credits only
	longNone     = "none"     // no 1M window
)

var claudeVersion = regexp.MustCompile(`(opus|sonnet|haiku|fable|mythos)-(\d+)(?:-(\d+))?`)

// claudeFamily reads a Claude model id or alias as its family and version
// (major, minor); an alias is the family's newest model.
func claudeFamily(model string) (family string, major, minor int) {
	m := strings.ToLower(strings.TrimSuffix(model, "[1m]"))
	if i := strings.LastIndex(m, "/"); i >= 0 {
		m = m[i+1:]
	}
	switch m {
	case "opus", "best", "opusplan":
		return "opus", 99, 0
	case "sonnet":
		return "sonnet", 99, 0
	case "haiku":
		return "haiku", 99, 0
	case "fable":
		return "fable", 99, 0
	}
	sm := claudeVersion.FindStringSubmatch(m)
	if sm == nil {
		return "", 0, 0
	}
	major, _ = strconv.Atoi(sm[2])
	if sm[3] != "" && len(sm[3]) <= 2 { // not a date
		minor, _ = strconv.Atoi(sm[3])
	}
	return sm[1], major, minor
}

func atLeast(major, minor, wantMajor, wantMinor int) bool {
	return major > wantMajor || (major == wantMajor && minor >= wantMinor)
}

// claudeLong is model's 1M context on plan (pro, max, ultra, team,
// enterprise...).
func claudeLong(model, plan string) string {
	fam, major, minor := claudeFamily(model)
	switch {
	case fam == "fable" || fam == "mythos":
		return longNative
	case fam == "sonnet" && major >= 5, fam == "haiku" && atLeast(major, minor, 5, 5), fam == "opus" && atLeast(major, minor, 4, 7):
		return longNative
	case fam == "opus" && major == 4 && minor == 6:
		switch strings.ToLower(plan) {
		case "max", "ultra", "team", "enterprise":
			return longIncluded
		}
		return longCredits
	case fam == "sonnet" && major == 4 && minor == 6:
		return longCredits
	}
	return longNone
}

// claudeFastModel reports whether model has fast mode.
func claudeFastModel(model string) bool {
	fam, major, minor := claudeFamily(model)
	switch fam {
	case "fable":
		return atLeast(major, minor, 5, 2)
	case "opus":
		return (major == 5 && (minor == 0 || minor == 5)) || major == 99
	}
	return false
}

// claudeFastPlan is why plan has no fast mode, "" when it has (on usage
// credits).
func claudeFastPlan(plan string) string {
	switch strings.ToLower(plan) {
	case "pro", "max", "ultra", "team", "enterprise", "":
		return ""
	}
	return "the " + plan + " plan has no fast mode"
}

// claudeCaps is what plan offers of models.
func claudeCaps(models []string, plan string) Caps {
	var c Caps
	for _, m := range models {
		switch claudeLong(m, plan) {
		case longIncluded:
			c.Long = append(c.Long, m)
		case longCredits:
			c.LongCredits = append(c.LongCredits, m)
		}
		if claudeFastModel(m) && claudeFastPlan(plan) == "" {
			c.Fast = append(c.Fast, m)
		}
	}
	if len(c.Fast) > 0 {
		c.FastNote = "usage credits"
		switch strings.ToLower(plan) {
		case "team", "enterprise":
			c.FastNote = "usage credits, once an owner turns it on"
		}
	}
	return c
}

// claudeIntent settles what a turn for model on plan asks Claude Code:
// the 1M variant and fast mode where the plan has them, and the notes
// saying what it runs without.
func claudeIntent(model, plan string, long, fast bool) (useLong, useFast bool, notes []string) {
	if long {
		switch claudeLong(model, plan) {
		case longIncluded:
			useLong = true
		case longCredits:
			notes = append(notes, "1M context: "+model+"[1m] is on usage credits only on the "+planName(plan)+" plan; ran with the standard window")
		case longNone:
			notes = append(notes, "1M context: "+model+" has no 1M window; ran with its standard window")
		}
	}
	if fast {
		switch {
		case !claudeFastModel(model):
			notes = append(notes, "fast mode: "+model+" has none; ran at standard speed")
		case claudeFastPlan(plan) != "":
			notes = append(notes, "fast mode: "+claudeFastPlan(plan)+"; ran at standard speed")
		default:
			useFast = true
		}
	}
	return useLong, useFast, notes
}

func planName(plan string) string {
	if plan == "" {
		return "account's"
	}
	return plan
}

// ClaudeEffort is effort as Claude Code's --effort takes it (low, medium,
// high, xhigh, max: code.claude.com/docs/en/cli-reference), from any
// agent's word for it: Codex's minimal and none are low, its ultra max.
// "" is the model's default; a word it doesn't know is left out.
func ClaudeEffort(e string) string {
	switch e = strings.ToLower(strings.TrimSpace(e)); e {
	case "low", "medium", "high", "xhigh", "max":
		return e
	case "minimal", "none":
		return "low"
	case "ultra":
		return "max"
	}
	return ""
}
