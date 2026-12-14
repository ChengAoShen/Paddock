package translate

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
)

// Codex sends an MCP server's tools (Paddock's own, the Library's, the
// browser's) and its sub-agent tools as one Responses tool of type
// "namespace" holding functions:
//
//	{"type":"namespace","name":"mcp__paddock","tools":[{"type":"function","name":"present",...}]}
//
// and runs a call only when it names both again:
//
//	{"type":"function_call","namespace":"mcp__paddock","name":"present",...}
//
// (a call named "mcp__paddock__present" alone is "unsupported call").
// Anthropic, chat completions and Gemini know no namespaces, so such a
// function is offered flat under FlatName and the model's call to it is
// named back on the way out.

// noneSealed says none of a named-back call's arguments are sealed: Codex
// reads a namespaced call without the list as sealed (a sub-agent's task
// would arrive as ciphertext, Magpie found), and takes [] on an MCP call.
var noneSealed = json.RawMessage(`[]`)

// NSName is a namespaced function's own name and namespace.
type NSName struct {
	Namespace string
	Name      string
	// Search marks Codex's tool search, offered as a plain function: the
	// model's call to it goes back as the tool_search_call Codex runs
	// (toolsearch.go)
	Search bool
}

// FlatName is the name a namespaced function is offered under:
// namespace__name, as Codex itself spells an MCP tool. A name over the 64
// characters model APIs take is cut and made unique by a hash of the whole.
func FlatName(namespace, name string) string {
	flat := namespace + "__" + name
	if len(flat) <= 64 {
		return flat
	}
	sum := sha256.Sum256([]byte(namespace + "\x00" + name))
	return flat[:55] + "_" + hex.EncodeToString(sum[:4])
}

// named is the namespace a flat name stands for, if it stands for one.
func named(names map[string]NSName, flat string) (NSName, bool) {
	q, ok := names[flat]
	return q, ok && q.Namespace != ""
}
