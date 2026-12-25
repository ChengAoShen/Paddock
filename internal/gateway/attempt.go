package gateway

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"paddock/internal/claudebridge"
	"paddock/internal/pool"
	"paddock/internal/providers"
	"paddock/internal/translate"
)

// One attempt: the upstream body built, sent to one account, and its
// stream relayed or translated for the agent.

func pickFormat(fs []providers.Format, want providers.Format) providers.Format {
	for _, f := range fs {
		if f == want {
			return f
		}
	}
	return fs[0]
}

// upstreamBody builds the body for the upstream format: the agent's own body
// when formats match (with the model swapped), else a translation of the hub.
func (g *Gateway) upstreamBody(in *inbound, t Target, f providers.Format) ([]byte, error) {
	if f == providers.Gemini {
		// a Gemini agent's own request goes as it came (its thought
		// signatures and all); others are translated
		if in.format == providers.Gemini {
			return in.raw, nil
		}
		hub := in.hub
		hub.Model = t.Model
		hub.System = hub.System.WithoutBillingLine()
		return json.Marshal(translate.MessagesToGemini(hub))
	}
	if asSent(in, t, f) {
		raw := in.raw
		if nativeCompact(in, t, f) {
			raw = in.nativeCompact
		}
		var m map[string]any
		if err := json.Unmarshal(raw, &m); err != nil {
			return nil, err
		}
		if f == providers.Anthropic && isClaude(t.Model) && t.Provider.Kind() != "claude" && bytes.Contains(in.raw, []byte(`"thinking"`)) {
			// (the Claude subscription's bridge renders the conversation
			// itself, its own thinking unsigned: it gets it as it came)
			withoutForeignThinkingRaw(m)
		}
		if f == providers.Anthropic && !isClaude(t.Model) && t.Provider.Kind() != "claude" {
			// Claude Code's billing line is Anthropic's: its cch changes
			// every turn, breaking another vendor's prompt cache
			// (magpie's billing_line.go)
			if sys, ok := m["system"]; ok {
				if sys = translate.WithoutBillingLineRaw(sys); sys == nil {
					delete(m, "system")
				} else {
					m["system"] = sys
				}
			}
		}
		m["model"] = t.Model
		m["stream"] = true
		if f == providers.Chat {
			m["stream_options"] = map[string]any{"include_usage": true}
			if _, has := m["prompt_cache_key"]; !has {
				if k := g.chatCacheKey(in, t); k != "" {
					m["prompt_cache_key"] = k
				}
			}
		}
		return json.Marshal(m)
	}
	hub := in.hub
	hub.Model = t.Model
	switch f {
	case providers.Anthropic:
		hub.Stream = true
		if t.Provider.Kind() != "claude" {
			// (the Claude subscription's bridge renders the
			// conversation itself)
			hub.MarkCache(g.addedMark(in, t))
		}
		if isClaude(t.Model) && t.Provider.Kind() != "claude" {
			withoutForeignThinking(&hub)
		}
		if t := hub.Thinking; t != nil && t.Type != "disabled" {
			// Anthropic takes no temperature but 1, and no top_k, while
			// thinking (a Chat or Gemini agent's sampling, kept, was a 400)
			hub.Temperature, hub.TopK, hub.TopP = nil, nil, nil
		}
		if t := hub.Thinking; t != nil && t.Type == "enabled" && t.BudgetTokens >= hub.MaxTokens {
			// Anthropic takes a budget only below max_tokens: a Chat
			// agent's medium effort was 8192 under the default 8192, a
			// Gemini CLI's 8192 the same, each a 400. The budget fits
			// under the cap leaving 1024 to answer in; a cap of 2048 or
			// less leaves no room to think (magpie's anthropic.go)
			th := *t
			if hub.MaxTokens <= 2048 {
				hub.Thinking = nil
			} else {
				th.BudgetTokens = hub.MaxTokens - 1024
				hub.Thinking = &th
			}
		}
		return json.Marshal(hub)
	case providers.Chat:
		hub.System = hub.System.WithoutBillingLine()
		c := translate.MessagesToChat(hub)
		c.PromptCacheKey = g.chatCacheKey(in, t)
		return json.Marshal(c)
	default:
		hub.System = hub.System.WithoutBillingLine()
		rr := translate.MessagesToResponses(hub)
		if in.session != "" {
			rr.PromptCacheKey = in.session
		}
		return json.Marshal(rr)
	}
}

