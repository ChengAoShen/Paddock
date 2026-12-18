package agentcfg

import "paddock/internal/permmode"

// What agentd needs to run a program as a conversation: the program's own
// modes, its terminal interface and how its ACP command starts are in its
// Agent (one file per program); agentd reads them here and keeps no list
// of its own.

// ModeMap maps Paddock's permission modes (ask, edit, plan, auto, bypass)
// to a program's own ACP mode ids: the first id of each list the agent
// offers is used.
//
// By default Paddock enforces edit and bypass itself: the agent stays in
// its asking mode (Ask) so every request still reaches Paddock, which
// approves what the mode allows (and, in edit, keeps the
// dangerous-operation guard in force). With OwnModes, edit and bypass switch
// the agent to its own modes (acceptEdits / bypassPermissions,
// workspace-write / full-access): the agent then approves by itself and
// the guard only sees what it still asks about. Auto is the agent's own
// when it offers it (Claude Code decides what is risky), except under
// PaddockAuto; otherwise the agent stays in Ask and Paddock's guard
// decides.
type ModeMap struct {
	Ask    []string `json:"ask,omitempty"`
	Edit   []string `json:"edit,omitempty"`
	Plan   []string `json:"plan,omitempty"`
	Bypass []string `json:"bypass,omitempty"`
	Auto   []string `json:"auto,omitempty"`
	// OwnModes: the program runs its own edit and bypass modes
	// (docs/权限与通讯.md): direct, and for Claude Code and Codex through
	// the pool too (0.0.23).
	OwnModes bool `json:"native,omitempty"`
	// PaddockAuto: Paddock's auto is not the program's own auto mode
	// (agentd sets it for Claude Code and Codex through the pool: their
	// own auto asks a model, which spends quota); the program stays in Ask
	// and Paddock's rule check and dangerous-operation guard decide.
	PaddockAuto bool `json:"-"`
	// AskReadOnly: the program's asking mode is read-only, not one that
	// asks before each step (Devin). Paddock can't enforce its edit and
	// bypass modes from it, so a reject rule can't hold there.
	AskReadOnly bool `json:"ask_read_only,omitempty"`
	// PlanOption is a config option of the agent that is its planning
	// switch, where planning is not one of its modes (Codex's
	// collaboration mode): set to On in plan, to Off in any other mode.
	PlanOption *PlanOption `json:"plan_option,omitempty"`
}

// List is the program's modes for Paddock's permission mode pm (a
// permmode name); nil for none, or a nil map.
func (mm *ModeMap) List(pm string) []string {
	if mm == nil {
		return nil
	}
	switch pm {
	case permmode.Ask:
		return mm.Ask
	case permmode.Edit:
		return mm.Edit
	case permmode.Plan:
		return mm.Plan
	case permmode.Bypass:
		return mm.Bypass
	case permmode.Auto:
		return mm.Auto
	}
	return nil
}

// PlanOption names a select config option and its two values.
type PlanOption struct {
	ID  string `json:"id"`
	On  string `json:"on"`
	Off string `json:"off"`
}

// TUI says how to run an agent's own interface in a terminal, continuing
// a session's conversation. In the argument lists "{session}" becomes the
// agent's session id (the ACP session id: Paddock's drivers and the
// adapters use the agent's own conversation id), "{model}" the session's model, "{gateway}"
// Paddock's gateway URL and "{paddock}" the Paddock session id.
type TUI struct {
	Command string   `json:"command"`
	Args    []string `json:"args,omitempty"`
	// Resume continues the conversation {session}; empty when the agent
	// cannot resume one by id.
	Resume []string `json:"resume,omitempty"`
	// New starts a new conversation with the id {session} that Paddock
	// picks (so conversation mode can load it later).
	New []string `json:"new,omitempty"`
	// Model picks the model (when the session has one).
	Model []string `json:"model,omitempty"`
	// Gateway points the agent at Paddock's gateway when the session goes
	// through it (on top of the agent's GatewayEnv, which applies too).
	Gateway []string `json:"gateway,omitempty"`
	// Env is added to the agent's environment.
	Env map[string]string `json:"env,omitempty"`
}

// Runs reports whether agentd can run a as a conversation: through its
// ACP command, or through Paddock's driver of its own protocol (Native).
func (a *Agent) Runs() bool { return len(a.ACP) > 0 || a.Native != "" }

// InstallText says how to get what runs a: ACPInstall, else its first
// installer's command.
func (a *Agent) InstallText() string {
	if a.ACPInstall != "" {
		return a.ACPInstall
	}
	if len(a.Install) > 0 {
		return a.Install[0].Cmd
	}
	return ""
}
