// Package translate converts requests, responses and SSE streams between the
// wire formats the gateway speaks: Anthropic Messages, OpenAI Chat Completions
// and OpenAI Responses.
//
// Anthropic Messages is the hub: every inbound format is converted to it, and
// it is converted to every upstream format. When the inbound and upstream
// formats match, the gateway passes the body through untouched instead.
package translate

import (
	"encoding/json"
	"strings"
)

// ---- Anthropic Messages wire types ----

// MsgRequest is an Anthropic /v1/messages request.
type MsgRequest struct {
	Model         string          `json:"model"`
	Messages      []Message       `json:"messages"`
	System        SystemPrompt    `json:"system,omitempty"`
	MaxTokens     int             `json:"max_tokens"`
	Stream        bool            `json:"stream,omitempty"`
	Temperature   *float64        `json:"temperature,omitempty"`
	TopP          *float64        `json:"top_p,omitempty"`
	TopK          *int            `json:"top_k,omitempty"`
	StopSequences []string        `json:"stop_sequences,omitempty"`
	Tools         []Tool          `json:"tools,omitempty"`
	ToolChoice    *ToolChoice     `json:"tool_choice,omitempty"`
	Thinking      *Thinking       `json:"thinking,omitempty"`
	Metadata      json.RawMessage `json:"metadata,omitempty"`
	// Namespaced are the namespaced functions a Responses request offered
	// flat, by flat name (namespace.go); never sent upstream.
	Namespaced map[string]NSName `json:"-"`
}

// SystemPrompt is either a plain string or a list of text blocks.
type SystemPrompt []Block

func (s *SystemPrompt) UnmarshalJSON(b []byte) error {
	var str string
	if json.Unmarshal(b, &str) == nil {
		if str == "" {
			*s = nil
		} else {
			*s = []Block{{Type: "text", Text: str}}
		}
		return nil
	}
	var blocks []Block
	if err := json.Unmarshal(b, &blocks); err != nil {
		return err
	}
	*s = blocks
	return nil
}

// billingLine starts the system block Claude Code puts its billing
// header in ("x-anthropic-billing-header: cc_version=…; cch=…;").
const billingLine = "x-anthropic-billing-header:"

// WithoutBillingLine is the system prompt without Claude Code's billing
// line: Anthropic's, read by no other vendor. Its cch changes every turn,
// so sent on it broke the prompt cache of every vendor that caches by
// prefix, and Antigravity answers a prompt holding it with a 429 "Resource
// has been exhausted" (magpie's billing_line.go, 7f11dfc7, and
// codeassist.go agTurnedAway, e6e0585b).
func (s SystemPrompt) WithoutBillingLine() SystemPrompt {
	var out SystemPrompt
	for _, b := range s {
		if b.Type == "text" {
			rest, drop := cutBillingLine(b.Text)
			if drop {
				continue
			}
			b.Text = rest
		}
		out = append(out, b)
	}
	return out
}

// cutBillingLine is text without a leading billing line, and whether
// nothing else was left of it (the block goes).
func cutBillingLine(text string) (string, bool) {
	if !strings.HasPrefix(text, billingLine) {
		return text, false
	}
	_, rest, _ := strings.Cut(text, "\n")
	if strings.TrimSpace(rest) == "" {
		return "", true
	}
	return strings.TrimLeft(rest, "\n"), false
}

// WithoutBillingLineRaw is WithoutBillingLine for an Anthropic body's
// system as decoded into any (a string, or a list of blocks): the blocks'
// other fields go as they came; a string left empty is nil.
func WithoutBillingLineRaw(system any) any {
	switch v := system.(type) {
	case string:
		rest, drop := cutBillingLine(v)
		if drop {
			return nil
		}
		return rest
	case []any:
		out := make([]any, 0, len(v))
		for _, b := range v {
			if bm, ok := b.(map[string]any); ok && bm["type"] == "text" {
				if text, ok := bm["text"].(string); ok && strings.HasPrefix(text, billingLine) {
					rest, drop := cutBillingLine(text)
					if drop {
						continue
					}
					nb := make(map[string]any, len(bm))
					for k, x := range bm {
						nb[k] = x
					}
					nb["text"] = rest
					b = nb
				}
			}
			out = append(out, b)
		}
		return out
	}
	return system
}

// Text joins the system blocks' text.
func (s SystemPrompt) Text() string {
	out := ""
	for i, b := range s {
		if i > 0 {
			out += "\n\n"
		}
		out += b.Text
	}
	return out
}

// Message is one turn. Content is a string or a list of blocks on the wire.
type Message struct {
	Role    string  `json:"role"`
	Content Content `json:"content"`
}

// Content is always held as blocks; a string on the wire becomes one text block.
type Content []Block

func (c *Content) UnmarshalJSON(b []byte) error {
	var str string
	if json.Unmarshal(b, &str) == nil {
		*c = []Block{{Type: "text", Text: str}}
		return nil
	}
	if len(b) > 0 && b[0] == '{' {
		// a server tool's failure is one object, not a list
		// (web_search_tool_result_error)
		var one Block
		if err := json.Unmarshal(b, &one); err != nil {
			return err
		}
		*c = []Block{one}
		return nil
	}
	var blocks []Block
	if err := json.Unmarshal(b, &blocks); err != nil {
		return err
	}
	*c = blocks
	return nil
}