// asSent says the agent's own body goes upstream (the model swapped), not
// a translation of the hub: the formats match, and it is no Codex request
// with a tool search for another Responses API than the ChatGPT backend's.
// Few others know a tool_search tool or its items; translated, the search
// goes as a function and its calls come back to Codex as it runs them
// (translate/toolsearch.go, magpie's searchAsFunction).
func asSent(in *inbound, t Target, f providers.Format) bool {
	if f != in.format {
		return false
	}
	return f != providers.Responses || t.Provider.Kind() == "codex" || !bytes.Contains(in.raw, []byte(`"tool_search`))
}

// attempt sends one request to one account. done means a response reached
// the agent (success or an error after content began); otherwise aerr says
// why the next account should be tried.
func (g *Gateway) attempt(w http.ResponseWriter, r *http.Request, in *inbound, t Target, a *providers.Account,
	f providers.Format, body []byte) (done bool, aerr *attemptErr) {
	notes := &providers.Notes{}
	ctx := claudebridge.WithCaller(providers.WithNotes(r.Context(), notes), g.caller(in, t))
	preq := providers.Request{Model: t.Model, Format: f, Body: body, Inbound: r, Session: in.session,
		UserTurn: userTurn(in.hub), Images: hasImages(in.hub), Long: in.long, Speed: in.speed, Effort: in.effort}

	var resp *http.Response
	unsealed, reasked, unhoured, unkeyed := false, false, false, false
	for try := 0; try < 2; try++ {
		req, err := t.Provider.Build(ctx, a, preq)
		if err != nil && ctx.Err() != nil {
			return false, canceled()
		}
		if err != nil && linkBroke(err) {
			// the sign-in's host not reached (a token refresh with the
			// network down): the way failed, not the sign-in (magpie's
			// unreached)
			g.log.Warn("build failed: host not reached", "target", t, "account", a.Label, "err", err)
			return false, &attemptErr{status: 502, msg: err.Error(), unreached: true}
		}
		if err != nil {
			a.State.Fail(pool.FailAuth, time.Time{})
			g.log.Warn("build failed", "target", t, "account", a.Label, "err", err)
			return false, &attemptErr{status: 502, msg: err.Error(), kind: pool.FailAuth}
		}
		resp, err = providers.ClientOf(t.Provider).Do(req)
		if err != nil {
			if ctx.Err() != nil {
				return false, canceled()
			}
			if linkBroke(err) && !reasked {
				// no reply at all (EOF, reset, a TLS or dial failure): it
				// says nothing of the account. Asked again once after a
				// moment, on a new connection; nobody rests (magpie's
				// unreached, b8f82315)
				reasked = true
				g.log.Info("upstream not reached, asking again", "target", t, "account", a.Label, "err", err)
				select {
				case <-ctx.Done():
					return false, canceled()
				case <-time.After(unreachedPause):
				}
				try--
				continue
			}
			if linkBroke(err) {
				g.log.Warn("upstream not reached", "target", t, "account", a.Label, "err", err)
				return false, &attemptErr{status: 502, msg: err.Error(), unreached: true}
			}
			a.State.Fail(pool.FailServer, time.Time{})
			g.log.Warn("upstream unreachable", "target", t, "account", a.Label, "err", err)
			return false, &attemptErr{status: 502, msg: err.Error(), kind: pool.FailServer}
		}
		if resp.StatusCode == http.StatusUnauthorized && try == 0 {
			resp.Body.Close()
			if a.Auth.Refresh(ctx) == nil {
				continue
			}
			a.State.Fail(pool.FailAuth, time.Time{})
			return false, &attemptErr{status: 401, msg: "sign-in for " + a.Label + " was refused", kind: pool.FailAuth}
		}
		if resp.StatusCode == http.StatusBadRequest && f == providers.Responses && !unsealed {
			// another account's sealed reasoning refused: asked again
			// without it, once (seals.go)
			eb, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
			resp.Body.Close()
			if b, ok := withoutSeals(preq.Body); ok && foreignReasoning.Match(eb) {
				g.log.Info("asking again without another account's reasoning", "target", t, "account", a.Label)
				preq.Body, unsealed = b, true
				try--
				continue
			}
			resp.Body = io.NopCloser(bytes.NewReader(eb))
		}
		if (resp.StatusCode == http.StatusBadRequest || resp.StatusCode == http.StatusUnprocessableEntity) && f == providers.Chat && in.cacheKey == "" && !unkeyed && g.addsCacheKey(t) {
			// the prompt_cache_key added turned away: asked again
			// without it, and the provider remembered (magpie's
			// ownCacheKey)
			eb, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
			resp.Body.Close()
			if bytes.Contains(eb, []byte(cacheKeyField)) {
				if b, ok := withoutField(preq.Body, cacheKeyField); ok {
					g.keyRefused.Store(t.Provider.ID(), true)
					g.log.Info("asking again without a prompt cache key", "target", t, "account", a.Label)
					preq.Body, unkeyed = b, true
					try--
					continue
				}
			}
			resp.Body = io.NopCloser(bytes.NewReader(eb))
		}
		if resp.StatusCode == http.StatusBadRequest && f == providers.Anthropic && in.format != f && !unhoured &&
			bytes.Contains(preq.Body, translate.CacheMark1h) {
			// the hour-long cache marks added turned away (a relay that
			// knows no ttl): asked again with five-minute ones, and the
			// provider remembered (magpie's hourMarksRefused)
			eb, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
			resp.Body.Close()
			if hourMarksRefusal(eb) {
				g.hourRefused.Store(t.Provider.ID(), true)
				g.log.Info("asking again without hour-long cache marks", "target", t, "account", a.Label)
				preq.Body, unhoured = bytes.ReplaceAll(preq.Body, translate.CacheMark1h, translate.CacheMark5m), true
				try--
				continue
			}
			resp.Body = io.NopCloser(bytes.NewReader(eb))
		}
		break
	}
	defer resp.Body.Close()
	t.Provider.Observe(a, resp)

	if resp.StatusCode != http.StatusOK {
		eb, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		msg := fmt.Sprintf("%s (%s): %s", t, a.Label, strings.TrimSpace(string(eb)))
		if ctx.Err() != nil {
			return false, canceled() // what failed is the agent's going away
		}
		if resp.StatusCode == http.StatusServiceUnavailable && claudebridge.IsBusy(eb) {
			return false, &attemptErr{status: resp.StatusCode, msg: msg, busy: true}
		}
		if resp.StatusCode == http.StatusBadRequest && resp.Header.Get(claudebridge.QuestionHeader) != "" && claudebridge.IsQuestion(eb) {
			g.log.Info("Claude Code asks the person a question", "target", t, "account", a.Label, "question", resp.Header.Get(claudebridge.QuestionHeader))
			return false, &attemptErr{status: resp.StatusCode, msg: questionMessage(eb), question: true}
		}
		if ma, ok := t.Provider.(providers.ModelAccess); ok && resp.StatusCode == http.StatusNotFound && claudebridge.LacksModel(string(eb)) {
			g.log.Info("account may not use the model", "target", t, "account", a.Label)
			ma.Lacks(a, t.Model)
			return false, &attemptErr{status: resp.StatusCode, msg: msg, lacksModel: true}
		}
		kind, reset := pool.Classify(resp.StatusCode, resp.Header, eb)
		if kind == pool.FailClient {
			g.log.Info("upstream refused request", "target", t, "status", resp.StatusCode, "body", truncate(eb, 300))
			return false, &attemptErr{status: resp.StatusCode, msg: msg, kind: kind}
		}
		if in.keptAgain && resp.StatusCode != http.StatusTooManyRequests && kind != pool.FailQuota && kind != pool.FailAuth &&
			(resp.StatusCode >= 500 || pool.Overloaded(resp.StatusCode, eb)) {
			// the slot the conversation is kept on for its prompt cache
			// failed in a way that may pass in a moment (overloaded, a
			// 5xx): asked again once after min(Retry-After, 2s) before it
			// rests and the next one is sent the whole prompt uncached
			// (magpie's keptAgain, affinity.go)
			in.keptAgain = false
			wait := keptPause(resp.Header)
			g.log.Info("asking the kept account again", "target", t, "account", a.Label, "status", resp.StatusCode, "after", wait)
			select {
			case <-ctx.Done():
				return false, canceled()
			case <-time.After(wait):
			}
			return g.attempt(w, r, in, t, a, f, body)
		}
		if pool.Overloaded(resp.StatusCode, eb) {
			// the vendor too busy for anyone: the model rests on this
			// account, on a ladder of its own, the account not (magpie's
			// restOverload)
			kind = pool.FailServer
		}
		if kind == pool.FailQuota && a.State.SpentOnly(t.Model) {
			// only this model's family's window is spent ("Week · Opus"):
			// the window itself keeps this model off the account, which
			// still serves the others
			g.log.Warn("model window spent", "target", t, "account", a.Label)
			return false, &attemptErr{status: resp.StatusCode, msg: msg, retry: reset, kind: kind}
		}
		d := a.State.Refuse(kind, g.refusal(t, reset, resp.StatusCode, resp.Header, eb))
		g.log.Warn("account resting", "target", t, "account", a.Label, "why", kind, "for", d.Round(time.Second))
		return false, &attemptErr{status: resp.StatusCode, msg: msg, retry: reset, kind: kind}
	}

	var usage translate.Usage
	var err error
	committed := false
	if in.stream && (!in.compact || nativeCompact(in, t, f)) && asSent(in, t, f) && in.masker == nil && f != providers.Gemini {
		committed, usage, err = relay(w, resp.Body, string(f))
	} else {
		committed, usage, err = g.translateStream(w, resp.Body, in, t, f)
	}
	if err != nil && !committed && ctx.Err() != nil {
		// the agent went away; what the upstream said it used before
		// then is still charged (magpie books a cancelled reply's usage)
		if usage != (translate.Usage{}) {
			if body, ok := resp.Body.(interface {
				BillingUsage(translate.Usage) translate.Usage
			}); ok {
				usage = body.BillingUsage(usage)
			}
			g.book(r, in, t, a, f, preq.Body, usage)
		}
		return false, canceled()
	}
	if err != nil && !committed && pool.TooLong(err.Error()) {
		// the conversation is past the model's window (the ChatGPT
		// backend's response.failed context_length_exceeded): read as a
		// rate limit, every account rested in turn and the agent never
		// compacted (magpie's streamStatus, #1944)
		g.log.Info("upstream refused request", "target", t, "why", "context window", "err", err)
		return false, &attemptErr{status: http.StatusBadRequest, msg: err.Error(), kind: pool.FailClient}
	}
	if err != nil && !committed {
		// what the error says, as its status before streaming would have
		// (magpie's streamStatus): a request the vendor turned away goes
		// back to the agent and rests nobody
		status := pool.StreamStatus(err.Error())
		kind, reset := pool.Classify(status, nil, []byte(err.Error()))
		if kind == pool.FailClient && usage == (translate.Usage{}) {
			g.log.Info("upstream refused request in its stream", "target", t, "err", err)
			return false, &attemptErr{status: http.StatusBadRequest, msg: err.Error(), kind: pool.FailClient}
		}
		if kind == pool.FailClient {
			kind = pool.FailServer
		}
		a.State.Refuse(kind, g.refusal(t, reset, status, nil, []byte(err.Error())))
		g.log.Warn("stream failed before content", "target", t, "account", a.Label, "err", err)
		if usage.InputTokens == 0 && usage.CacheReadInputTokens == 0 && usage.CacheCreationInputTokens == 0 && usage.OutputTokens == 0 {
			return false, &attemptErr{status: 502, msg: err.Error(), kind: kind}
		}
		// The upstream reported work even though its preamble was buffered.
		// Return the error and account for the usage without replaying the prompt.
		w.Header().Set("X-Should-Retry", "false")
		writeError(w, in.format, http.StatusBadGateway, "api_error", err.Error())
	} else if err == nil {
		a.State.SucceedFor(t.Model)
	}
	if body, ok := resp.Body.(interface {
		BillingUsage(translate.Usage) translate.Usage
	}); ok {
		usage = body.BillingUsage(usage)
	}
	in.notes = notes.List()
	usage = g.book(r, in, t, a, f, preq.Body, usage)
	if in.stick != "" && !in.background && err == nil {
		g.sticky.set(in.stick, t, a, in.tier, in.via)
	}
	if err != nil && !committed {
		return true, &attemptErr{status: http.StatusBadGateway, msg: err.Error()}
	}
	g.log.Debug("served", "target", t, "account", a.Label, "in", usage.InputTokens, "cached", usage.CacheReadInputTokens, "out", usage.OutputTokens)
	return true, nil
}

