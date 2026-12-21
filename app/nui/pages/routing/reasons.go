package routing

import (
	"strings"

	"paddock/app/client"
	"paddock/app/nui"
)

// The gateway's reasons, said in the UI language from the codes it sends
// beside its English words (internal/gateway/reasons.go). An entry from a
// gateway that sends no codes shows its words as they came.

// whyOf is what the log's Why column says of r.
func whyOf(r client.RouteEntry) string {
	if dc := r.DecisionCode; dc != nil {
		return decisionText(r, dc)
	}
	why := reasonOf(r)
	switch {
	case r.Decision != "":
		return r.Decision
	case len(r.TierCodes) > 0:
		return tierHead(r) + " · " + why
	case r.TierReason != "":
		return r.TierReason + " · " + why
	}
	return why
}

// whyInLog is whyOf for the log's table, whose other columns name the
// tier, the model and the account: only the tier's signals and why that
// account.
func whyInLog(r client.RouteEntry) string {
	dc := r.DecisionCode
	if dc == nil {
		return whyOf(r)
	}
	var parts []string
	if len(r.TierCodes) > 0 {
		parts = append(parts, signalsText(r.TierCodes))
	} else if w := groupWhat[dc.Group]; w != "" && r.Tier == "" {
		parts = append(parts, nui.T(w))
	}
	if w := accountWhy(dc.Why); w != "" {
		parts = append(parts, w)
	}
	sep := "; "
	if nui.Lang() == "zh" {
		sep = "；"
	}
	return strings.Join(parts, sep)
}

// tierWhy is a tier's signals, for its chip's tooltip.
func tierWhy(r client.RouteEntry) string {
	if len(r.TierCodes) > 0 {
		return signalsText(r.TierCodes)
	}
	return r.TierReason
}

// reasonOf is r's Reason: from its codes, else its words.
func reasonOf(r client.RouteEntry) string {
	if len(r.ReasonCodes) == 0 {
		return whyText(r.Reason)
	}
	var out []string
	for _, c := range r.ReasonCodes {
		out = append(out, reasonText(c))
	}
	return strings.Join(out, listSep())
}

func reasonText(c client.ReasonCode) string {
	a := c.Arg(0)
	switch c.Code {
	case "failover":
		return nui.T("failover: {0} earlier tries failed", a)
	case "sticky":
		return nui.T("session sticky (prompt cache)")
	case "first_by":
		name := strategyName[a]
		if name == "" {
			name = a
		}
		return nui.T("first by {0}", nui.T(name))
	case "others_resting":
		return nui.T("earlier accounts resting or lacking the model")
	case "waited":
		return nui.T("waited {0} for a Claude Code process", a)
	case "model_gone":
		return nui.T("{0} no longer has {1}: left out of its models", a, c.Arg(1))
	case "no_provider":
		return nui.T("no provider serves {0}", a)
	}
	return c.Code
}

// signalText is one difficulty signal.
func signalText(c client.ReasonCode) string {
	a := c.Arg(0)
	switch c.Code {
	case "background_model":
		return nui.T("background model {0}", a)
	case "background":
		return nui.T("the agent's own background request")
	case "effort":
		if w := effortWords[a]; w != "" {
			return nui.T(w)
		}
		return nui.T("effort {0}", a)
	case "context":
		return nui.T("{0}k-token context", a)
	case "long_prompt":
		if a != "" {
			return nui.T("long prompt (~{0}k tokens)", a)
		}
		return nui.T("long prompt")
	case "very_short_prompt":
		return nui.T("very short prompt")
	case "short_prompt":
		return nui.T("short prompt")
	case "long_code":
		return nui.T("long code block")
	case "images":
		return nui.T("images")
	case "no_tools":
		return nui.T("no tools")
	case "turns":
		return nui.T("{0} turns deep", a)
	case "heavy_words", "light_word":
		sep := "”, “"
		if nui.Lang() == "zh" {
			sep = "”、“"
		}
		return nui.T("says {0}", "“"+strings.Join(c.Args, sep)+"”")
	case "no_signal":
		return nui.T("no strong signal")
	case "agent_floor":
		return nui.T("an agent's turn starts at standard")
	}
	return c.Code
}

// effortWords are the efforts an agent asks, as a signal.
var effortWords = map[string]string{"none": "effort none", "minimal": "effort minimal", "low": "effort low",
	"high": "effort high", "xhigh": "effort xhigh", "max": "effort max"}

func signalsText(cs []client.ReasonCode) string {
	var out []string
	for _, c := range cs {
		out = append(out, signalText(c))
	}
	return strings.Join(out, listSep())
}

// tierHead is "Light tier: short prompt, …".
func tierHead(r client.RouteEntry) string {
	n := tierName[r.Tier]
	if n == "" {
		n = r.Tier
	}
	if len(r.TierCodes) == 0 {
		return nui.T(n)
	}
	return nui.T("{0}: {1}", nui.T(n), signalsText(r.TierCodes))
}

// groupWhat is what an automatic group picks, as a decision begins.
var groupWhat = map[string]string{"best": "strongest available", "fast": "fastest available", "balanced": "mid-strength"}

// strategyWhy is why the first account by a strategy was chosen.
var strategyWhy = map[string]string{
	"smart":  "its quota renews soonest",
	"order":  "first in your order",
	"rotate": "its turn",
	"usage":  "least used",
	"pace":   "most quota left for the time to its reset",
}

// decisionText is an automatic group's decision: "Heavy tier: effort
// high, … → claude-opus-5-5 on Claude Max, its quota renews soonest".
func decisionText(r client.RouteEntry, dc *client.DecisionCode) string {
	head := ""
	switch {
	case r.Tier != "":
		head = tierHead(r)
	case groupWhat[dc.Group] != "":
		head = nui.T(groupWhat[dc.Group])
	default:
		head = "group/" + dc.Group
	}
	why := accountWhy(dc.Why)
	to := dc.Model
	if dc.Account != "" {
		to = nui.T("{0} on {1}", dc.Model, dc.Account)
	}
	if why == "" {
		return head + " → " + to
	}
	return head + " → " + to + listSep() + why
}

// accountWhy is why a decision's account was chosen.
func accountWhy(w client.ReasonCode) string {
	switch w.Code {
	case "passed":
		return nui.T("{0} was used up or failing", w.Arg(0))
	case "failed_before":
		return nui.T("the ones before it failed")
	case "sticky":
		return nui.T("same account as last time, its prompt cache is there")
	case "strategy":
		if s := strategyWhy[w.Arg(0)]; s != "" {
			return nui.T(s)
		}
	case "others_resting":
		return nui.T("the others were resting or used up")
	}
	return ""
}

// listSep joins the parts of a reason: ", ", or "，" in Chinese.
func listSep() string {
	if nui.Lang() == "zh" {
		return "，"
	}
	return ", "
}
