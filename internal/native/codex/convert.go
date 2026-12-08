package codex

import (
	"encoding/json"
	"fmt"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"

	"paddock/internal/acp"
)

// App-server v2 types, only the fields used here.

type thread struct {
	ID    string     `json:"id"`
	Turns []turnInfo `json:"turns"`
}

type turnInfo struct {
	ID     string       `json:"id"`
	Status string       `json:"status"` // completed, interrupted, failed, inProgress
	Error  *turnError   `json:"error"`
	Items  []threadItem `json:"items"`
}

type turnError struct {
	Message string `json:"message"`
}

type planStep struct {
	Step   string `json:"step"`
	Status string `json:"status"` // pending, inProgress, completed
}

type tokenBreakdown struct {
	TotalTokens           int64 `json:"totalTokens"`
	InputTokens           int64 `json:"inputTokens"` // cached ones included
	CachedInputTokens     int64 `json:"cachedInputTokens"`
	OutputTokens          int64 `json:"outputTokens"` // reasoning included
	ReasoningOutputTokens int64 `json:"reasoningOutputTokens"`
}

// tokenUsage is thread/tokenUsage/updated's: the last request's tokens
// and the thread's total so far.
type tokenUsage struct {
	Last               tokenBreakdown `json:"last"`
	Total              tokenBreakdown `json:"total"`
	ModelContextWindow *int64         `json:"modelContextWindow"`
}

// rateLimits is account/rateLimits/updated's snapshot: the short window
// (primary) and the long one.
type rateLimits struct {
	Primary   *rateLimitWindow `json:"primary"`
	Secondary *rateLimitWindow `json:"secondary"`
}

type rateLimitWindow struct {
	UsedPercent float64 `json:"usedPercent"`
	WindowMins  *int64  `json:"windowDurationMins"`
	ResetsAt    *int64  `json:"resetsAt"` // Unix seconds
}

// threadItem is a ThreadItem; Type says which fields are set.
type threadItem struct {
	Type string `json:"type"`
	ID   string `json:"id"`

	Text    string          `json:"text"`    // agentMessage
	Summary []string        `json:"summary"` // reasoning
	Content json.RawMessage `json:"content"` // userMessage: []UserInput

	Command          string  `json:"command"` // commandExecution
	Cwd              string  `json:"cwd"`
	ProcessID        string  `json:"processId"` // its process, which may outlive the turn
	Source           string  `json:"source"`
	AggregatedOutput *string `json:"aggregatedOutput"`
	ExitCode         *int    `json:"exitCode"`
	Status           string  `json:"status"`

	Changes []fileChange `json:"changes"` // fileChange

	Server    string          `json:"server"` // mcpToolCall, dynamicToolCall
	Tool      string          `json:"tool"`
	Arguments json.RawMessage `json:"arguments"`
	Result    *struct {
		Content []json.RawMessage `json:"content"`
	} `json:"result"`
	Error *turnError `json:"error"`

	Query  string `json:"query"` // webSearch
	Action *struct {
		Type string `json:"type"`
		URL  string `json:"url"`
	} `json:"action"`

	Path string `json:"path"` // imageView

	Review string `json:"review"` // enteredReviewMode (what), exitedReviewMode (what it found)

	// collabAgentToolCall: Tool is spawnAgent, sendInput, wait, ...; the
	// receivers are the threads of the agents it is about (for a spawn,
	// the new one), with the last status known of each.
	SenderThread    string                 `json:"senderThreadId"`
	ReceiverThreads []string               `json:"receiverThreadIds"`
	Prompt          *string                `json:"prompt"`
	Model           *string                `json:"model"`
	AgentsStates    map[string]agentStatus `json:"agentsStates"`
}

// agentStatus is a CollabAgentState: pendingInit, running, interrupted,
// completed, errored, shutdown or notFound, with its last message.
type agentStatus struct {
	Status  string  `json:"status"`
	Message *string `json:"message"`
}

type fileChange struct {
	Path string `json:"path"`
	Kind struct {
		Type     string  `json:"type"` // add, delete, update
		MovePath *string `json:"move_path"`
	} `json:"kind"`
	Diff string `json:"diff"`
}