// book charges what an answer from a on t used, its cache counted once
// (cacheOnce), and records it: the request's usage and cost, the ledger
// row, a peer's share. It returns the usage as booked.
func (g *Gateway) book(r *http.Request, in *inbound, t Target, a *providers.Account, f providers.Format, body []byte, usage translate.Usage) translate.Usage {
	usage = g.cacheOnce(t, f, len(body), usage)
	in.used = usage
	in.cost = g.charge(t, a, usage)
	g.ledger.add(ledgerRow{at: pool.Now(), session: in.logSession(), provider: t.Provider.ID(), account: a.ID, label: a.Label,
		tokensIn: int64(usage.InputTokens + usage.CacheReadInputTokens + usage.CacheCreationInputTokens), tokensOut: int64(usage.OutputTokens),
		cacheRead: int64(usage.CacheReadInputTokens), cacheWrite: int64(usage.CacheCreationInputTokens), cost: in.cost})
	if peer := peerOf(r.Context()); peer != "" {
		g.lendStore().Used(peer, int64(usage.InputTokens+usage.CacheReadInputTokens+usage.CacheCreationInputTokens), int64(usage.OutputTokens))
	}
	return usage
}

// relay copies an upstream stream in the agent's own format, holding the
// first events until content begins so an early failure can still move on.
func relay(w http.ResponseWriter, body io.Reader, format string) (committed bool, usage translate.Usage, err error) {
	rd := translate.NewSSEReader(body)
	var sse *translate.SSEWriter
	var held []translate.SSEEvent
	var counted translate.StreamUsage
	defer func() { usage = counted.Usage }()
	ended := false // the stream's last word came (streamEnded)
	write := func(ev translate.SSEEvent) error {
		if sse == nil {
			sse = translate.NewSSEWriter(w)
			w.WriteHeader(http.StatusOK)
		}
		return sse.Write(ev.Event, ev.Data)
	}
	for {
		ev, rerr := rd.Next()
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			if committed && !ended {
				// cut mid-reply: the agent is told, not left with half a
				// reply that reads as whole (magpie 5b63dfd1)
				ev, data := cutEvent(format, rerr.Error())
				_ = sse.Write(ev, data)
				if format == string(providers.Chat) {
					// a severed Chat stream ends on [DONE] too, so a
					// client reading to it stops (magpie #3197)
					_ = sse.Write("", []byte("[DONE]"))
				}
			}
			return committed, usage, rerr
		}
		if streamEnded(format, ev.Event, ev.Data) {
			ended = true
		}
		counted.Add(format, ev.Data)
		if !committed {
			if msg, isErr := translate.IsStreamError(format, ev.Event, ev.Data); isErr {
				if format == string(providers.Responses) && pool.TooLong(msg) {
					// Codex compacts on response.failed
					// context_length_exceeded in its stream alone; told
					// by status it ends the turn with nothing compacted
					// (magpie's compactsInStream, 2cca1117)
					for _, h := range append(held, ev) {
						if err := write(h); err != nil {
							break
						}
					}
					return true, usage, nil
				}
				return false, usage, fmt.Errorf("%s", msg)
			}
			if translate.IsPreamble(format, ev.Event, ev.Data) {
				held = append(held, ev)
				continue
			}
			committed = true
			for _, h := range held {
				if err := write(h); err != nil {
					return true, usage, nil
				}
			}
			held = nil
		}
		if err := write(ev); err != nil {
			return true, usage, nil // the agent went away
		}
	}
	if !committed {
		if len(held) == 0 {
			return false, usage, fmt.Errorf("upstream closed the stream without a reply")
		}
		for _, h := range held {
			_ = write(h)
		}
	}
	if !ended && format != string(providers.Chat) {
		// closed before its last word (message_stop, response.completed):
		// a cut, not a whole reply (a Chat stream may end without [DONE])
		msg := "upstream closed the stream before the reply ended"
		ev, data := cutEvent(format, msg)
		_ = sse.Write(ev, data)
		return true, usage, fmt.Errorf("%s", msg)
	}
	return true, usage, nil
}

