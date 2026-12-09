package gateway

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"paddock/internal/config"
	"paddock/internal/pool"
	"paddock/internal/translate"
)

// Difficulty routing (按难度路由): a group with Tiers scores each request
// and sends it to its light, standard or heavy ref. The score is a few
// cheap heuristics on the request itself; no model is asked.

const (
	TierLight    = "light"
	TierStandard = "standard"
	TierHeavy    = "heavy"
)

// defaultHeavyTokens is the context size that alone makes a request heavy.
const defaultHeavyTokens = 60000

// difficulty is a request's tier and why.
type difficulty struct {
	Tier   string
	Reason string
	Score  int
}

// backgroundMarks are prompts agents send for their own housekeeping:
// Claude Code's titles, topic checks and summaries, Codex's compaction.
var backgroundMarks = []string{
	"extract a 2-3 word title",
	"new conversation topic",
	"write a 5-10 word title",
	"generate a concise",
	"context checkpoint compaction",
	"create a detailed summary of the conversation",
	"summarize this coding conversation",
	"summarize the conversation",
}

var (
	heavyWords = regexp.MustCompile(`(?i)\b(refactor\w*|architect\w*|redesign\w*|debug\w*|why|root cause|race condition|deadlock|optimi[sz]\w*|migrat\w*|concurren\w*|prove|algorithm\w*|security|vulnerab\w*)\b|重构|架构|设计|调试|为什么|排查|根因|优化|迁移|并发|死锁|证明|算法`)
	lightWords = regexp.MustCompile(`(?i)\b(rename|typo\w*|format\w*|spelling|translate|lint|bump|comment out|add a comment|fix indentation)\b|重命名|错别字|拼写|格式化|翻译|改个名|加个注释`)
)

// classify scores a request. heavyTokens <= 0 means the default.
func classify(m translate.MsgRequest, raw []byte, model string, heavyTokens int) difficulty {
	if heavyTokens <= 0 {
		heavyTokens = defaultHeavyTokens
	}
	lowModel := strings.ToLower(model)
	if strings.Contains(lowModel, "haiku") || strings.Contains(lowModel, "-nano") || strings.Contains(lowModel, "flash-lite") {
		return difficulty{Tier: TierLight, Reason: "background model " + model}
	}
	turn := latestUserText(m)
	sys := strings.ToLower(m.System.Text())
	lowTurn := strings.ToLower(turn)
	for _, mark := range backgroundMarks {
		if strings.Contains(sys, mark) || strings.Contains(lowTurn, mark) {
			return difficulty{Tier: TierLight, Reason: "background request (" + mark + ")"}
		}
	}

	score := 0
	var why []string
	add := func(n int, reason string) {
		score += n
		why = append(why, reason)
	}

	effort := effortOf(m, raw)
	if effort == "minimal" || effort == "low" || effort == "none" {
		add(-2, "effort "+effort)
	}

	ctx := contextTokens(m)
	switch {
	case ctx >= heavyTokens:
		add(3, fmt.Sprintf("%dk-token context", ctx/1000))
	case ctx >= heavyTokens/3:
		add(1, fmt.Sprintf("%dk-token context", ctx/1000))
	}

	turnTokens := len(turn) / 4
	switch {
	case turnTokens >= 2000:
		add(2, fmt.Sprintf("long prompt (~%dk tokens)", turnTokens/1000))
	case turnTokens >= 400:
		add(1, "long prompt")
	case turn != "" && turnTokens < 8 && len(m.Messages) <= 2:
		add(-2, "very short prompt")
	case turn != "" && turnTokens < 15 && len(m.Messages) <= 2:
		add(-1, "short prompt")
	}

	if longCode(turn) {
		add(1, "long code block")
	}
	if hasImages(m) {
		add(1, "images")
	}
	if len(m.Tools) == 0 {
		add(-1, "no tools")
	}
	if len(m.Messages) >= 60 {
		add(1, fmt.Sprintf("%d turns deep", len(m.Messages)))
	}
	if ws := distinct(heavyWords.FindAllString(turn, -1)); len(ws) > 0 {
		add(min(len(ws)+1, 3), `"`+strings.Join(ws, `", "`)+`"`)
	} else if w := lightWords.FindString(turn); w != "" {
		add(-2, `"`+strings.ToLower(w)+`"`)
	}

	// A high effort is one signal among the others (+2): it adds to a
	// request something else already marks as more than routine, and
	// alone it neither makes a request heavy nor lifts a trivial one out
	// of light. Claude Code asks effort high on every request, "what is
	// 2+2?" too.
	if (effort == "high" || effort == "xhigh" || effort == "max") && score > 0 {
		score += 2
		why = append([]string{"effort " + effort}, why...)
	}

	d := difficulty{Tier: TierStandard, Score: score}
	switch {
	case score >= 3:
		d.Tier = TierHeavy
	case score <= -2:
		d.Tier = TierLight
	}
	if len(why) == 0 {
		why = []string{"no strong signal"}
	}
	if len(why) > 3 {
		why = why[:3]
	}
	d.Reason = strings.Join(why, ", ")
	return d
}

