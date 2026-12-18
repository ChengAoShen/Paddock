package gateway

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"paddock/internal/masking"
	"paddock/internal/pool"
	"paddock/internal/providers"
	"paddock/internal/translate"
)

// The request path: an agent's request read and dispatched, and the
// helpers it and the error replies use.

type inbound struct {
	format  providers.Format
	raw     []byte
	hub     translate.MsgRequest
	model   string
	stream  bool
	compact bool
	session string
	// paddock is Paddock's own session id (x-paddock-session, or the
	// /s/<id>/ path prefix for agents that send no header), what the
	// app knows a session by; session is the agent's own conversation id.
	paddock string
	// harness is the calling agent's native family (claude, codex, gemini,
	// grok, or "") used by Harness Affinity.
	harness string
	// background marks stateless housekeeping requests (titles, summaries,
	// compaction, background models) that split off without touching stickiness.
	background bool
	stick      string          // session stickiness key, "" when off
	used       translate.Usage // what the answer used, once served
	// via is what the request is routed as when it differs from model: a
	// difficulty-routed group's chosen tier ref.
	via                      string
	tier, tierWhy, tierGroup string
	tierCodes                []Code // tierWhy as codes
	// tierFallback says the scored tier served nothing and what the
	// request went to instead (pickTier), tierFallbackCode as a code.
	tierFallback     string
	tierFallbackCode *Code
	retiered         bool // sent on to another tier after its own refused it (retier)
	// defaulted: the request asked for group/auto and went to the group
	// that is the default for this role (Group.DefaultFor).
	defaulted string
	// geminiArray: a Gemini stream asked without alt=sse, answered as a
	// JSON array of one response.
	geminiArray bool
	// What the agent asked beyond the model, in one notion for every
	// vendor (providers.Request): the 1M context, fast serving, effort.
	long          bool
	speed, effort string
	// notes are what the account that answered did otherwise than asked.
	notes []string
	cost  float64 // the answer's list-price cost, in USD, when priced
	// waited is how long the request queued for a Claude Code process.
	waited time.Duration
	// masker put placeholders in what was sent (mask.go): the answer has
	// them put back. nil when nothing was masked.
	masker *masking.Masker
	// cacheRetention is a Responses client's prompt_cache_retention
	// ("in_memory" keeps a Claude model's added cache marks at 5m)
	cacheRetention string
	// cacheKey is the client's own prompt_cache_key, kept (cachekey.go)
	cacheKey string
	// nativeCompact is a compaction request as Codex sent it, for the
	// ChatGPT backend (compact.go)
	nativeCompact []byte
	// agent is Claude Code's subagent id (x-claude-code-agent-id)
	agent string
	// keptAgain: the attempt is on the slot the conversation is kept on
	// (sticky, first), which a passing failure asks again once (attempt)
	keptAgain bool
}

// intentFrom reads what the agent asked beyond the model, whichever
// vendor's words it used: the 1M context as a model id ending in [1m] or
// Anthropic's context-1m beta; fast serving as Anthropic's "speed":"fast"
// or OpenAI's service_tier "fast" (Codex) or "priority"; effort as
// Anthropic's output_config.effort, the Responses reasoning.effort or
// Chat's reasoning_effort.
func intentFrom(r *http.Request, in *inbound) {
	in.long = strings.HasSuffix(in.model, "[1m]") || strings.Contains(r.Header.Get("anthropic-beta"), "context-1m")
	var b struct {
		Speed       string `json:"speed"`
		ServiceTier string `json:"service_tier"`
		Output      struct {
			Effort string `json:"effort"`
		} `json:"output_config"`
		Reasoning *struct {
			Effort string `json:"effort"`
		} `json:"reasoning"`
		ReasoningEffort string `json:"reasoning_effort"`
	}
	if in.format == providers.Gemini || json.Unmarshal(in.raw, &b) != nil {
		return
	}
	switch {
	case b.Speed == "fast", b.ServiceTier == "fast", b.ServiceTier == "priority":
		in.speed = providers.SpeedFast
	}
	switch {
	case b.Output.Effort != "":
		in.effort = b.Output.Effort
	case b.Reasoning != nil && b.Reasoning.Effort != "":
		in.effort = b.Reasoning.Effort
	default:
		in.effort = b.ReasoningEffort
	}
}

