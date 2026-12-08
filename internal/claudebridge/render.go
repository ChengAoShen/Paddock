package claudebridge

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"

	"paddock/internal/translate"
)

// What a run is told: the caller's instructions as its system prompt, and
// its messages as Claude Code's user messages. Ported from magpie's
// renderClaudePrompt / renderParts / leanSystem (MIT), much reduced.

// identities are the lines Claude Code puts before any system prompt it
// sends; the run adds its own, so a caller that is Claude Code itself
// would otherwise send it twice (magpie's sendsClaudeCodePrompt).
var identities = []string{
	"You are Claude Code, Anthropic's official CLI for Claude, running within the Claude Agent SDK.",
	"You are Claude Code, Anthropic's official CLI for Claude.",
	"You are a Claude agent, built on Anthropic's Claude Agent SDK.",
}

// systemText is the caller's instructions, without Claude Code's billing
// line and identity line, with its tool choice in words (Claude Code takes
// no flag for it).
func systemText(m translate.MsgRequest) string {
	var parts []string
	for _, b := range m.System {
		t := b.Text
		if strings.HasPrefix(t, "x-anthropic-billing-header:") {
			continue
		}
		for _, id := range identities {
			if rest, ok := strings.CutPrefix(t, id); ok {
				t = strings.TrimLeft(rest, "\n")
				break
			}
		}
		if strings.TrimSpace(t) != "" {
			parts = append(parts, t)
		}
	}
	s := strings.Join(parts, "\n\n")
	if tc := m.ToolChoice; tc != nil && len(m.Tools) > 0 {
		switch tc.Type {
		case "any":
			s += "\n\nIn this turn, answer by calling one of your tools."
		case "tool":
			s += fmt.Sprintf("\n\nIn this turn, answer by calling the tool %s.", bridgeName(tc.Name))
		case "none":
			s += "\n\nIn this turn, answer in words; call no tool."
		}
	}
	return s
}

const (
	historyOpen = "<conversation_history>\nThe conversation so far, each turn of it answered already. " +
		"Images and files in it were sent with those earlier messages: none of them is new, and none needs answering again.\n\n"
	historyClose  = "</conversation_history>\n\n<current_turn>\nThe turn to answer now:\n\n"
	pastCallsNote = "(The \"[tool call …]\" and \"[tool result …]\" lines above record calls made earlier. " +
		"Writing such a line calls nothing: call a tool only with the tool itself.)"
)

// firstPrompt is the first message of a new run. A conversation with no
// reply yet goes as it is; one with replies is told as its history and the
// turn to answer, from the user message after the last reply that calls no
// tool (magpie's nextTurn split).
func firstPrompt(m translate.MsgRequest) []map[string]any {
	msgs := m.Messages
	hasReply := false
	for _, msg := range msgs {
		if msg.Role == "assistant" {
			hasReply = true
		}
	}
	if !hasReply {
		return userBlocks(msgs)
	}
	split := 0
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Role == "assistant" && !callsTool(msgs[i]) {
			split = i + 1
			break
		}
	}
	var out []map[string]any
	var text strings.Builder
	calls := false
	for i, msg := range msgs {
		if i == 0 && split > 0 {
			text.WriteString(historyOpen)
		}
		if i == split && split > 0 {
			text.WriteString(historyClose)
		}
		label := "Human: "
		if msg.Role == "assistant" {
			label = "Assistant: "
		}
		text.WriteString(label)
		out = renderBlocks(out, &text, msg.Content)
		text.WriteString("\n\n")
		calls = calls || callsTool(msg)
	}
	if calls {
		text.WriteString(pastCallsNote + "\n\n")
	}
	if split > 0 {
		text.WriteString("</current_turn>")
	}
	return closeText(out, &text)
}

func callsTool(m translate.Message) bool {
	for _, b := range m.Content {
		if b.Type == "tool_use" {
			return true
		}
	}
	return false
}

