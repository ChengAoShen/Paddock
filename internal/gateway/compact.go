package gateway

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"paddock/internal/providers"
	"paddock/internal/translate"
)

// Codex's v2 protocol uses a trigger item on /responses and expects a
// compaction item back. Like Magpie, Paddock carries a portable checkpoint
// in that item's opaque field and expands it before routing the next turn.
const checkpointPrefix = "paddock-summary-v1:"
const compactPrompt = "Create a concise handoff summary of this conversation for the assistant that will resume it. Preserve the user's goals, constraints, completed work, decisions, relevant files and results, and remaining steps. Respond with the summary only."

// prepareCompaction expands Paddock's checkpoints in raw, a Responses
// request, and when it asks for a compaction (compaction_trigger) turns it
// into a request for a summary. native is then the request with the
// checkpoints expanded and the trigger as Codex sent it, for the ChatGPT
// backend, which compacts itself and answers the compaction item Codex
// reads (magpie's codex_backend.go: the trigger goes on unchanged to it).
func prepareCompaction(raw []byte) (out []byte, compact bool, native []byte) {
	if !strings.Contains(string(raw), "compaction") {
		return raw, false, nil
	}
	var body map[string]json.RawMessage
	var input []json.RawMessage
	if json.Unmarshal(raw, &body) != nil || json.Unmarshal(body["input"], &input) != nil {
		return raw, false, nil
	}
	items := make([]json.RawMessage, 0, len(input))
	all := make([]json.RawMessage, 0, len(input)) // with the trigger
	changed := false
	for _, item := range input {
		var it translate.RespItem
		_ = json.Unmarshal(item, &it)
		switch it.Type {
		case "compaction_trigger":
			changed, compact = true, true
			all = append(all, item)
			continue
		case "compaction":
			if payload, ok := strings.CutPrefix(it.EncryptedContent, checkpointPrefix); ok {
				if summary, err := base64.RawURLEncoding.DecodeString(payload); err == nil {
					item, _ = json.Marshal(translate.RespItem{Type: "message", Role: "assistant",
						Content: []translate.RespPart{{Type: "output_text", Text: "Conversation summary:\n" + string(summary)}}})
					changed = true
				}
			}
		}
		items = append(items, item)
		all = append(all, item)
	}
	if !changed {
		return raw, false, nil
	}
	if compact {
		nb := make(map[string]json.RawMessage, len(body))
		for k, v := range body {
			nb[k] = v
		}
		nb["input"], _ = json.Marshal(all)
		native, _ = json.Marshal(nb)
	}
	if compact {
		for _, key := range []string{"tools", "tool_choice", "parallel_tool_calls", "previous_response_id", "text"} {
			delete(body, key)
		}
		prompt, _ := json.Marshal(translate.RespItem{Type: "message", Role: "user",
			Content: []translate.RespPart{{Type: "input_text", Text: compactPrompt}}})
		items = append(items, prompt)
	}
	body["input"], _ = json.Marshal(items)
	out, _ = json.Marshal(body)
	return out, compact, native
}

// nativeCompact says a compaction goes to t as Codex sent it (the trigger
// unchanged) and its answer back as it came: a ChatGPT account on the
// Responses API, for a client that streams.
func nativeCompact(in *inbound, t Target, f providers.Format) bool {
	return in.compact && in.stream && in.nativeCompact != nil && f == providers.Responses && in.format == f && t.Provider.Kind() == "codex"
}

func writeCompaction(w http.ResponseWriter, in *inbound, msg translate.MsgResponse) (bool, translate.Usage, error) {
	var text strings.Builder
	for _, block := range msg.Content {
		if block.Type == "text" {
			text.WriteString(block.Text)
		}
	}
	if strings.TrimSpace(text.String()) == "" || msg.StopReason != translate.StopEndTurn {
		return false, msg.Usage, errors.New("upstream did not finish a compaction summary")
	}
	msg.Model = in.model
	resp := translate.MessagesRespToResponses(msg, nil)
	item := translate.RespItem{Type: "compaction", ID: "cmp_" + strings.TrimPrefix(resp.ID, "resp_"),
		EncryptedContent: checkpointPrefix + base64.RawURLEncoding.EncodeToString([]byte(text.String()))}
	resp.Output = []translate.RespItem{item}
	if !in.stream {
		resp.Object = "response.compaction"
		w.Header().Set("Content-Type", "application/json")
		return true, msg.Usage, json.NewEncoder(w).Encode(resp)
	}

	sse := translate.NewSSEWriter(w)
	send := func(kind string, event map[string]any) error {
		event["type"] = kind
		data, _ := json.Marshal(event)
		return sse.Write(kind, data)
	}
	started := resp
	started.Status = "in_progress"
	started.Output = []translate.RespItem{}
	started.Usage = nil
	if err := send("response.created", map[string]any{"response": started}); err != nil {
		return true, msg.Usage, err
	}
	if err := send("response.output_item.added", map[string]any{"output_index": 0, "item": item}); err != nil {
		return true, msg.Usage, err
	}
	if err := send("response.output_item.done", map[string]any{"output_index": 0, "item": item}); err != nil {
		return true, msg.Usage, err
	}
	return true, msg.Usage, send("response.completed", map[string]any{"response": resp})
}
