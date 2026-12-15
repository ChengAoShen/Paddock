package graph

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// The formatting helpers of lib.ts and canvas_nodes.tsx the graph needs.

var pathRe = regexp.MustCompile(`\b(?:https?://)?[\w@.~+-]+(?:/[\w@.~%+=-]*){2,}`)

// ShortPaths cuts a status line's paths and links to what tells them
// apart (lib.ts shortPaths): internal/auth/passkey.go → passkey.go,
// https://github.com/a/b/pull/3 → github.com/…/3.
func ShortPaths(s string) string {
	return pathRe.ReplaceAllStringFunc(s, func(m string) string {
		url := ""
		if strings.HasPrefix(m, "http://") || strings.HasPrefix(m, "https://") {
			url = m[strings.Index(m, "//")+2:]
		}
		src := m
		if url != "" {
			src = url
		}
		var parts []string
		for _, p := range strings.Split(src, "/") {
			if p != "" {
				parts = append(parts, p)
			}
		}
		if url != "" {
			if len(parts) > 2 {
				return parts[0] + "/…/" + parts[len(parts)-1]
			}
			return strings.Join(parts, "/")
		}
		if len(parts) == 0 {
			return m
		}
		return parts[len(parts)-1]
	})
}

func money(usd float64) string {
	if usd >= 100 {
		return fmt.Sprintf("$%.0f", usd)
	}
	return fmt.Sprintf("$%.2f", usd)
}

func tokens(n int64) string {
	switch {
	case n >= 1e7:
		return fmt.Sprintf("%.0fM", float64(n)/1e6)
	case n >= 1e6:
		return fmt.Sprintf("%.1fM", float64(n)/1e6)
	case n >= 1e4:
		return fmt.Sprintf("%.0fk", float64(n)/1e3)
	case n >= 1e3:
		return fmt.Sprintf("%.1fk", float64(n)/1e3)
	}
	return fmt.Sprint(n)
}

func wide(r rune) bool {
	return r >= 0x2e80 && r <= 0x9fff || r >= 0xac00 && r <= 0xd7af || r >= 0xf900 && r <= 0xfaff || r >= 0xff00 && r <= 0xffef
}

// clipName keeps at most 12 CJK characters or 20 Latin letters.
func clipName(s string) string {
	w := 0.0
	for j, r := range s {
		if wide(r) {
			w++
		} else {
			w += 0.6
		}
		if w > 12.01 {
			return strings.TrimRight(s[:j], " ") + "…"
		}
	}
	return s
}

var vendorColors = map[string]string{
	"claude": "#d97757", "claudecode": "#d97757", "anthropic": "#d97757", "openai": "#10a37f", "codex": "#10a37f", "chatgpt": "#10a37f",
	"gemini": "#4c7cf3", "geminicli": "#4c7cf3", "antigravity": "#4c7cf3", "google": "#4c7cf3", "githubcopilot": "#24292f", "copilot": "#24292f",
	"zhipu": "#3859ff", "zai": "#3859ff", "glm": "#3859ff", "minimax": "#e8336e", "hunyuan": "#0052d9", "kimi": "#111111", "moonshot": "#111111",
	"volcengine": "#3c6df0", "doubao": "#3c6df0", "deepseek": "#4d6bfe", "qwen": "#615ced", "bailian": "#615ced", "opencode": "#6e6e73",
	"xai": "#111111", "grok": "#111111", "mistral": "#fa520f", "openrouter": "#6467f2", "ollama": "#111111", "stepfun": "#005aff",
}

// vendorColor is a vendor's color (ui.tsx vendorColor), the accent for others.
func vendorColor(k *nui.Tokens, icon string) ui.Color {
	if h, ok := vendorColors[strings.ToLower(icon)]; ok {
		return ui.Hex(h)
	}
	return k.Accent
}

// stateWords are a status's words (canvas_nodes.tsx stateWord), English.
var stateWords = map[string]string{
	"running": "Running", "starting": "Starting", "error": "Error", "done": "Done", "idle": "Idle", "queued": "Queued",
	"stopped": "Stopped", "waiting": "Waiting for approval",
}

func stateWord(s string) string {
	if w, ok := stateWords[s]; ok {
		return nui.T(w)
	}
	return s
}

// modelLine is a card's model row: the model, how the session reaches it
// (the quota pool, its vendor's accounts, direct), and the machine when it
// isn't this one (unless noDevice): from a phone or another computer the
// Hub's agents run elsewhere too.
func modelLine(a *client.Agent, w *client.Workspace, noDevice bool) string {
	var parts []string
	if a.Model != "" {
		parts = append(parts, a.Model)
	} else {
		parts = append(parts, nui.T("agent's own model"))
	}
	if a.Role != client.RoleSubagent {
		parts = append(parts, nui.RouteLabel(*a))
	}
	if !noDevice && a.Device != "" && !nui.IsHere(w, a.Device) {
		parts = append(parts, nui.MachineName(a.Device))
	}
	return strings.Join(parts, " · ")
}

// nameOf names a message's end.
func nameOf(w *client.Workspace, id string) string {
	switch id {
	case "you":
		return nui.T("You")
	case "*":
		return nui.T("Everyone")
	}
	for i := range w.Agents {
		if w.Agents[i].ID == id {
			return nui.RoleName(w.Agents[i])
		}
	}
	return id
}

// baseKey is a tree's key without its region (folding and pinning go by the task).
func baseKey(k string) string {
	if i := strings.IndexByte(k, '@'); i >= 0 {
		return k[:i]
	}
	return k
}
