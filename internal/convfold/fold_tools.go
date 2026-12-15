package convfold

import (
	"encoding/json"
	"fmt"
	"strings"
)

// term is the output kept for an ACP terminal.
func (c *Conv) term(id string) *termOutput {
	tm := c.terms[id]
	if tm == nil {
		if len(c.terms) >= 64 {
			clear(c.terms) // old terminals' output is in their tool calls
		}
		tm = &termOutput{}
		c.terms[id] = tm
	}
	return tm
}

// toolOf converts an ACP tool call. Text marked as more output
// (_meta.paddock.append) is to add to the call's (mergeTool); a terminal
// in the content is named, for its output to be shown (conversation.term).
func ToolOf(tc AgentdToolCall) *ToolCall {
	t := &ToolCall{ID: tc.ToolCallID, Title: tc.Title, Kind: tc.Kind, Status: tc.Status, Ended: tc.Meta.Paddock.Ended, more: tc.Meta.Paddock.Append}
	for _, l := range tc.Locations {
		t.Locations = append(t.Locations, l.Path)
	}
	// A call's input and output were kept whole, unlike an item's text:
	// a file written whole (its content in the input) or read whole (in
	// the output) stayed in memory at its size for as long as the item
	// was in the window. They keep MaxItemText, as the text does.
	if len(tc.RawInput) > 0 && string(tc.RawInput) != "null" {
		t.Input = capHead(compactJSON(tc.RawInput))
	}
	if len(tc.RawOutput) > 0 && string(tc.RawOutput) != "null" {
		t.Output = CapText(compactJSON(tc.RawOutput))
	}
	for _, raw := range tc.Content {
		var c struct {
			Type     string `json:"type"`
			Path     string `json:"path"`
			OldText  string `json:"oldText"`
			NewText  string `json:"newText"`
			Terminal string `json:"terminalId"`
			Content  struct {
				Type     string `json:"type"`
				Text     string `json:"text"`
				Data     string `json:"data"`
				MimeType string `json:"mimeType"`
			} `json:"content"`
		}
		_ = json.Unmarshal(raw, &c)
		switch c.Type {
		case "diff":
			t.Diff += UnifiedDiff(c.Path, c.OldText, c.NewText)
		case "terminal":
			t.term = c.Terminal
		case "content":
			if c.Content.Type == "image" {
				if im, ok := imageOf(c.Content.Data, c.Content.MimeType, nil); ok {
					t.Images = append(t.Images, im)
				}
			}
			if c.Content.Text != "" {
				if t.Output != "" && !t.more {
					t.Output += "\n"
				}
				t.Output += c.Content.Text
			}
		}
	}
	t.Output = CapText(t.Output)
	t.Diff = capDiff(t.Diff)
	return t
}

func mergeTool(dst, src *ToolCall) {
	if src.Title != "" {
		dst.Title = src.Title
	}
	if src.Kind != "" {
		dst.Kind = src.Kind
	}
	if src.Status != "" {
		dst.Status = src.Status
	}
	if src.Ended != "" {
		dst.Ended = src.Ended
	} else if src.Status == "completed" || src.Status == "failed" {
		dst.Ended = "" // its own end came after all: it tells how it went
	}
	if src.Input != "" {
		dst.Input = src.Input
	}
	if src.Output != "" {
		if src.more {
			dst.Output = CapText(dst.Output + src.Output)
		} else {
			dst.Output = src.Output
		}
	}
	if src.term != "" {
		dst.term = src.term
	}
	if len(src.Images) > 0 {
		dst.Images = src.Images
	}
	if src.Diff != "" {
		dst.Diff = src.Diff
	}
	if len(src.Locations) > 0 {
		dst.Locations = src.Locations
	}
}

func (c *Conv) noteFiles(tc AgentdToolCall) {
	for _, raw := range tc.Content {
		var d struct {
			Type    string  `json:"type"`
			Path    string  `json:"path"`
			OldText *string `json:"oldText"`
			NewText string  `json:"newText"`
		}
		if json.Unmarshal(raw, &d) != nil || d.Type != "diff" || d.Path == "" {
			continue
		}
		f, ok := c.files[d.Path]
		if !ok {
			f = &ChangedFile{Path: d.Path, Status: "modified"}
			c.files[d.Path] = f
			c.order = append(c.order, d.Path)
		}
		old := ""
		if d.OldText == nil || *d.OldText == "" {
			f.Status = "added"
		} else {
			old = *d.OldText
		}
		add, del := lineDelta(old, d.NewText)
		f.Added += add
		f.Removed += del
	}
}

func (c *Conv) changedFiles() []ChangedFile {
	out := make([]ChangedFile, 0, len(c.order))
	for _, p := range c.order {
		out = append(out, *c.files[p])
	}
	return out
}

func compactJSON(b json.RawMessage) string {
	var v any
	if json.Unmarshal(b, &v) != nil {
		return string(b)
	}
	// A command's argv or a single command string reads better plain.
	if m, ok := v.(map[string]any); ok {
		if cmd, ok := m["command"]; ok {
			switch x := cmd.(type) {
			case string:
				return x
			case []any:
				parts := make([]string, 0, len(x))
				for _, p := range x {
					parts = append(parts, fmt.Sprint(p))
				}
				return strings.Join(parts, " ")
			}
		}
	}
	out, _ := json.MarshalIndent(v, "", "  ")
	return string(out)
}

// lineDelta counts lines added and removed between two texts, by a
// simple multiset comparison (enough for a summary).
func lineDelta(old, new string) (added, removed int) {
	count := map[string]int{}
	if old != "" {
		for _, l := range strings.Split(old, "\n") {
			count[l]++
		}
	}
	for _, l := range strings.Split(new, "\n") {
		if count[l] > 0 {
			count[l]--
		} else {
			added++
		}
	}
	for _, n := range count {
		removed += n
	}
	return
}

// UnifiedDiff renders a whole-file replacement as a unified diff with
// common prefix and suffix lines as context.
func UnifiedDiff(path, old, new string) string {
	a, b := splitLines(old), splitLines(new)
	pre := 0
	for pre < len(a) && pre < len(b) && a[pre] == b[pre] {
		pre++
	}
	suf := 0
	for suf < len(a)-pre && suf < len(b)-pre && a[len(a)-1-suf] == b[len(b)-1-suf] {
		suf++
	}
	ctx := 3
	start := max(pre-ctx, 0)
	endA, endB := min(len(a)-suf+ctx, len(a)), min(len(b)-suf+ctx, len(b))
	var sb strings.Builder
	from := "a/" + path
	if old == "" {
		from = "/dev/null"
	}
	fmt.Fprintf(&sb, "--- %s\n+++ b/%s\n@@ -%d,%d +%d,%d @@\n", from, path, start+1, endA-start, start+1, endB-start)
	for i := start; i < pre; i++ {
		sb.WriteString(" " + a[i] + "\n")
	}
	for i := pre; i < len(a)-suf; i++ {
		sb.WriteString("-" + a[i] + "\n")
	}
	for i := pre; i < len(b)-suf; i++ {
		sb.WriteString("+" + b[i] + "\n")
	}
	for i := len(a) - suf; i < endA; i++ {
		sb.WriteString(" " + a[i] + "\n")
	}
	return sb.String()
}

func splitLines(s string) []string {
	if s == "" {
		return nil
	}
	return strings.Split(strings.TrimSuffix(s, "\n"), "\n")
}