// latestUserText is the text of the last user message that has any: in
// an agent's tool loop the newest message is a tool result, and the task
// is the one the user last typed. Blocks the agent adds itself are not
// the user's (agentBlocks): Claude Code puts its reminders in the same
// message as the typed text, Codex its environment.
func latestUserText(m translate.MsgRequest) string {
	for i := len(m.Messages) - 1; i >= 0; i-- {
		msg := m.Messages[i]
		if msg.Role != "user" {
			continue
		}
		var sb strings.Builder
		for _, b := range msg.Content {
			if b.Type == "text" && !agentBlock(b.Text) {
				sb.WriteString(b.Text)
			}
		}
		if s := strings.TrimSpace(sb.String()); s != "" {
			return s
		}
	}
	return ""
}

// agentBlocks begin the text blocks an agent adds to a user message.
var agentBlocks = []string{"<system-reminder>", "<environment_context>", "<user_instructions>", "# AGENTS.md instructions"}

func agentBlock(s string) bool {
	s = strings.TrimSpace(s)
	for _, p := range agentBlocks {
		if strings.HasPrefix(s, p) {
			return true
		}
	}
	return false
}

// contextTokens is about how many tokens the request carries (four
// characters a token).
func contextTokens(m translate.MsgRequest) int {
	n := len(m.System.Text())
	var count func(c translate.Content)
	count = func(c translate.Content) {
		for _, b := range c {
			n += len(b.Text) + len(b.Input) + len(b.Thinking)
			if b.Content != nil {
				count(*b.Content)
			}
		}
	}
	for _, msg := range m.Messages {
		count(msg.Content)
	}
	return n / 4
}

// effortOf is the reasoning effort the agent asked for, "" for none:
// output_config.effort (Anthropic), reasoning.effort (Responses),
// reasoning_effort (Chat), else from a thinking budget.
func effortOf(m translate.MsgRequest, raw []byte) string {
	var r struct {
		OutputConfig struct {
			Effort string `json:"effort"`
		} `json:"output_config"`
		Reasoning *struct {
			Effort string `json:"effort"`
		} `json:"reasoning"`
		ReasoningEffort string `json:"reasoning_effort"`
	}
	if json.Unmarshal(raw, &r) == nil {
		switch {
		case r.OutputConfig.Effort != "":
			return r.OutputConfig.Effort
		case r.Reasoning != nil && r.Reasoning.Effort != "":
			return r.Reasoning.Effort
		case r.ReasoningEffort != "":
			return r.ReasoningEffort
		}
	}
	if t := m.Thinking; t != nil && t.Type == "enabled" {
		switch {
		case t.BudgetTokens >= 16000:
			return "high"
		case t.BudgetTokens > 0 && t.BudgetTokens <= 2048:
			return "low"
		}
	}
	return ""
}

// longCode reports a fenced code block of 40 lines or more.
func longCode(s string) bool {
	parts := strings.Split(s, "```")
	for i := 1; i < len(parts); i += 2 {
		if strings.Count(parts[i], "\n") >= 40 {
			return true
		}
	}
	return false
}

// tieredGroup is the difficulty-routed group model names, through aliases.
func (g *Gateway) tieredGroup(model string) (config.Group, bool) {
	model = strings.TrimSuffix(model, "[1m]")
	for range 5 {
		a, ok := g.cfg.Aliases[model]
		if !ok {
			break
		}
		model = a
	}
	id, ok := strings.CutPrefix(model, "group/")
	if !ok {
		return config.Group{}, false
	}
	gr, ok := g.group(id)
	return gr, ok && gr.Tiers != nil
}