// userBlocks is messages with no reply among them as one user message:
// text and images as they are, any tool results in words.
func userBlocks(msgs []translate.Message) []map[string]any {
	var out []map[string]any
	var text strings.Builder
	for i, m := range msgs {
		if i > 0 && text.Len() > 0 {
			text.WriteString("\n\n")
		}
		out = renderBlocks(out, &text, m.Content)
	}
	return closeText(out, &text)
}

func renderBlocks(out []map[string]any, text *strings.Builder, blocks []translate.Block) []map[string]any {
	open := ""
	for _, b := range blocks {
		if open != "" && (b.Type == "text" || b.Type == "image") {
			fmt.Fprintf(text, "\n[end of tool result id=%s]\n\n[user message]\n", open)
			open = ""
		}
		switch b.Type {
		case "text":
			text.WriteString(b.Text)
		case "image":
			out = imageBlock(out, text, b.Source)
		case "tool_use":
			args := string(b.Input)
			if args == "" {
				args = "{}"
			}
			fmt.Fprintf(text, "\n[tool call %s id=%s args=%s]", bridgeName(b.Name), b.ID, args)
		case "tool_result":
			errMark := ""
			if b.IsError {
				errMark = " error"
			}
			fmt.Fprintf(text, "\n[tool result id=%s%s]\n", b.ToolUseID, errMark)
			if b.Content != nil {
				for _, c := range *b.Content {
					switch c.Type {
					case "text":
						text.WriteString(c.Text)
					case "image":
						out = imageBlock(out, text, c.Source)
					case "tool_reference":
						text.WriteString(loadedText(c.ToolName) + "\n")
					}
				}
			}
			open = b.ToolUseID
		}
		// thinking is never told as words: Anthropic refuses earlier
		// reasoning pasted into a user message (magpie #6623)
	}
	return out
}

func imageBlock(out []map[string]any, text *strings.Builder, src *translate.ImageSource) []map[string]any {
	if src == nil {
		return out
	}
	if text.Len() > 0 {
		out = append(out, map[string]any{"type": "text", "text": text.String()})
		text.Reset()
	}
	switch src.Type {
	case "base64":
		out = append(out, map[string]any{"type": "image", "source": map[string]any{"type": "base64", "media_type": src.MediaType, "data": src.Data}})
	case "url":
		out = append(out, map[string]any{"type": "image", "source": map[string]any{"type": "url", "url": src.URL}})
	}
	return out
}

func closeText(out []map[string]any, text *strings.Builder) []map[string]any {
	if text.Len() > 0 {
		out = append(out, map[string]any{"type": "text", "text": text.String()})
	}
	if len(out) == 0 {
		out = append(out, map[string]any{"type": "text", "text": "[continue]"})
	}
	return out
}

// resultOf is a tool_result block as MCP content.
func resultOf(b translate.Block) toolResult {
	res := toolResult{isError: b.IsError}
	if b.Content != nil {
		for _, c := range *b.Content {
			switch c.Type {
			case "text":
				res.content = append(res.content, map[string]any{"type": "text", "text": c.Text})
			case "image":
				if im := mcpImage(c.Source); im != nil {
					res.content = append(res.content, im)
				}
			case "tool_reference":
				res.content = append(res.content, map[string]any{"type": "text", "text": loadedText(c.ToolName)})
			}
		}
	}
	return res
}

// loadedText tells a run of a tool the agent's tool search loaded (a
// tool_reference), under the name the run calls it by: an MCP tool of the
// agent's, mcp__paddock__list_teammates, is the run's
// mcp__paddock__mcp__paddock__list_teammates.
func loadedText(name string) string {
	return fmt.Sprintf("Tool loaded: %s (call it as %s%s)", name, mcpPrefix, bridgeName(name))
}

func mcpImage(src *translate.ImageSource) map[string]any {
	if src == nil || src.Type != "base64" {
		return nil
	}
	return map[string]any{"type": "image", "data": src.Data, "mimeType": src.MediaType}
}

