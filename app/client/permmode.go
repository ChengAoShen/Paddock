package client

import (
	"strings"

	"paddock/internal/permmode"
)

// PermMode reads a member's mode as one of Modes (ask, edits, plan, auto,
// bypass): Paddock's own id, a program's own id or the app's words, read
// through the one table the Hub uses too (internal/permmode). "" when it
// is none of them.
func PermMode(s string) string { return clientMode(permmode.Normalize(s)) }

// PermModeFor is PermMode for a program's agent: Codex's own "auto" (its
// older workspace-write) is edits, not Paddock's auto.
func PermModeFor(program, s string) string {
	if program == "codex" && strings.EqualFold(strings.TrimSpace(s), "auto") {
		return "edits"
	}
	return PermMode(s)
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

// Modes are the four modes (ask, edits, auto, bypass) and plan, a switch
// over one of them: SetMode "plan" turns it on over the mode the agent is
// in, PlanOff+<mode> turns it off, back to that mode.
var Modes = []string{"ask", "edits", "plan", "auto", "bypass"}

// PlanOff, followed by the mode beneath (Agent.PlanOver), is SetMode's
// mode that turns the plan switch off.
const PlanOff = "plan_off:"
