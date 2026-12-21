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

// difficulty is a request's tier and why: Reason in words, Codes the
// same signals as codes (reasons.go).
type difficulty struct {
	Tier   string
	Reason string
	Codes  []Code
	Score  int
}

// backgroundMarks are prompts agents send for their own housekeeping:
// Claude Code's titles, topic checks and summaries.
var backgroundMarks = []string{
	"extract a 2-3 word title",
	"new conversation topic",
	"write a 5-10 word title",
	"generate a concise",
	"summarize this coding conversation",
	"summarize the conversation",
}

// compactMarks are the prompts an agent compacts its own conversation
// with: Codex's checkpoint, Claude Code's /compact. A compaction is the
// conversation itself, whole, asked for a summary: it goes where the
// conversation's turns go (its group, its tier, its account and prompt
// cache), never to the titles group or the light tier (magpie keeps a
// compaction on the model asked, codexCompactTo).
var compactMarks = []string{
	"context checkpoint compaction",
	"create a detailed summary of the conversation",
}

// isCompaction reports whether the request compacts its conversation: a
// Responses compaction (compact), or a compaction prompt.
func isCompaction(m translate.MsgRequest, compact bool) bool {
	if compact {
		return true
	}
	sys := strings.ToLower(m.System.Text())
	turn := strings.ToLower(latestUserText(m))
	for _, mark := range compactMarks {
		if strings.Contains(sys, mark) || strings.Contains(turn, mark) {
			return true
		}
	}
	return false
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
		return tierOf(TierLight, 0, []Code{code(SigBackgroundModel, model)})
	}
	turn := latestUserText(m)
	sys := strings.ToLower(m.System.Text())
	lowTurn := strings.ToLower(turn)
	for _, mark := range backgroundMarks {
		if strings.Contains(sys, mark) || strings.Contains(lowTurn, mark) {
			return tierOf(TierLight, 0, []Code{code(SigBackground, mark)})
		}
	}

	score := 0
	var why []Code
	add := func(n int, c Code) {
		score += n
		why = append(why, c)
	}

	effort := effortOf(m, raw)
	if effort == "minimal" || effort == "low" || effort == "none" {
		add(-2, code(SigEffort, effort))
	}

	ctx := contextTokens(m)
	switch {
	case ctx >= heavyTokens:
		add(3, code(SigContext, fmt.Sprint(ctx/1000)))
	case ctx >= heavyTokens/3:
		add(1, code(SigContext, fmt.Sprint(ctx/1000)))
	}

	turnTokens := len(turn) / 4
	switch {
	case turnTokens >= 2000:
		add(2, code(SigLongPrompt, fmt.Sprint(turnTokens/1000)))
	case turnTokens >= 400:
		add(1, code(SigLongPrompt))
	case turn != "" && turnTokens < 8 && len(m.Messages) <= 2:
		add(-2, code(SigVeryShortPrompt))
	case turn != "" && turnTokens < 15 && len(m.Messages) <= 2:
		add(-1, code(SigShortPrompt))
	}

	if longCode(turn) {
		add(1, code(SigLongCode))
	}
	if hasImages(m) {
		add(1, code(SigImages))
	}
	if len(m.Tools) == 0 {
		add(-1, code(SigNoTools))
	}
	if len(m.Messages) >= 60 {
		add(1, code(SigTurns, fmt.Sprint(len(m.Messages))))
	}
	if ws := distinct(heavyWords.FindAllString(turn, -1)); len(ws) > 0 {
		add(min(len(ws)+1, 3), code(SigHeavyWords, ws...))
	} else if w := lightWords.FindString(turn); w != "" {
		add(-2, code(SigLightWord, strings.ToLower(w)))
	}

	// A high effort is one signal among the others (+2): it adds to a
	// request something else already marks as more than routine, and
	// alone it neither makes a request heavy nor lifts a trivial one out
	// of light. Claude Code asks effort high on every request, "what is
	// 2+2?" too.
	if (effort == "high" || effort == "xhigh" || effort == "max") && score > 0 {
		score += 2
		why = append([]Code{code(SigEffort, effort)}, why...)
	}

	tier := TierStandard
	switch {
	case score >= 3:
		tier = TierHeavy
	case score <= -2 && len(m.Tools) > 0:
		// An agent's turn (it brings tools) never starts light: its first
		// words are often short ("fix the login bug", 修一下登录), and the
		// whole conversation stays on the model its first turn got.
		// Light is for the housekeeping above and for plain chat, as
		// Claude Code keeps Haiku for its own background work.
		why = append([]Code{code(SigAgentFloor)}, why...)
	case score <= -2:
		tier = TierLight
	}
	if len(why) == 0 {
		why = []Code{code(SigNone)}
	}
	if len(why) > 3 {
		why = why[:3]
	}
	return tierOf(tier, score, why)
}