// toolCall is how an item shows as an ACP tool call; ok is false for items
// that are not tool calls (messages, reasoning, ...). Titles are in the
// words every driver uses for the same action ("Run cmd", "Read x",
// "Edit x", "Search \"q\"", "Fetch url"; an MCP tool is "server: tool").
func toolCall(it threadItem) (tc acp.ToolCall, ok bool) {
	tc = acp.ToolCall{ToolCallID: it.ID, Status: toolStatus(it.Status)}
	switch it.Type {
	case "commandExecution":
		tc.Kind, tc.Title = "execute", runTitle(it.Command)
		tc.RawInput = rawJSON(map[string]any{"command": it.Command, "cwd": it.Cwd})
		out := ""
		if it.AggregatedOutput != nil {
			out = *it.AggregatedOutput
		}
		if it.ExitCode != nil && *it.ExitCode != 0 {
			out = strings.TrimRight(out, "\n") + fmt.Sprintf("\n[exit code %d]", *it.ExitCode)
			tc.Status = acp.ToolFailed
		}
		if out = strings.TrimSpace(out); out != "" {
			tc.Content = []acp.ToolCallContent{textContent(out)}
		}
	case "fileChange":
		tc.Kind = "edit"
		var names, paths []string
		for _, c := range it.Changes {
			names = append(names, filepath.Base(c.Path))
			paths = append(paths, c.Path)
			tc.Locations = append(tc.Locations, acp.ToolCallLocation{Path: c.Path})
			tc.Content = append(tc.Content, diffContent(c))
		}
		tc.Title = "Edit " + strings.Join(names, ", ")
		if len(names) == 0 {
			tc.Title = "Edit files"
		}
		tc.RawInput = rawJSON(map[string]any{"paths": paths})
	case "mcpToolCall", "dynamicToolCall":
		tc.Kind, tc.Title = "other", it.Tool
		if it.Server != "" {
			tc.Title = it.Server + ": " + it.Tool
		}
		tc.RawInput = it.Arguments
		if it.Result != nil {
			for _, c := range it.Result.Content {
				var b acp.ContentBlock
				if json.Unmarshal(c, &b) != nil {
					continue
				}
				switch {
				case b.Type == acp.BlockText && b.Text != "":
					tc.Content = append(tc.Content, textContent(b.Text))
				case b.Type == acp.BlockImage && b.Data != "":
					img := acp.ImageBlock(b.Data, b.MimeType)
					tc.Content = append(tc.Content, acp.ToolCallContent{Type: "content", Content: &img})
				}
			}
		}
		if it.Error != nil && it.Error.Message != "" {
			tc.Content = append(tc.Content, textContent(it.Error.Message))
		}
	case "webSearch":
		tc.Kind, tc.Title = "fetch", fmt.Sprintf("Search %q", it.Query)
		if a := it.Action; a != nil && a.Type == "openPage" && a.URL != "" {
			tc.Title = "Fetch " + a.URL
		} else if it.Query == "" {
			tc.Title = "Search the web"
		}
		tc.RawInput = rawJSON(map[string]any{"query": it.Query, "action": it.Action})
	case "imageView":
		tc.Kind, tc.Title = "read", "Read "+filepath.Base(it.Path)
		tc.Locations = []acp.ToolCallLocation{{Path: it.Path}}
	case "imageGeneration":
		tc.Kind, tc.Title = "other", "Generate image"
	case "collabAgentToolCall":
		tc.Kind, tc.Title = "other", "Agent: "+it.Tool
		if it.Tool == "spawnAgent" {
			// A sub-agent: the input says so in the words every agent's
			// sub-agent calls have (internal/subagent), which gives it a card.
			tc.Title = "Spawn agent"
			prompt, model := "", ""
			if it.Prompt != nil {
				prompt = *it.Prompt
			}
			if it.Model != nil {
				model = *it.Model
			}
			tc.RawInput = rawJSON(map[string]any{"subagent_type": firstNonEmpty(model, "general-purpose"),
				"description": firstLine(prompt, 120), "prompt": prompt, "threads": it.ReceiverThreads})
		}
	default:
		return tc, false
	}
	if tc.Status == "" {
		tc.Status = acp.ToolInProgress
	}
	return tc, true
}

// shellWrap is how Codex runs a command: through a login shell
// (/bin/zsh -lc '…'), which is no part of what the person reads.
var shellWrap = regexp.MustCompile(`^(?:\S*/)?(?:zsh|bash|sh) -l?c (?:'([^']*)'|"([^"\\$]*)")$`)

// runTitle is a command's title: the command itself, without the shell
// Codex wraps it in.
func runTitle(cmd string) string {
	if m := shellWrap.FindStringSubmatch(cmd); m != nil {
		cmd = m[1] + m[2]
	}
	if cmd == "" {
		return "Run command"
	}
	return "Run " + cmd
}

