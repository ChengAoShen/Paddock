package claudebridge

import (
	"encoding/json"
	"strings"

	"paddock/internal/translate"
)

// Web search. Anthropic's web search is a server tool (web_search_20250305):
// the API itself searches and answers with server_tool_use and
// web_search_tool_result blocks. Claude Code's WebSearch asks for it in a
// request of its own (the tool alone, tool_choice naming it: "Perform a web
// search for the query: …"), and other agents offer it beside their tools.
// A run is Claude Code, which has no such server tool to offer its model,
// but has its own WebSearch, which asks Anthropic for that server tool on
// the account. So a request offering web search gets a run with Claude
// Code's WebSearch (--tools WebSearch); its calls are Claude Code's to run,
// not the agent's: their blocks are left out of the reply, the message
// after the result goes on in the same reply, and what the search found
// (the tool_use_result Claude Code reports) is told as the server tool's
// blocks, as Anthropic would have streamed them (magpie does the same:
// claudeCLIArgs and readOutput's KSearch in its
// internal/gateway/claude_subscription.go).

// ownSearch is Claude Code's own web search tool, as a run calls it.
const ownSearch = "WebSearch"

// webSearchTool is the name the request gives Anthropic's web search
// server tool, "" when it offers none.
func webSearchTool(tools []translate.Tool) string {
	for _, tl := range tools {
		if strings.HasPrefix(tl.Type, "web_search_") {
			if tl.Name == "" {
				return "web_search"
			}
			return tl.Name
		}
	}
	return ""
}

// forcedSearch says whether the request must search: its tool_choice names
// its web search tool (Claude Code's WebSearch request does).
func forcedSearch(m translate.MsgRequest) bool {
	name := webSearchTool(m.Tools)
	return name != "" && m.ToolChoice != nil && m.ToolChoice.Type == "tool" && m.ToolChoice.Name == name
}

// ownResult is what Claude Code reported of one of its own tool calls: the
// user line after it, with the result's tool_use_result.
type ownResult struct {
	id     string
	isErr  bool
	result json.RawMessage
}

// ownResults reads a stream-json user line's results of tool calls.
func ownResults(line []byte) []ownResult {
	var l struct {
		Message struct {
			Content json.RawMessage `json:"content"`
		} `json:"message"`
		Result json.RawMessage `json:"tool_use_result"`
	}
	if json.Unmarshal(line, &l) != nil {
		return nil
	}
	var blocks []struct {
		Type      string `json:"type"`
		ToolUseID string `json:"tool_use_id"`
		IsError   bool   `json:"is_error"`
	}
	if json.Unmarshal(l.Message.Content, &blocks) != nil {
		return nil
	}
	var out []ownResult
	for _, b := range blocks {
		if b.Type == "tool_result" && b.ToolUseID != "" {
			out = append(out, ownResult{id: b.ToolUseID, isErr: b.IsError, result: l.Result})
		}
	}
	return out
}