// tierOf is a difficulty of tier, said by its signals.
func tierOf(tier string, score int, why []Code) difficulty {
	return difficulty{Tier: tier, Score: score, Codes: why, Reason: signalsText(why)}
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

// isBackgroundRequest reports whether the request is an agent's stateless
// housekeeping task (title, topic check, summary, or explicit
// background model). Such requests route to the light tier without reading
// or overwriting the main conversation's sticky prompt-cache slot.
func isBackgroundRequest(m translate.MsgRequest, model string, compact bool) bool {
	if isCompaction(m, compact) {
		return false // the conversation's own request (compactMarks)
	}
	lowModel := strings.ToLower(model)
	if strings.Contains(lowModel, "haiku") || strings.Contains(lowModel, "-nano") || strings.Contains(lowModel, "flash-lite") {
		return true
	}
	turn := latestUserText(m)
	sys := strings.ToLower(m.System.Text())
	lowTurn := strings.ToLower(turn)
	for _, mark := range backgroundMarks {
		if strings.Contains(sys, mark) || strings.Contains(lowTurn, mark) {
			return true
		}
	}
	return false
}

// stickySlotAvailable checks whether st's (provider, model, account) is
// still present in targets and healthy (not resting, not spent, < 98% used).
func (g *Gateway) stickySlotAvailable(targets []Target, st stick) bool {
	now := pool.Now()
	for _, t := range targets {
		if t.Provider.ID() != st.provider || t.Model != st.model {
			continue
		}
		for _, a := range t.Provider.Accounts() {
			if a.ID != st.account {
				continue
			}
			if a.State.RestingFor(t.Model, now) {
				return false
			}
			if spent, _ := a.State.Spent(t.Model); spent {
				return false
			}
			if used, _ := a.State.UsedFor(t.Model); used >= 98 && !a.State.OnOverflowCredits(t.Model, now) {
				return false
			}
			return true
		}
	}
	return false
}

// pickTier scores a request for a difficulty-routed group and points it
// at the tier's ref; other requests are left alone.
//
// Prompt Cache Invariant:
//   - Stateless background/housekeeping requests route to TierLight without
//     touching the session's sticky slot.
//   - Normal conversation turns with an active, healthy sticky slot keep
//     that turn-1 tier/model/account locked instead of re-classifying and
//     flipping models mid-session.
func (g *Gateway) pickTier(ctx context.Context, in *inbound) {
	gr, ok := g.tieredGroup(in.model)
	if !ok {
		return
	}
	if !in.background && in.stick != "" {
		if st, ok := g.sticky.get(in.stick); ok && st.via != "" {
			prevTargets := g.Resolve(ctx, st.via)
			if g.stickySlotAvailable(prevTargets, st) {
				in.via = st.via
				in.tier = st.tier
				in.tierGroup = gr.ID
				in.tierCodes = []Code{code(SigStickySession)}
				in.tierWhy = signalsText(in.tierCodes)
				return
			}
		}
	}
	d := classify(in.hub, in.raw, in.model, gr.Tiers.HeavyTokens)
	in.tier, in.tierWhy, in.tierCodes, in.tierGroup = d.Tier, d.Reason, d.Codes, gr.ID
	var fb *Code
	in.via, _, fb = g.tierRoute(ctx, gr, d.Tier)
	if fb != nil {
		in.tierFallback, in.tierFallbackCode = fallbackText(*fb), fb
	}
}

// tierRoute is the ref a request of tier to the tiered group gr goes to
// now, the first of tierChoices that serves a model and has room, its
// targets, and, when it is not the tier's own, what is to be said
// (FallEmpty, FallResting, FallNone).
//
// A tier whose every account is resting or used up is passed over as one
// that serves no model: the request goes to a tier with room rather than
// wait hours for the allowance. Only when no choice has room does it go
// as the first that serves a model (the tier's own, when it does) and
// wait there.
func (g *Gateway) tierRoute(ctx context.Context, gr config.Group, tier string) (string, []Target, *Code) {
	choices := tierChoices(gr.ID, gr.Tiers, tier)
	own := choices[0]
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
			return c.ref, ts, nil
		}
		why := FallEmpty
		if first == 0 {
			why = FallResting
		}
		fb := code(why, tier, own.ref, c.kind, c.tier, c.ref)
		return c.ref, ts, &fb
	}
	switch {
	case first < 0:
		fb := code(FallNone, tier, own.ref)
		return own.ref, nil, &fb
	case first == 0:
		return own.ref, firstTs, nil
	}
	c := choices[first]
	fb := code(FallEmpty, tier, own.ref, c.kind, c.tier, c.ref)
	return c.ref, firstTs, &fb
}