// MarshalJSON writes a server tool's failure back as the one object it was.
func (c Content) MarshalJSON() ([]byte, error) {
	if len(c) == 1 && strings.HasSuffix(c[0].Type, "_tool_result_error") {
		return json.Marshal(c[0])
	}
	return json.Marshal([]Block(c))
}

// Block is a content block. Only the fields of its Type are set.
type Block struct {
	Type string `json:"type"`

	// text
	Text string `json:"text,omitempty"`

	// image
	Source *ImageSource `json:"source,omitempty"`

	// tool_use
	ID    string          `json:"id,omitempty"`
	Name  string          `json:"name,omitempty"`
	Input json.RawMessage `json:"input,omitempty"`

	// tool_result
	ToolUseID string   `json:"tool_use_id,omitempty"`
	Content   *Content `json:"content,omitempty"`
	IsError   bool     `json:"is_error,omitempty"`

	// tool_reference (in a tool search's tool_result): the deferred tool
	// it loaded
	ToolName string `json:"tool_name,omitempty"`

	// thinking / redacted_thinking
	Thinking  string `json:"thinking,omitempty"`
	Signature string `json:"signature,omitempty"`
	Data      string `json:"data,omitempty"`

	// web_search_result (in a web_search_tool_result's content), and a
	// server tool's failure (web_search_tool_result_error)
	URL              string  `json:"url,omitempty"`
	Title            string  `json:"title,omitempty"`
	EncryptedContent *string `json:"encrypted_content,omitempty"`
	PageAge          *string `json:"page_age,omitempty"`
	ErrorCode        string  `json:"error_code,omitempty"`

	CacheControl json.RawMessage `json:"cache_control,omitempty"`
}

// ImageSource is a base64 or URL image.
type ImageSource struct {
	Type      string `json:"type"` // base64 | url
	MediaType string `json:"media_type,omitempty"`
	Data      string `json:"data,omitempty"`
	URL       string `json:"url,omitempty"`
}

// Tool is a client tool definition.
type Tool struct {
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	InputSchema json.RawMessage `json:"input_schema,omitempty"`
	// Server tools (web_search etc.) carry a Type and are passed through only
	// to Anthropic upstreams.
	Type string `json:"type,omitempty"`
	// a web search or fetch server tool's limits
	MaxUses        int             `json:"max_uses,omitempty"`
	AllowedDomains []string        `json:"allowed_domains,omitempty"`
	BlockedDomains []string        `json:"blocked_domains,omitempty"`
	UserLocation   json.RawMessage `json:"user_location,omitempty"`
	// DeferLoading marks a tool loaded through tool search: Claude Code
	// sends a deferred tool's definition once its ToolSearch has loaded it
	// (a tool_reference in the result), and a placeholder before.
	DeferLoading bool `json:"defer_loading,omitempty"`
	// a prompt-cache mark (cachemarks.go)
	CacheControl json.RawMessage `json:"cache_control,omitempty"`
}

// ToolChoice is auto | any | tool | none.
type ToolChoice struct {
	Type string `json:"type"`
	Name string `json:"name,omitempty"`
}

// Thinking enables extended thinking.
type Thinking struct {
	Type         string `json:"type"` // enabled | disabled | adaptive
	BudgetTokens int    `json:"budget_tokens,omitempty"`
}

// MsgResponse is a non-streaming /v1/messages response.
type MsgResponse struct {
	ID           string  `json:"id"`
	Type         string  `json:"type"` // "message"
	Role         string  `json:"role"`
	Model        string  `json:"model"`
	Content      []Block `json:"content"`
	StopReason   string  `json:"stop_reason"`
	StopSequence *string `json:"stop_sequence"`
	Usage        Usage   `json:"usage"`
}

// Usage counts tokens.
type Usage struct {
	InputTokens              int `json:"input_tokens"`
	OutputTokens             int `json:"output_tokens"`
	CacheCreationInputTokens int `json:"cache_creation_input_tokens,omitempty"`
	CacheReadInputTokens     int `json:"cache_read_input_tokens,omitempty"`
	// CacheCreation splits the cache written by how long it is kept: an
	// hour's write costs 2x the input price, five minutes' 1.25x
	CacheCreation *CacheCreation `json:"cache_creation,omitempty"`
}

// CacheCreation is Anthropic's cache written, by its ttl.
type CacheCreation struct {
	Ephemeral5m int `json:"ephemeral_5m_input_tokens"`
	Ephemeral1h int `json:"ephemeral_1h_input_tokens"`
}

// CacheWrite1h is how much of the cache written is kept an hour.
func (u Usage) CacheWrite1h() int {
	if u.CacheCreation == nil {
		return 0
	}
	return min(u.CacheCreation.Ephemeral1h, u.CacheCreationInputTokens)
}

// Stop reasons.
const (
	StopEndTurn   = "end_turn"
	StopMaxTokens = "max_tokens"
	StopToolUse   = "tool_use"
	StopSequence  = "stop_sequence"
)