// sessionHeaders name a conversation, in the order they are trusted.
var sessionHeaders = []string{"x-claude-code-session-id", "session_id", "session-id", "x-session-id", "x-session-affinity", "x-conversation-id"}

func (g *Gateway) parse(f providers.Format, r *http.Request, raw []byte) (*inbound, error) {
	in := &inbound{format: f, raw: raw}
	var err error
	if f == providers.Responses {
		raw, in.compact, in.nativeCompact = prepareCompaction(raw)
		in.raw = raw
	}
	switch f {
	case providers.Anthropic:
		err = json.Unmarshal(raw, &in.hub)
	case providers.Chat:
		var c translate.ChatRequest
		if err = json.Unmarshal(raw, &c); err == nil {
			in.hub, err = translate.ChatToMessages(c)
			in.cacheKey = c.PromptCacheKey
		}
	case providers.Responses:
		var rr translate.RespRequest
		if err = json.Unmarshal(raw, &rr); err == nil {
			in.hub, err = translate.ResponsesToMessages(rr)
			in.session = rr.PromptCacheKey
			in.cacheRetention = rr.PromptCacheRetention
			in.cacheKey = rr.PromptCacheKey
		}
	}
	if err != nil {
		return nil, err
	}
	in.model, in.stream = in.hub.Model, in.hub.Stream
	in.harness = detectHarness(r, f)
	sessionFrom(r, in)
	intentFrom(r, in)
	return in, nil
}

func (g *Gateway) serve(f providers.Format) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		raw, err := readBody(r)
		if err != nil {
			writeError(w, f, http.StatusBadRequest, "invalid_request_error", err.Error())
			return
		}
		in, err := g.parse(f, r, raw)
		if err != nil {
			writeError(w, f, http.StatusBadRequest, "invalid_request_error", "cannot parse request: "+err.Error())
			return
		}
		g.dispatch(w, r, in)
	}
}

// dispatch routes a parsed request, passing Claude sign-ins through when
// no provider serves the model.
func (g *Gateway) dispatch(w http.ResponseWriter, r *http.Request, in *inbound) {
	in.background = isBackgroundRequest(in.hub, in.model, in.compact)
	if g.unalias(in.model) == "group/"+AutoGroup {
		// Only group/auto has a default group: the team layer is asked
		// who the caller is for it alone, not on every request.
		g.applyDefault(in, g.roleOf(r, in))
	}
	if !in.background {
		in.stick = g.stickKey(in)
	}
	g.pickTier(r.Context(), in)
	targets := g.Resolve(r.Context(), in.routeAs())
	if g.shouldFilterScarce(in) {
		targets = filterScarceTargets(targets)
	}
	if len(targets) == 0 {
		if in.format == providers.Anthropic && hasAnthropicCredential(r) {
			start := time.Now()
			status, u := g.passthrough(w, r, in.raw, in.logSession())
			e := RouteEntry{Time: start, Model: in.model, Provider: "anthropic", Upstream: in.model, Account: OwnSignIn, Own: true,
				Session: in.logSession(), AgentSession: in.agentSession(), Reason: "the agent's own Claude sign-in, passed through",
				Status: status, InputTokens: u.InputTokens + u.CacheReadInputTokens + u.CacheCreationInputTokens, OutputTokens: u.OutputTokens,
				Latency: int(time.Since(start).Milliseconds())}
			g.routes.add(e)
			g.flow.add(e, nil)
			return
		}
		// nothing serves it: a row like any other request's
		e := RouteEntry{Time: time.Now(), Model: in.model, Session: in.logSession(), AgentSession: in.agentSession(),
			Group: in.tierGroup, Tier: in.tier, TierReason: in.tierWhy, TierFallback: in.tierFallback,
			TierCodes: in.tierCodes, TierFallbackCode: in.tierFallbackCode, Status: http.StatusNotFound}
		e.because(code(ReasonNoProvider, in.routeAs()))
		if e.Group == "" && strings.HasPrefix(in.model, "group/") {
			e.Group = strings.TrimPrefix(in.model, "group/")
		}
		g.routes.add(e)
		g.flow.add(e, nil)
		writeError(w, in.format, http.StatusNotFound, "not_found_error", g.unservedText(r.Context(), in.routeAs()))
		return
	}
	g.route(w, r, in, targets)
}

