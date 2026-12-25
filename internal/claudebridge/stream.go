package claudebridge

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"paddock/internal/claudetui"
	"strconv"
	"strings"
	"sync"
	"time"

	"paddock/internal/translate"
)

// A run's message relayed as the reply, and the bridge's error replies.

// endedSays bounds the wait for an ended run's last words.
const endedSays = 2 * time.Second

// stream relays the run's next message as the reply; nil when the run, an
// interactive one, stalled before it began (stalled) or didn't take an
// image pasted into it: the caller runs the turn again as -p (r.retry says
// why).
func (b *Bridge) stream(ctx context.Context, r *run, t Turn) *Reply {
	r.mu.Lock()
	if t.OnLimits != nil {
		r.onLimits = t.OnLimits
	}
	r.onNotice = t.OnNotice // this turn's: an earlier turn's request is over
	if c := callerOf(ctx); c.Session != "" {
		r.session = c.Session
	}
	r.hist = histKey(t.Req.Messages)
	r.mu.Unlock()
	var rejected time.Time
	var first event
	var early []event // what Claude Code's own calls found, told before this reply began
	var check <-chan time.Time
	if r.tui {
		tk := time.NewTicker(time.Second)
		defer tk.Stop()
		check = tk.C
	}
	for {
		select {
		case <-check:
			if r.stalled() {
				r.retry = whyStalled
				return nil
			}
			continue
		case ev, ok := <-r.events:
			if !ok {
				// Its output is over; what it said of why comes by another
				// pipe, whole only once the process is waited for. Read too
				// early, a session not found (unresumed) was given to the
				// person as an error rather than told anew.
				select {
				case <-r.dead:
				case <-time.After(endedSays):
				}
				msg := "Claude Code ended without a reply"
				if s := strings.TrimSpace(r.stderr.String()); s != "" {
					msg += ": " + s
				}
				return errorReply(statusOf(msg, 502), msg, rejected)
			}
			switch ev.kind {
			case "rejected":
				rejected = ev.reset
				continue
			case "own":
				early = append(early, ev)
				continue
			case "result":
				if ev.err && r.tui && strings.HasPrefix(ev.text, claudetui.ImageNotTaken) {
					r.kill()
					r.retry = whyImages
					return nil
				}
				if p, ok := r.proc.(*tuiProc); ok && ev.err && strings.HasPrefix(ev.text, claudetui.QuestionShown) && p.asked.Load() != nil {
					// the person's to answer: the run ends with its process,
					// which is kept for the question (question.go)
					r.mu.Lock()
					r.state = stDead
					r.stopTimer()
					r.mu.Unlock()
					// off the room's list, as a startup question's run is
					// (start.go): an ended run there stops letGo from making
					// room for the hour the question may wait. Its place
					// comes free when the process ends (answered, dismissed
					// or let go after questionKeep).
					b.mu.Lock()
					delete(b.runs, r)
					delete(b.byToken, r.token)
					b.mu.Unlock()
					q := b.hold(r.dir, callerOf(ctx).Session, p.Driver, p.asked.Load().Text, func() {})
					return questionReply(q)
				}
				if ev.err && r.tui && strings.HasPrefix(ev.text, claudetui.MessageNotTaken) {
					r.kill()
					r.retry = whyUntaken
					return nil
				}
				if ev.err || !rejected.IsZero() {
					r.kill()
					st := statusOf(ev.text, 502)
					if !rejected.IsZero() {
						st = 429
					}
					return errorReply(st, "claude: "+ev.text, rejected)
				}
				r.kill()
				return errorReply(502, "Claude Code finished the turn without a message", time.Time{})
			}
			if ev.typ != "message_start" {
				continue
			}
			first = ev
		case <-ctx.Done():
			r.kill()
			return errorReply(499, "client went away", time.Time{})
		}
		break
	}
	pr, pw := io.Pipe()
	body := &replyBody{PipeReader: pr}
	go b.pump(ctx, r, first, early, forcedSearch(t.Req), pw, body)
	h := http.Header{}
	h.Set("Content-Type", "text/event-stream")
	return &Reply{Status: 200, Header: h, Body: body}
}