// streamEnded says a relayed event is its stream's last word: Anthropic's
// message_stop or error, a Responses stream's response.completed,
// incomplete or failed, a Chat stream's [DONE] or error.
func streamEnded(format, event string, data []byte) bool {
	var t struct {
		Type string `json:"type"`
	}
	_ = json.Unmarshal(data, &t)
	typ := t.Type
	if typ == "" {
		typ = event
	}
	switch format {
	case string(providers.Anthropic):
		return typ == "message_stop" || typ == "error"
	case string(providers.Responses):
		return typ == "response.completed" || typ == "response.incomplete" || typ == "response.done" || typ == "response.failed" || typ == "error"
	case string(providers.Chat):
		return bytes.Equal(bytes.TrimSpace(data), []byte("[DONE]")) || bytes.HasPrefix(bytes.TrimSpace(data), []byte(`{"error"`))
	}
	return true
}

// cutEvent is the error event a relayed stream cut mid-reply ends with,
// in the agent's format.
func cutEvent(format, msg string) (string, []byte) {
	switch format {
	case string(providers.Responses):
		b, _ := json.Marshal(map[string]any{"type": "response.failed", "response": map[string]any{"status": "failed",
			"error": map[string]string{"code": "server_error", "message": msg}}})
		return "response.failed", b
	case string(providers.Chat):
		b, _ := json.Marshal(map[string]any{"error": map[string]string{"type": "api_error", "message": msg}})
		return "", b
	}
	b, _ := json.Marshal(map[string]any{"type": "error", "error": map[string]string{"type": "api_error", "message": msg}})
	return "error", b
}