// unservedText says why nothing serves model, which resolves to no
// target: a group Routing has none of, a group none of whose models a
// provider of the pool serves (or none of the kind of subscription the
// session is held to), or a model no provider has. A Codex session that
// could not switch to a group was told only "no provider serves model".
func (g *Gateway) unservedText(ctx context.Context, model string) string {
	id, isGroup := strings.CutPrefix(model, "group/")
	kind := onlyKind(ctx)
	switch {
	case isGroup && !g.knownRef(model, nil):
		return fmt.Sprintf("no group %q in Routing: it was renamed or removed; pick another group or a model", id)
	case isGroup && kind != "" && len(notBorrowed(ctx, g.resolve(ctx, model, 0))) > 0:
		return fmt.Sprintf("group %q has no %s model, and this session is held to its own %s accounts; start it through the quota pool to use the group", id, kind, kind)
	case isGroup:
		return fmt.Sprintf("group %q has no model a provider of the pool serves now; add one to it in Routing, or pick a model", id)
	case kind != "":
		return fmt.Sprintf("no %s account serves model %q, and this session is held to its own %s accounts", kind, model, kind)
	}
	if pid, _, ok := strings.Cut(model, "/"); ok && g.provider(pid) == nil {
		// a vendor with no account here (Claude's, with no login in the
		// pool): nothing goes to the program's own sign-in instead
		return fmt.Sprintf("no provider serves model %q. %s", model, NoAccount)
	}
	return fmt.Sprintf("no provider serves model %q", model)
}

func userTurn(m translate.MsgRequest) bool {
	if len(m.Messages) == 0 {
		return true
	}
	last := m.Messages[len(m.Messages)-1]
	if last.Role != "user" {
		return false
	}
	for _, b := range last.Content {
		if b.Type == "tool_result" {
			return false
		}
	}
	return true
}

func hasImages(m translate.MsgRequest) bool {
	for _, msg := range m.Messages {
		for _, b := range msg.Content {
			if b.Type == "image" {
				return true
			}
			if b.Type == "tool_result" && b.Content != nil {
				for _, c := range *b.Content {
					if c.Type == "image" {
						return true
					}
				}
			}
		}
	}
	return false
}

func hasAnthropicCredential(r *http.Request) bool {
	auth := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	return strings.HasPrefix(auth, "sk-ant-") || strings.HasPrefix(r.Header.Get("x-api-key"), "sk-ant-")
}

func truncate(b []byte, n int) string {
	if len(b) > n {
		return string(b[:n]) + "…"
	}
	return string(b)
}

func errType(status int) string {
	switch status {
	case 401, 403:
		return "authentication_error"
	case 404:
		return "not_found_error"
	case 429:
		return "rate_limit_error"
	case 400, 422:
		return "invalid_request_error"
	}
	return "api_error"
}

// noWebSocket answers Codex's WebSocket for the Responses API: the
// gateway serves it over HTTPS alone. 426 Upgrade Required is the status
// Codex takes for "use HTTPS" (a 405 it reported in the conversation as a
// fallback warning).
func noWebSocket(w http.ResponseWriter, r *http.Request) {
	writeError(w, providers.Responses, http.StatusUpgradeRequired, "invalid_request_error", "this gateway serves the Responses API over HTTPS only")
}

// writeError replies with an error in the agent's format.
func writeError(w http.ResponseWriter, f providers.Format, status int, typ, msg string) {
	code := typ
	if status == http.StatusBadRequest && pool.TooLong(msg) {
		// said the way the agent's own API says it, so it compacts the
		// conversation rather than stopping (magpie's writeErrorSaid):
		// Claude Code reads "prompt is too long", OpenAI clients the code
		code = "context_length_exceeded"
		if f == providers.Anthropic && !strings.Contains(strings.ToLower(msg), "prompt is too long") {
			msg = "prompt is too long: " + msg
		}
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	var body any
	switch f {
	case providers.Anthropic:
		body = map[string]any{"type": "error", "error": map[string]string{"type": typ, "message": msg}}
	case providers.Gemini:
		body = map[string]any{"error": map[string]any{"code": status, "message": msg, "status": geminiStatus(status)}}
	default:
		body = map[string]any{"error": map[string]any{"type": typ, "message": msg, "code": code}}
	}
	_ = json.NewEncoder(w).Encode(body)
}
