package gateway

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"paddock/internal/translate"
)

// Codex's v2 protocol uses a trigger item on /responses and expects a
// compaction item back. Like Magpie, Paddock carries a portable checkpoint
// in that item's opaque field and expands it before routing the next turn.
const checkpointPrefix = "paddock-summary-v1:"
const compactPrompt = "Create a concise handoff summary of this conversation for the assistant that will resume it. Preserve the user's goals, constraints, completed work, decisions, relevant files and results, and remaining steps. Respond with the summary only."

func prepareCompaction(raw []byte) ([]byte, bool) {
	if !strings.Contains(string(raw), "compaction") {
		return raw, false
	}
	var body map[string]json.RawMessage
	var input []json.RawMessage
	if json.Unmarshal(raw, &body) != nil || json.Unmarshal(body["input"], &input) != nil {
		return raw, false
	}
	items := input[:0]
	changed, compact := false, false
	for _, item := range input {
		var it translate.RespItem
		_ = json.Unmarshal(item, &it)
		switch it.Type {
		case "compaction_trigger":
			changed, compact = true, true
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
	}
	if !changed {
		return raw, false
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
	out, _ := json.Marshal(body)
	return out, compact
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