// replyBody carries input tokens from requests omitted from the wire.
type replyBody struct {
	*io.PipeReader
	mu         sync.Mutex
	extraInput translate.Usage
	lastUsage  *translate.Usage
}

func (b *replyBody) addInput(u translate.Usage) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.extraInput.InputTokens += u.InputTokens
	b.extraInput.CacheReadInputTokens += u.CacheReadInputTokens
	b.extraInput.CacheCreationInputTokens += u.CacheCreationInputTokens
}

func (b *replyBody) setUsage(m map[string]any) {
	u := tokenUsage(m)
	b.mu.Lock()
	b.lastUsage = &u
	b.mu.Unlock()
}

// BillingUsage returns the client reply's final usage plus earlier input
// counted on the upstream requests that the bridge folded into the reply.
func (b *replyBody) BillingUsage(fallback translate.Usage) translate.Usage {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.lastUsage != nil {
		fallback = *b.lastUsage
	}
	fallback.InputTokens += b.extraInput.InputTokens
	fallback.CacheReadInputTokens += b.extraInput.CacheReadInputTokens
	fallback.CacheCreationInputTokens += b.extraInput.CacheCreationInputTokens
	return fallback
}

// pump relays the run's message as the reply. A message that ends calling
// only Claude Code's own tools (its WebSearch, search.go) doesn't end the
// reply: its calls are left out, what they found is told as the server
// tool's blocks, and the message after goes on in the same reply, its
// blocks numbered on. Its last request supplies the context footprint.
func (b *Bridge) pump(ctx context.Context, r *run, first event, early []event, forced bool, pw *io.PipeWriter, body *replyBody) {
	stop := ""
	var said strings.Builder
	out := 0                          // the reply's next block index
	idx := map[int]int{}              // this message's block index -> the reply's
	own := map[int]*strings.Builder{} // this message's own calls, by index: their input
	ownIDs := map[int]string{}        // and their ids
	queries := map[string]string{}    // own call id -> its input
	told := map[string]bool{}         // own calls whose results were told
	client := false                   // this message calls one of the agent's tools
	inside := false                   // a message ended on own calls: the reply goes on
	searched, searches := false, 0    // own calls made, results told
	var contextTokens int
	var start map[string]any // this message's usage, as its message_start told it
	priorOutput := float64(0)
	var previousSearch map[string]any

	merged := false
	send := func(typ string, v any) error {
		_, err := fmt.Fprintf(pw, "event: %s\ndata: %s\n\n", typ, mustJSON(v))
		return err
	}
	write := func(ev event) error {
		raw := ev.raw
		if ev.typ == "content_block_start" {
			raw = r.rename(raw)
		}
		_, err := fmt.Fprintf(pw, "event: %s\ndata: %s\n\n", ev.typ, raw)
		return err
	}
	// whole tells a block of the reply's own: a server tool's call (its
	// input in one delta, as Anthropic streams it) or result
	whole := func(cb map[string]any) error {
		input, isUse := cb["input"]
		if isUse {
			c := map[string]any{}
			for k, v := range cb {
				c[k] = v
			}
			c["input"] = map[string]any{}
			cb = c
		}
		err := send("content_block_start", map[string]any{"type": "content_block_start", "index": out, "content_block": cb})
		if isUse && err == nil {
			err = send("content_block_delta", map[string]any{"type": "content_block_delta", "index": out,
				"delta": map[string]any{"type": "input_json_delta", "partial_json": string(mustJSON(input))}})
		}
		if err == nil {
			err = send("content_block_stop", map[string]any{"type": "content_block_stop", "index": out})
		}
		out++
		return err
	}
	tell := func(res ownResult) error {
		var in struct {
			Query string `json:"query"`
		}
		_ = json.Unmarshal([]byte(queries[res.id]), &in)
		use, result := searchBlocks(r.web, in.Query, res)
		searches++
		told[res.id] = true
		if err := whole(use); err != nil {
			return err
		}
		return whole(result)
	}
	// end ends a reply whose last message Claude Code never finished
	end := func() error {
		usage := summed(priorOutput, previousSearch, searches)
		body.setUsage(usage)
		if err := send("message_delta", map[string]any{"type": "message_delta",
			"delta": map[string]any{"stop_reason": translate.StopEndTurn, "stop_sequence": nil}, "usage": usage}); err != nil {
			return err
		}
		return send("message_stop", map[string]any{"type": "message_stop"})
	}
	delta := false // the open message's message_delta went out
	// endOpen ends the reply on the turn's end (ev) that came with its
	// message still open: as the message would have ended (its
	// message_delta, unless it went out, then its message_stop), or with
	// the turn's error. The run is then idle, as after any reply that ends.
	endOpen := func(ev event) {
		if ev.err {
			_ = send("error", map[string]any{"type": "error", "error": map[string]string{"type": "api_error", "message": "claude: " + ev.text}})
			pw.Close()
			r.kill()
			return
		}
		var err error
		if !delta {
			usage := summed(priorOutput, start, searches)
			body.setUsage(usage)
			err = send("message_delta", map[string]any{"type": "message_delta",
				"delta": map[string]any{"stop_reason": translate.StopEndTurn, "stop_sequence": nil}, "usage": usage})
		}
		if err == nil {
			err = send("message_stop", map[string]any{"type": "message_stop"})
		}
		if err != nil {
			r.kill()
			return
		}
		b.opt.Log.Warn("claude bridge: the turn ended with its reply's message still open; the reply was ended", "account", accountName(r.dir))
		r.mu.Lock()
		r.reply = replyWords(said.String())
		r.mu.Unlock()
		r.park(stIdle, b.opt.IdleKeep)
		endReply(pw)
	}
	if err := write(first); err != nil {
		r.kill()
		return
	}
	start = messageUsage(first.raw)
	for _, ev := range early {
		if err := tell(ev.own); err != nil {
			r.kill()
			return
		}
	}
	var backlog []event // events read ahead while waiting for an own call's result
	for {
		var ev event
		ok := true
		if len(backlog) > 0 {
			ev, backlog = backlog[0], backlog[1:]
		} else {
			select {
			case ev, ok = <-r.events:
			case <-ctx.Done():
				r.kill()
				pw.CloseWithError(ctx.Err())
				return
			}
		}
		if ok && ev.kind == "stream" && ev.typ == "message_start" && inside {
			// the interactive mode may tell the message after an own call
			// before that call's result (the tap is read ahead of the
			// transcript): the result goes first, as it came
			backlog = append([]event{ev}, backlog...)
			wait := time.NewTimer(3 * time.Second)
		ahead:
			for len(untold(queries, told)) > 0 {
				select {
				case e, more := <-r.events:
					if !more {
						break ahead
					}
					if e.kind == "own" {
						if err := tell(e.own); err != nil {
							wait.Stop()
							r.kill()
							return
						}
						continue
					}
					backlog = append(backlog, e)
				case <-wait.C:
					break ahead
				case <-ctx.Done():
					break ahead
				}
			}
			wait.Stop()
			ev, backlog = backlog[0], backlog[1:]
		}
		if !ok {
			msg := "Claude Code ended mid-reply"
			if s := strings.TrimSpace(r.stderr.String()); s != "" {
				msg += ": " + s
			}
			fmt.Fprintf(pw, "event: error\ndata: %s\n\n", mustJSON(map[string]any{"type": "error", "error": map[string]string{"type": "api_error", "message": msg}}))
			pw.Close()
			return
		}
		switch ev.kind {
		case "own":
			if err := tell(ev.own); err != nil {
				r.kill()
				return
			}
			continue
		case "result":
			if !inside {
				// Claude Code ended the turn with this message still open: its
				// stream lost its last events. Nothing more comes for it, and
				// skipping the turn's end left the reply open for ever, the
				// agent's turn "replying" long after its words were all in.
				endOpen(ev)
				return
			}
			// Claude Code ended the turn after its own call, before another
			// message: the reply ends here
			if ev.err {
				_ = send("error", map[string]any{"type": "error", "error": map[string]string{"type": "api_error", "message": "claude: " + ev.text}})
				pw.Close()
				r.kill()
				return
			}
			_ = end()
			r.mu.Lock()
			r.reply = replyWords(said.String())
			r.mu.Unlock()
			r.park(stIdle, b.opt.IdleKeep)
			endReply(pw)
			return
		case "stream":
		default:
			continue
		}
		var at struct {
			Index int `json:"index"`
		}
		_ = json.Unmarshal(ev.raw, &at)
		switch ev.typ {
		case "message_start":
			if inside {
				// the message after Claude Code's own call: the same reply
				inside, idx, own, ownIDs, client, delta = false, map[int]int{}, map[int]*strings.Builder{}, map[int]string{}, false, false
				body.addInput(tokenUsage(previousSearch))
				output, _ := previousSearch["output_tokens"].(float64)
				priorOutput += output
				start = messageUsage(ev.raw)
			}
			continue
		case "content_block_start":
			var s struct {
				Block struct {
					Type string `json:"type"`
					ID   string `json:"id"`
					Name string `json:"name"`
				} `json:"content_block"`
			}
			_ = json.Unmarshal(ev.raw, &s)
			if s.Block.Type == "tool_use" && s.Block.Name == ownSearch {
				own[at.Index], ownIDs[at.Index] = &strings.Builder{}, s.Block.ID
				searched = true
				continue
			}
			if s.Block.Type == "tool_use" {
				client = true
			}
			idx[at.Index] = out
			out++
		case "content_block_delta":
			if in := own[at.Index]; in != nil {
				var d struct {
					Delta translate.Delta `json:"delta"`
				}
				_ = json.Unmarshal(ev.raw, &d)
				in.WriteString(d.Delta.PartialJSON)
				continue
			}
			var d struct {
				Delta translate.Delta `json:"delta"`
			}
			if json.Unmarshal(ev.raw, &d) == nil && d.Delta.Type == "text_delta" {
				said.WriteString(d.Delta.Text)
			}
		case "content_block_stop":
			if in := own[at.Index]; in != nil {
				queries[ownIDs[at.Index]] = in.String()
				continue
			}
		case "message_delta":
			var d struct {
				Delta struct {
					StopReason string `json:"stop_reason"`
				} `json:"delta"`
				Usage map[string]any `json:"usage"`
			}
			_ = json.Unmarshal(ev.raw, &d)
			body.addInput(ev.extraInput)
			final := overlay(start, d.Usage)
			if d.Delta.StopReason == translate.StopToolUse && len(own) > 0 && !client {
				// Claude Code runs its own call and goes on: not the end
				previousSearch = final
				inside, merged = true, true
				continue
			}
			if d.Delta.StopReason != "" {
				stop = d.Delta.StopReason
			}
			delta = true
			if forced && !searched {
				// the agent asked a search and none could be made (the
				// account's Claude Code offered no WebSearch): say so, as
				// Anthropic does, rather than answer as if it had searched
				id := "srvtoolu_" + randomToken()[:24]
				if err := whole(map[string]any{"type": "server_tool_use", "id": id, "name": r.web, "input": map[string]any{"query": ""}}); err != nil {
					r.kill()
					return
				}
				if err := whole(searchError(id)); err != nil {
					r.kill()
					return
				}
				b.opt.Log.Warn("claude bridge: a web search was asked and the run made none", "account", accountName(r.dir))
			}
			if merged || searches > 0 {
				var m map[string]any
				_ = json.Unmarshal(ev.raw, &m)
				final = summed(priorOutput, final, searches)
				m["usage"] = final
				ev.raw = mustJSON(m)
			}
			body.setUsage(final)
			usage := tokenUsage(final)
			contextTokens = usage.InputTokens + usage.CacheReadInputTokens + usage.CacheCreationInputTokens + usage.OutputTokens
		case "message_stop":
			if inside {
				continue
			}
			if stop != translate.StopToolUse {
				// The client sees the reply end now, but the run is parked
				// idle only once Claude Code's result line is in: a next
				// turn sent at once waits for it (awaitFinishing).
				r.mu.Lock()
				r.finishing = true
				r.mu.Unlock()
			}
		}
		if n, ok := idx[at.Index]; ok && n != at.Index && strings.HasPrefix(ev.typ, "content_block_") {
			var m map[string]any
			if json.Unmarshal(ev.raw, &m) == nil {
				m["index"] = n
				ev.raw = mustJSON(m)
			}
		}
		if err := write(ev); err != nil {
			r.kill()
			return
		}
		if ev.typ != "message_stop" {
			continue
		}
		if stop == translate.StopToolUse {
			r.mu.Lock()
			r.contextTokens = contextTokens
			r.lastIDs = map[string]bool{}
			for _, u := range r.uses {
				r.lastIDs[u.id] = true
			}
			r.mu.Unlock()
			r.park(stWaiting, b.opt.WaitKeep)
			endReply(pw)
			return
		}
		// the turn is over: Claude Code's result line follows
		wait := time.NewTimer(10 * time.Second)
	drain:
		for {
			select {
			case ev, ok := <-r.events:
				if !ok || ev.kind == "result" {
					break drain
				}
			case <-wait.C:
				break drain
			}
		}
		wait.Stop()
		r.mu.Lock()
		r.reply = replyWords(said.String())
		r.mu.Unlock()
		r.park(stIdle, b.opt.IdleKeep)
		endReply(pw)
		return
	}
}