// bridgeName is the name a tool is offered to Claude Code under. Claude
// Code keeps only [A-Za-z0-9_-] of an MCP tool's name and caps it, so a
// name it would change is cut and given a hash of the whole (magpie's
// bridgeToolName): unique and the same in every run.
var plainName = regexp.MustCompile(`^[A-Za-z0-9_-]{1,51}$`)
var hashTail = regexp.MustCompile(`_[0-9a-f]{12}$`)

func bridgeName(name string) string {
	if plainName.MatchString(name) && !hashTail.MatchString(name) {
		return name
	}
	clean := []byte{}
	for _, c := range []byte(name) {
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', c == '_', c == '-':
			clean = append(clean, c)
		default:
			clean = append(clean, '_')
		}
	}
	if len(clean) > 38 {
		clean = clean[:38]
	}
	sum := sha256.Sum256([]byte(name))
	return string(clean) + "_" + hex.EncodeToString(sum[:])[:12]
}

// objectSchema folds a schema to an object root: Claude Code leaves out
// an MCP tool whose inputSchema has oneOf/anyOf/allOf at its root (magpie's
// provider.ObjectRoot). The variants' properties are merged.
func objectSchema(raw json.RawMessage) map[string]any {
	var s map[string]any
	if json.Unmarshal(raw, &s) != nil || s == nil {
		return map[string]any{"type": "object", "properties": map[string]any{}}
	}
	if s["type"] == "object" {
		if _, ok := s["properties"]; !ok {
			s["properties"] = map[string]any{}
		}
		return s
	}
	props := map[string]any{}
	for _, k := range []string{"oneOf", "anyOf", "allOf"} {
		vs, _ := s[k].([]any)
		for _, v := range vs {
			if m, ok := v.(map[string]any); ok {
				if p, ok := m["properties"].(map[string]any); ok {
					for name, ps := range p {
						props[name] = ps
					}
				}
			}
		}
	}
	out := map[string]any{"type": "object", "properties": props}
	if d, ok := s["description"]; ok {
		out["description"] = d
	}
	return out
}

// ParseLimits reads a rate_limit_event's info: each of its unifiedWindows,
// and the window it is about (magpie's claudeLimits). Used is a percent.
func ParseLimits(raw json.RawMessage) []Limit {
	type window struct {
		Utilization float64 `json:"utilization"`
		ResetsAt    int64   `json:"resetsAt"`
		Status      string  `json:"status"`
	}
	var info struct {
		Status         string            `json:"status"`
		RateLimitType  string            `json:"rateLimitType"`
		Utilization    *float64          `json:"utilization"`
		ResetsAt       int64             `json:"resetsAt"`
		UnifiedWindows map[string]window `json:"unifiedWindows"`
	}
	if json.Unmarshal(raw, &info) != nil {
		return nil
	}
	at := func(n int64) time.Time {
		if n <= 0 {
			return time.Time{}
		}
		return time.Unix(n, 0)
	}
	var out []Limit
	for kind, w := range info.UnifiedWindows {
		st := w.Status
		if st == "" && kind == info.RateLimitType {
			st = info.Status
		}
		out = append(out, Limit{Kind: kind, Used: w.Utilization * 100, ResetsAt: at(w.ResetsAt), Status: st})
	}
	if _, told := info.UnifiedWindows[info.RateLimitType]; !told && info.RateLimitType != "" {
		switch {
		case info.Utilization != nil:
			out = append(out, Limit{Kind: info.RateLimitType, Used: *info.Utilization * 100, ResetsAt: at(info.ResetsAt), Status: info.Status})
		case info.Status == "rejected":
			out = append(out, Limit{Kind: info.RateLimitType, Used: 100, ResetsAt: at(info.ResetsAt), Status: info.Status})
		}
	}
	return out
}