// keptPauseMax and keptPauseDefault bound the wait before the kept slot
// is asked again: its Retry-After, at most keptPauseMax; without one,
// keptPauseDefault.
var keptPauseMax, keptPauseDefault = 2 * time.Second, time.Second

func keptPause(h http.Header) time.Duration {
	wait := keptPauseDefault
	if n, err := strconv.Atoi(strings.TrimSpace(h.Get("Retry-After"))); err == nil && n >= 0 {
		wait = time.Duration(n) * time.Second
	}
	return min(wait, keptPauseMax)
}

// unreachedPause is how long a request that got no reply waits before it
// is asked again (magpie's lastRetries pause).
var unreachedPause = time.Second

// linkBroke says err is a request that got no reply because the
// connection failed: broke off (EOF, reset) or was never made (refused,
// no route, a name not resolved, a TLS handshake). A reply slow to come
// (a header wait) is not one: the vendor was reached (magpie's linkBroke).
func linkBroke(err error) bool {
	return err != nil && linkBrokeWords.MatchString(err.Error())
}

var linkBrokeWords = regexp.MustCompile(`(?i)\bEOF\b|unexpected EOF|dial (tcp|udp)|i/o timeout|TLS handshake timeout|\btls: |connection (was )?(reset|refused|aborted|closed)|forcibly closed|broken pipe|no such host|network is unreachable|no route to host|server closed idle connection|http2: (client connection lost|client connection force closed|server sent GOAWAY)`)