// searchBlocks are the server tool's two blocks for what a run's WebSearch
// call found: its call (input: the query) and its result, the pages found,
// or an error when it found nothing it could tell.
func searchBlocks(name, query string, res ownResult) (use, result map[string]any) {
	var found struct {
		Query   string            `json:"query"`
		Results []json.RawMessage `json:"results"`
	}
	_ = json.Unmarshal(res.result, &found)
	if found.Query != "" {
		query = found.Query
	}
	id := ""
	var pages []map[string]any
	for _, raw := range found.Results {
		var r struct {
			ID      string `json:"tool_use_id"`
			Content []struct {
				Title   string  `json:"title"`
				URL     string  `json:"url"`
				PageAge *string `json:"page_age"`
			} `json:"content"`
		}
		if json.Unmarshal(raw, &r) != nil {
			continue // the search's words, which the run's model reads
		}
		if id == "" {
			id = r.ID
		}
		for _, c := range r.Content {
			if c.URL == "" {
				continue
			}
			// Anthropic's encrypted_content lets the API read the page
			// again in a later turn; Claude Code's WebSearch takes only
			// the title and url, and the run has nothing more to give
			pages = append(pages, map[string]any{"type": "web_search_result", "url": c.URL, "title": c.Title,
				"encrypted_content": "", "page_age": c.PageAge})
		}
	}
	if !strings.HasPrefix(id, "srvtoolu_") {
		id = "srvtoolu_" + strings.TrimPrefix(cmpOr(res.id, randomToken()[:24]), "toolu_")
	}
	var content any = pages
	if res.isErr || found.Results == nil {
		content = searchError(id)["content"]
	} else if pages == nil {
		content = []map[string]any{}
	}
	use = map[string]any{"type": "server_tool_use", "id": id, "name": cmpOr(name, "web_search"), "input": map[string]any{"query": query}}
	result = map[string]any{"type": "web_search_tool_result", "tool_use_id": id, "content": content}
	return use, result
}

// searchError is a web_search_tool_result saying the search could not be
// done, as Anthropic tells it (error_code unavailable).
func searchError(id string) map[string]any {
	return map[string]any{"type": "web_search_tool_result", "tool_use_id": id,
		"content": map[string]any{"type": "web_search_tool_result_error", "error_code": "unavailable"}}
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// usageKeys are the counts a reply's usage sums over the messages a run
// took to give it.
var usageKeys = []string{"input_tokens", "output_tokens", "cache_creation_input_tokens", "cache_read_input_tokens"}

// addUsage adds a message's counts to sum.
func addUsage(sum map[string]float64, u map[string]any) {
	for _, k := range usageKeys {
		if v, ok := u[k].(float64); ok {
			sum[k] += v
		}
	}
}

// untold are the own calls whose results are still to come.
func untold(calls map[string]string, told map[string]bool) []string {
	var out []string
	for id := range calls {
		if !told[id] {
			out = append(out, id)
		}
	}
	return out
}

// messageUsage is the usage a message_start tells.
func messageUsage(raw json.RawMessage) map[string]any {
	var s struct {
		Message struct {
			Usage map[string]any `json:"usage"`
		} `json:"message"`
	}
	_ = json.Unmarshal(raw, &s)
	return s.Message.Usage
}

// summed reports the last request's input footprint, the entire reply's
// output, and the searches made (server_tool_use.web_search_requests).
func summed(priorOutput float64, last map[string]any, searches int) map[string]any {
	out := map[string]any{}
	for k, v := range last {
		out[k] = v
	}
	n, _ := out["output_tokens"].(float64)
	out["output_tokens"] = n + priorOutput
	// The opening event may be from an earlier request. Explicit zeroes
	// replace its cache counts when the last request missed the cache.
	for _, key := range []string{"input_tokens", "cache_read_input_tokens", "cache_creation_input_tokens"} {
		if out[key] == nil {
			out[key] = float64(0)
		}
	}
	if searches > 0 {
		st, _ := out["server_tool_use"].(map[string]any)
		if st == nil {
			st = map[string]any{}
		}
		st["web_search_requests"] = searches
		out["server_tool_use"] = st
	}
	return out
}

// overlay lays the counts a message_delta tells over its message_start's.
func overlay(start, delta map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range start {
		out[k] = v
	}
	for k, v := range delta {
		if v != nil {
			out[k] = v
		}
	}
	return out
}

func tokenUsage(m map[string]any) translate.Usage {
	input, _ := m["input_tokens"].(float64)
	output, _ := m["output_tokens"].(float64)
	read, _ := m["cache_read_input_tokens"].(float64)
	written, _ := m["cache_creation_input_tokens"].(float64)
	return translate.Usage{
		InputTokens: int(input), OutputTokens: int(output),
		CacheReadInputTokens: int(read), CacheCreationInputTokens: int(written),
	}
}