// pickTier scores a request for a difficulty-routed group and points it
// at the tier's ref; other requests are left alone. A tier that serves
// nothing now (a customised tier naming a group that has become empty),
// or whose every account is resting or used up, gives way to the first of tierChoices that does, and the request's
// route row says so (tierFallback); when none does, the request goes on
// as the tier's own ref and fails there, with that said too.
func (g *Gateway) pickTier(ctx context.Context, in *inbound) {
	gr, ok := g.tieredGroup(in.model)
	if !ok {
		return
	}
	d := classify(in.hub, in.raw, in.model, gr.Tiers.HeavyTokens)
	in.tier, in.tierWhy, in.tierGroup = d.Tier, d.Reason, gr.ID
	in.via, _, in.tierFallback = g.tierRoute(ctx, gr, d.Tier)
}

// tierRoute is the ref a request of tier to the tiered group gr goes to
// now, the first of tierChoices that serves a model (the tier's own ref
// when none does), its targets, and what is to be said when it is not the
// tier's own.
//
// A tier whose every account is resting or used up is passed over as one
// that serves no model: the request goes to a tier with room rather than
// wait hours for the allowance. Only when no choice has room does it go
// as the first that serves a model (the tier's own, when it does) and
// wait there.
func (g *Gateway) tierRoute(ctx context.Context, gr config.Group, tier string) (string, []Target, string) {
	choices := tierChoices(gr.ID, gr.Tiers, tier)
	first := -1 // the first choice that serves a model, room or not
	var firstTs []Target
	for i, c := range choices {
		ts := g.Resolve(ctx, c.ref)
		if len(ts) == 0 {
			continue
		}
		if first < 0 {
			first, firstTs = i, ts
		}
		if !hasRoom(ts) {
			continue
		}
		if i == 0 {
			return c.ref, ts, ""
		}
		return c.ref, ts, fmt.Sprintf("the %s tier (%s) %s now: sent to %s (%s)", tier, choices[0].ref, tierLack(first == 0), c.what, c.ref)
	}
	switch {
	case first < 0:
		return choices[0].ref, nil, fmt.Sprintf("the %s tier (%s) serves no model now, nor does any other tier or automatic group", tier, choices[0].ref)
	case first == 0:
		return choices[0].ref, firstTs, ""
	}
	c := choices[first]
	return c.ref, firstTs, fmt.Sprintf("the %s tier (%s) serves no model now: sent to %s (%s)", tier, choices[0].ref, c.what, c.ref)
}

// tierLack is what a tier passed over lacks: room (resting) or a model.
func tierLack(resting bool) string {
	if resting {
		return "has every account resting or used up"
	}
	return "serves no model"
}

// hasRoom reports whether any account of targets may be sent a request
// now: one not resting, with no window that limits its model used up.
func hasRoom(ts []Target) bool {
	now := pool.Now()
	for _, t := range ts {
		for _, a := range t.Provider.Accounts() {
			if a.State.Resting(now) {
				continue
			}
			if spent, _ := a.State.Spent(t.Model); spent {
				continue
			}
			return true
		}
	}
	return false
}

// tierChoice is a ref a tiered group's request may be routed as, and what
// it is, in words.
type tierChoice struct{ ref, what string }

// tierChoices are the refs a request of tier may go to, in order: the
// tier's own (an unset tier: the group itself, its Models else
// tierDefault's), the group's other tiers as tierDefault orders them
// (standard, heavy, light), then the automatic group of the request's
// tier (group/auto's own: fast, balanced, best) and those of the others.
func tierChoices(id string, t *config.Tiers, tier string) []tierChoice {
	own := t.Ref(tier)
	if own == "" {
		own = "group/" + id
	}
	out := []tierChoice{{own, "the " + tier + " tier"}}
	add := func(ref, what string) {
		if ref == "" || slices.ContainsFunc(out, func(c tierChoice) bool { return c.ref == ref }) {
			return
		}
		out = append(out, tierChoice{ref, what})
	}
	order := []string{TierStandard, TierHeavy, TierLight}
	for _, o := range order {
		add(t.Ref(o), "the "+o+" tier")
	}
	add(autoTiers.Ref(tier), "the automatic "+tier+" group")
	for _, o := range order {
		add(autoTiers.Ref(o), "the automatic "+o+" group")
	}
	return out
}

// tierDefault is the ref a tiered group serves when no request is scored
// (a listing, or a tier left empty): standard, else heavy, else light.
func tierDefault(t *config.Tiers) string {
	for _, r := range []string{t.Standard, t.Heavy, t.Light} {
		if r != "" {
			return r
		}
	}
	return ""
}

// distinct lowercases words and drops repeats, keeping the order.
func distinct(ws []string) []string {
	var out []string
	for _, w := range ws {
		if w = strings.ToLower(w); !slices.Contains(out, w) {
			out = append(out, w)
		}
	}
	return out
}