// refusal is what Refuse is told of an account's refusal: the model it
// was for, whether the vendor was too busy for anyone, and whether the
// account is an API key (out of credit it climbs magpie's credit ladder).
func (g *Gateway) refusal(t Target, reset time.Time, status int, h http.Header, body []byte) pool.Refusal {
	return pool.Refusal{Reset: reset, Model: t.Model, Overloaded: pool.Overloaded(status, body),
		Key: g.billingOf(t.Provider).Kind != pool.BillingPlan, Soon: pool.CreditSoon(h, body)}
}

func mergeUsage(dst *translate.Usage, src translate.Usage) {
	if src.InputTokens > 0 {
		dst.InputTokens = src.InputTokens
	}
	if src.OutputTokens > 0 {
		dst.OutputTokens = src.OutputTokens
	}
	if src.CacheReadInputTokens > 0 {
		dst.CacheReadInputTokens = src.CacheReadInputTokens
	}
	if src.CacheCreationInputTokens > 0 {
		dst.CacheCreationInputTokens = src.CacheCreationInputTokens
	}
	if src.CacheCreation != nil {
		dst.CacheCreation = src.CacheCreation
	}
}

// translateStream decodes the upstream into hub events and re-encodes them
// for the agent, or collects them when the agent asked for one response.
func (g *Gateway) translateStream(w http.ResponseWriter, body io.Reader, in *inbound, t Target, f providers.Format) (bool, translate.Usage, error) {
	acc := &translate.Accumulator{}
	var client translate.Sink = acc
	stream := in.stream && !in.compact
	if stream {
		sse := translate.NewSSEWriter(w)
		switch in.format {
		case providers.Anthropic:
			client = translate.AnthropicSink{W: sse}
		case providers.Chat:
			client = &translate.ChatSink{W: sse, Model: in.model}
		case providers.Responses:
			client = &translate.ResponsesSink{W: sse, Model: in.model, Names: in.hub.Namespaced}
		case providers.Gemini:
			client = &translate.GeminiSink{W: sse, Model: in.model}
		}
	}
	hold := &holdSink{next: client, acc: acc, w: w, stream: stream}
	var sink translate.Sink = hold
	if in.masker != nil {
		sink = &restoreSink{next: hold, st: in.masker.NewStream(), kinds: map[int]string{}}
	}

	var err error
	switch f {
	case providers.Anthropic:
		err = translate.DecodeAnthropicStream(body, sink)
	case providers.Chat:
		err = translate.DecodeChatStream(body, in.model, translate.NewEmitter(sink))
	case providers.Responses:
		err = translate.DecodeResponsesStream(body, in.model, translate.NewEmitter(sink))
	case providers.Gemini:
		err = translate.DecodeGeminiStream(body, in.model, translate.NewEmitter(sink))
	}
	if in.compact {
		if err != nil {
			return false, acc.Resp.Usage, err
		}
		return writeCompaction(w, in, acc.Resp)
	}
	if err != nil {
		if !hold.committed {
			if !in.stream {
				for _, event := range hold.held {
					_ = acc.Event(event)
				}
			}
			return false, acc.Resp.Usage, err
		}
		if in.stream {
			_ = client.Event(translate.StreamEvent{Type: "error", Error: &translate.ErrorBody{Type: "api_error", Message: err.Error()}})
		} else {
			// nothing was written yet (one answer is written whole): the
			// agent got an empty 200
			writeError(w, in.format, http.StatusBadGateway, "api_error", err.Error())
		}
		return true, acc.Resp.Usage, nil
	}
	if err := hold.flush(); err != nil {
		return true, acc.Resp.Usage, nil
	}
	if !in.stream {
		resp := acc.Resp
		resp.Model = in.model
		w.Header().Set("Content-Type", "application/json")
		var out any = resp
		switch in.format {
		case providers.Chat:
			out = translate.MessagesRespToChat(resp)
		case providers.Responses:
			out = translate.MessagesRespToResponses(resp, in.hub.Namespaced)
		case providers.Gemini:
			out = translate.MessagesRespToGemini(resp)
			if in.geminiArray {
				out = []any{out}
			}
		}
		_ = json.NewEncoder(w).Encode(out)
	}
	return true, acc.Resp.Usage, nil
}

// holdSink buffers events until the first content delta, so a stream that
// fails before saying anything can be retried on another account. It also
// feeds every event to the accumulator for usage counting.
type holdSink struct {
	next      translate.Sink
	acc       *translate.Accumulator
	w         http.ResponseWriter
	stream    bool
	held      []translate.StreamEvent
	committed bool
}

func (h *holdSink) Event(e translate.StreamEvent) error {
	if h.next != translate.Sink(h.acc) {
		_ = h.acc.Event(e)
	}
	if !h.committed && e.Type != "content_block_delta" && e.Type != "message_stop" {
		h.held = append(h.held, e)
		return nil
	}
	if err := h.flush(); err != nil {
		return err
	}
	return h.next.Event(e)
}

func (h *holdSink) flush() error {
	if !h.committed {
		h.committed = true
		if h.stream {
			h.w.WriteHeader(http.StatusOK)
		}
	}
	for _, e := range h.held {
		if err := h.next.Event(e); err != nil {
			return err
		}
	}
	h.held = nil
	return nil
}
