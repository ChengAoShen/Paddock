package translate

import (
	"bytes"
	"encoding/json"
	"strings"
)

// Codex's tool search. With supports_search_tool in its catalog entry
// (codexcat) Codex names its MCP tools only in a tool_search tool's
// description and hands the model the ones it searched for in a
// tool_search_output, instead of sending every schema on every request
// (120-190K tokens before the first word, magpie #258). Codex runs the
// search itself ("execution": "client"): translated, it is offered as the
// plain function it is, its calls and results go as a function's, the
// tools found are offered after those sent, and the model's call to it
// goes back to Codex as the tool_search_call Codex runs (magpie's
// gateway/toolsearch.go and responses.go).

// toolSearch is the name of Codex's tool search, as tool and as function.
const toolSearch = "tool_search"

// RespArgs is a call's arguments: a JSON string on a function_call, an
// object on Codex's tool_search_call; either is read as the JSON text.
type RespArgs string

func (a *RespArgs) UnmarshalJSON(b []byte) error {
	var s string
	if json.Unmarshal(b, &s) == nil {
		*a = RespArgs(s)
		return nil
	}
	if bytes.Equal(bytes.TrimSpace(b), []byte("null")) {
		*a = ""
		return nil
	}
	*a = RespArgs(b)
	return nil
}

// MarshalJSON writes a tool_search_call's arguments as the object Codex
// reads, every other item's as a string.
func (it RespItem) MarshalJSON() ([]byte, error) {
	type plain RespItem
	if it.Type != "tool_search_call" {
		return json.Marshal(plain(it))
	}
	return json.Marshal(struct {
		plain
		Args json.RawMessage `json:"arguments"`
	}{plain(it), searchArgs(string(it.Args))})
}

// searchCall is the tool_search_call a model's call to the tool_search
// function stands for.
func searchCall(id, callID, args string) RespItem {
	return RespItem{Type: "tool_search_call", ID: id, CallID: callID, Execution: "client", Args: RespArgs(args), Status: "completed"}
}

// searchArgs is a tool_search_call's arguments as an object, each whole
// number without its zero fraction: Codex reads its limit as an integer
// and turns away "8.0" (magpie's searchCallArgs, wholeArgs, #7019).
func searchArgs(args string) json.RawMessage {
	dec := json.NewDecoder(strings.NewReader(args))
	dec.UseNumber()
	var v map[string]any
	if dec.Decode(&v) != nil || v == nil {
		return json.RawMessage("{}")
	}
	for k, x := range v {
		if n, ok := x.(json.Number); ok {
			if whole, ok := strings.CutSuffix(string(n), ".0"); ok && !strings.ContainsAny(whole, ".eE") {
				v[k] = json.Number(whole)
			}
		}
	}
	b, err := json.Marshal(v)
	if err != nil {
		return json.RawMessage("{}")
	}
	return b
}

// searchFound is what a model reads of a tool search's result: the names
// of the tools it found, which it may call from then on.
func searchFound(tools []RespTool) string {
	var names []string
	for _, t := range tools {
		switch t.Type {
		case "function":
			names = append(names, t.Name)
		case "namespace":
			for _, nt := range t.Tools {
				if nt.Type == "function" && nt.Name != "" && t.Name != "" {
					names = append(names, FlatName(t.Name, nt.Name))
				}
			}
		}
	}
	if len(names) == 0 {
		return "No tools matched the search."
	}
	return "These tools are now available to call: " + strings.Join(names, ", ")
}