// retier is, for a tiered request nothing served, the targets of the
// tier it is to go to now, when that is not the one it went to (whose
// accounts all refused it and rest); none otherwise, or when it was
// re-tiered already.
func (g *Gateway) retier(ctx context.Context, in *inbound) []Target {
	if in.tier == "" || in.retiered {
		return nil
	}
	gr, ok := g.tieredGroup(in.model)
	if !ok {
		return nil
	}
	ref, ts, fb := g.tierRoute(ctx, gr, in.tier)
	if ref == in.routeAs() || len(ts) == 0 || !hasRoom(ts) {
		return nil
	}
	in.retiered, in.via = true, ref
	in.tierFallback, in.tierFallbackCode = "", nil
	if fb != nil {
		in.tierFallback, in.tierFallbackCode = fallbackText(*fb), fb
	}
	return ts
}

// fallbackText is a tier fallback in English.
func fallbackText(c Code) string {
	tier, ref := c.arg(0), c.arg(1)
	switch c.Code {
	case FallNone:
		return fmt.Sprintf("the %s tier (%s) serves no model now, nor does any other tier or automatic group", tier, ref)
	case FallResting, FallEmpty:
		lack := "serves no model"
		if c.Code == FallResting {
			lack = "has every account resting or used up"
		}
		what := "the " + c.arg(3) + " tier"
		if c.arg(2) == "auto" {
			what = "the automatic " + c.arg(3) + " group"
		}
		return fmt.Sprintf("the %s tier (%s) %s now: sent to %s (%s)", tier, ref, lack, what, c.arg(4))
	}
	return c.Code
}

// hasRoom reports whether any account of targets may be sent a request
// now: one not resting, with no window that limits its model used up.
func hasRoom(ts []Target) bool {
	now := pool.Now()
	for _, t := range ts {
		for _, a := range t.Provider.Accounts() {
			if a.State.RestingFor(t.Model, now) {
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
// it is: one of the group's tiers (kind "tier") or an automatic group
// (kind "auto"), of tier.
type tierChoice struct{ ref, kind, tier string }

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
	out := []tierChoice{{own, "tier", tier}}
	add := func(ref, kind, of string) {
		if ref == "" || slices.ContainsFunc(out, func(c tierChoice) bool { return c.ref == ref }) {
			return
		}
		out = append(out, tierChoice{ref, kind, of})
	}
	order := []string{TierStandard, TierHeavy, TierLight}
	for _, o := range order {
		add(t.Ref(o), "tier", o)
	}
	add(autoTiers.Ref(tier), "auto", tier)
	for _, o := range order {
		add(autoTiers.Ref(o), "auto", o)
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
