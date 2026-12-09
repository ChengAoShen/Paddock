package client

import "strings"

// PermMode reads a member's mode as one of Modes (ask, edits, plan,
// bypass): Paddock's own id, or a program's own id as the Hub reads it
// (internal/agentd NormalizeMode and ModeMap: Claude Code's default /
// acceptEdits / plan / bypassPermissions, Codex's read-only / auto /
// full-access). "" when it is none of them.
func PermMode(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "ask", "default", "manual", "read-only", "readonly":
		return "ask"
	case "edit", "edits", "acceptedits", "auto-edit", "auto", "workspace-write":
		return "edits"
	case "plan", "read-only-plan":
		return "plan"
	case "bypass", "bypasspermissions", "full-access", "agent-full-access", "full-auto", "yolo":
		return "bypass"
	}
	return ""
}

// hubMode is a member's mode as the Hub takes it at creation: Paddock's
// id (edit for the page's edits), or a program's own id as given (the Hub
// reads those too).
func hubMode(m string) string { return agentdMode(m) }

// legacyMode is the mode an old client's page-wide Permission gave a
// member that had none of its own ("auto-edit": edit).
func legacyMode(permission string) string {
	if permission == "auto-edit" {
		return "edit"
	}
	return ""
}