// toolStatus maps item status to ACP tool status.
func toolStatus(s string) string {
	switch s {
	case "inProgress":
		return acp.ToolInProgress
	case "completed":
		return acp.ToolCompleted
	case "failed", "declined":
		return acp.ToolFailed
	}
	return ""
}

// appendMeta marks a tool_call_update whose text content is more output,
// to add to what came before (ACP content otherwise replaces it): Codex
// streams a command's output this way, and ends with all of it.
var appendMeta = json.RawMessage(`{"paddock":{"append":true}}`)

func textContent(s string) acp.ToolCallContent {
	b := acp.TextBlock(s)
	return acp.ToolCallContent{Type: "content", Content: &b}
}

// diffContent turns a file change into an ACP diff. Codex gives an added
// file's content, a deleted file's content, or an update's unified diff;
// an update becomes its hunks' old and new lines.
func diffContent(c fileChange) acp.ToolCallContent {
	d := acp.ToolCallContent{Type: "diff", Path: c.Path}
	switch c.Kind.Type {
	case "add":
		d.NewText = c.Diff
	case "delete":
		old := c.Diff
		d.OldText = &old
	default:
		oldText, newText := splitDiff(c.Diff)
		d.OldText, d.NewText = &oldText, newText
		if c.Kind.MovePath != nil && *c.Kind.MovePath != "" {
			d.Path = *c.Kind.MovePath
		}
	}
	return d
}

// splitDiff takes a unified diff apart into the old and new text of its
// hunks (context lines in both).
func splitDiff(diff string) (oldText, newText string) {
	var o, n strings.Builder
	inHunk := false
	for _, line := range strings.SplitAfter(diff, "\n") {
		switch {
		case strings.HasPrefix(line, "@@"):
			inHunk = true
		case !inHunk || line == "" || strings.HasPrefix(line, `\`):
		case line[0] == '-':
			o.WriteString(line[1:])
		case line[0] == '+':
			n.WriteString(line[1:])
		case line[0] == ' ':
			o.WriteString(line[1:])
			n.WriteString(line[1:])
		case line == "\n": // a context line whose space was trimmed
			o.WriteString(line)
			n.WriteString(line)
		}
	}
	return o.String(), n.String()
}

func planEntries(steps []planStep) []acp.PlanEntry {
	out := make([]acp.PlanEntry, 0, len(steps))
	for _, s := range steps {
		st := acp.ToolPending
		switch s.Status {
		case "inProgress":
			st = acp.ToolInProgress
		case "completed":
			st = acp.ToolCompleted
		}
		out = append(out, acp.PlanEntry{Content: s.Step, Priority: "medium", Status: st})
	}
	return out
}

func joinParts(parts []string) string { return strings.Join(parts, "\n\n") }

// userInput converts a prompt to turn/start input. Images go inline as
// data URLs; embedded resources become text; links name the file.
func userInput(blocks []acp.ContentBlock) []map[string]any {
	var out []map[string]any
	text := func(s string) { out = append(out, map[string]any{"type": "text", "text": s}) }
	for _, b := range blocks {
		switch b.Type {
		case acp.BlockText:
			if b.Text != "" {
				text(b.Text)
			}
		case acp.BlockImage:
			if b.Data != "" {
				out = append(out, map[string]any{"type": "image", "url": "data:" + b.MimeType + ";base64," + b.Data})
			} else if p := filePath(b.URI); p != "" {
				out = append(out, map[string]any{"type": "localImage", "path": p})
			}
		case acp.BlockResource:
			if r := b.Resource; r != nil && r.Text != "" {
				text(fmt.Sprintf("<file path=%q>\n%s\n</file>", resourceName(r.URI), r.Text))
			}
		case acp.BlockResourceLink:
			if strings.HasPrefix(b.MimeType, "image/") {
				if p := filePath(b.URI); p != "" {
					out = append(out, map[string]any{"type": "localImage", "path": p})
					continue
				}
			}
			text("File: " + resourceName(b.URI))
		}
	}
	return out
}

// filePath is the path of a file:// URI, "" for other URIs.
func filePath(uri string) string {
	u, err := url.Parse(uri)
	if err != nil || u.Scheme != "file" {
		return ""
	}
	return u.Path
}

func resourceName(uri string) string {
	if p := filePath(uri); p != "" {
		return p
	}
	return uri
}