// endReply ends a reply the run is parked for. It comes after park, so
// whoever reads the reply's end finds the run waiting or idle (a client
// that looks at once saw it still busy). A variable for the test that
// widens the gap.
var endReply = func(pw *io.PipeWriter) { pw.Close() }

func mustJSON(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}

// LacksModel: Claude Code says its account may not use the model ("There's
// an issue with the selected model (…). It may not exist or you may not
// have access to it.").
func LacksModel(text string) bool {
	return strings.Contains(strings.ToLower(text), "issue with the selected model")
}

// statusOf reads an HTTP status from what Claude Code said of a failure.
func statusOf(text string, def int) int {
	t := strings.ToLower(text)
	switch {
	case strings.Contains(t, "prompt is too long"):
		return 400
	case strings.Contains(t, "rate limit") || strings.Contains(t, "usage limit") || strings.Contains(t, "limit reached") ||
		strings.Contains(t, "hit your") || strings.Contains(t, " 429"):
		return 429
	case strings.Contains(t, "/login") || strings.Contains(t, "not logged in") || strings.Contains(t, "invalid api key") ||
		strings.Contains(t, "oauth") || strings.Contains(t, " 401") || strings.Contains(t, "authentication") ||
		// "Failed to authenticate: this login reached its time limit and
		// cannot be renewed. Run `claude auth login` …" (2.1.35x)
		strings.Contains(t, "failed to authenticate") || strings.Contains(t, "auth login"):
		return 401
	case LacksModel(text):
		return 404
	case strings.Contains(t, "overloaded") || strings.Contains(t, " 529"):
		return 529
	case strings.Contains(t, "as many as may run"):
		return 503
	case strings.Contains(t, "not installed") || strings.Contains(t, "executable file not found"):
		return 503
	}
	return def
}

func errorReply(status int, msg string, reset time.Time) *Reply {
	h := http.Header{}
	h.Set("Content-Type", "application/json")
	if !reset.IsZero() && reset.After(time.Now()) {
		h.Set("anthropic-ratelimit-unified-status", "rejected")
		h.Set("anthropic-ratelimit-unified-reset", strconv.FormatInt(reset.Unix(), 10))
		h.Set("Retry-After", strconv.Itoa(int(time.Until(reset).Seconds())+1))
	}
	typ := "api_error"
	switch status {
	case 400:
		typ = "invalid_request_error"
	case 401:
		typ = "authentication_error"
	case 404:
		typ = "not_found_error"
	case 429:
		typ = "rate_limit_error"
	case 529:
		typ = "overloaded_error"
	}
	body := mustJSON(map[string]any{"type": "error", "error": map[string]string{"type": typ, "message": msg}})
	return &Reply{Status: status, Header: h, Body: io.NopCloser(bytes.NewReader(body))}
}
