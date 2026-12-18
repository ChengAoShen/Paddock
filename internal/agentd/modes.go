package agentd

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"paddock/internal/acp"
	"paddock/internal/agentcfg"
	"paddock/internal/permmode"
)

// Paddock's permission modes (CONCEPTS-愿景-2026-11 (git history) §5.5).
const (
	ModeAsk    = "ask"    // 每步询问: every request goes to the person (unless a rule answers it)
	ModeEdit   = "edit"   // 自动允许编辑: edits and reads inside the workspace are allowed
	ModePlan   = "plan"   // 只读规划: the agent plans; anything that is not read-only is refused
	ModeBypass = "bypass" // bypass: everything runs; the guard asks nothing, reject rules still refuse
	// 自动: the agent runs and only risky steps ask. An agent with an auto
	// mode of its own (ModeMap.Auto) decides itself and asks what it finds
	// risky, except Claude Code and Codex through the pool (PaddockAuto:
	// theirs asks a model); for any other Paddock allows everything but
	// what a rule refuses or the dangerous-operation guard flags.
	ModeAuto = "auto"
)

// Modes lists the permission modes.
var Modes = []string{ModeAsk, ModeEdit, ModePlan, ModeAuto, ModeBypass}

// NormalizeMode maps a mode name or alias (Paddock's, a program's, the
// app's words in English or Chinese) to a permission mode ("" if it is
// none of them: then it is taken as the agent's own mode id). The one
// table is internal/permmode.
func NormalizeMode(s string) string { return permmode.Normalize(s) }

// normalizeFor is NormalizeMode for agent a: an id that is one of a's own
// modes for another permission mode (Codex's older "auto", its
// workspace-write) reads as that mode, not as Paddock's auto.
func normalizeFor(a Agent, s string) string {
	pm := NormalizeMode(s)
	if pm == ModeAuto && a.Modes != nil && !slices.Contains(a.Modes.Auto, strings.TrimSpace(s)) {
		if u := unifiedFor(a, strings.TrimSpace(s), nil); u != "" && u != ModeAuto {
			return u
		}
	}
	return pm
}

// ModeMap maps Paddock's permission modes to an agent's own ACP modes
// (agentcfg.ModeMap, set in each program's file there).
type ModeMap = agentcfg.ModeMap

// withModeEnforcement is a for a session with meta. A program that runs
// its own modes (OwnModes) does so direct; through the gateway:
//   - Claude Code and Codex (launch-wired, 0.0.23) keep their own edit and
//     bypass modes, but auto is Paddock's (PaddockAuto): their own auto
//     asks a model on every risky step, which spends quota;
//   - any other program (wired through its own config) is enforced by
//     Paddock, as before.
//
// Reject rules hold in every mode: Claude Code asks Paddock from a
// PreToolUse hook (native/claude rulehook.go); a Codex session that a
// reject rule could reach is enforced by Paddock (Session.enforce).
func withModeEnforcement(a Agent, meta Meta) Agent {
	if a.Modes == nil || !a.Modes.OwnModes || !meta.Gateway {
		return a
	}
	mm := *a.Modes
	if agentcfg.LaunchWired(a.ID) {
		mm.PaddockAuto = true
	} else {
		mm.OwnModes = false
	}
	a.Modes = &mm
	return a
}

// modeAgent is the session's agent as its modes are run now: its own
// edit and bypass modes off while Paddock enforces them so reject rules
// hold (enforce: a Codex session a reject rule could reach).
func (s *Session) modeAgent() Agent {
	a := s.agent
	if s.enforce.Load() && a.Modes != nil && a.Modes.OwnModes {
		mm := *a.Modes
		mm.OwnModes = false
		a.Modes = &mm
	}
	return a
}

// PlanOption names a select config option and its two values
// (agentcfg.PlanOption).
type PlanOption = agentcfg.PlanOption

// syncPlan sets the agent's planning option to match permission mode pm,
// when the agent has one (ModeMap.PlanOption) and it is not already so. It
// reports whether it changed the option.
func (s *Session) syncPlan(ctx context.Context, c *acp.Client, sid, pm string) bool {
	if s.agent.Modes == nil || s.agent.Modes.PlanOption == nil || c == nil || sid == "" {
		return false
	}
	po := s.agent.Modes.PlanOption
	want := po.Off
	if pm == ModePlan {
		want = po.On
	}
	for _, o := range c.ConfigOptions(sid) {
		if o.ID != po.ID {
			continue
		}
		has := false
		for _, v := range o.Flat() {
			has = has || v.Value == want
		}
		if !has || o.Current() == want {
			return false
		}
		if err := c.SetConfigOption(ctx, sid, o.ID, want); err != nil {
			s.publish(EventNotice, map[string]string{"message": o.Name + " not set: " + err.Error()})
			return false
		}
		return true
	}
	return false
}

// modeWords guess an unknown agent's modes from their ids and names.
var modeWords = map[string][]string{
	ModePlan:   {"plan", "architect", "readonly", "read-only", "read_only", "research"},
	ModeBypass: {"bypass", "yolo", "full", "danger", "dontask", "never"},
	ModeEdit:   {"acceptedits", "accept", "edit", "auto", "write", "workspace"},
	ModeAsk:    {"default", "ask", "manual", "normal", "on-request", "suggest", "code", "standard"},
}

// pick finds the first of ids in avail (all ids when avail is unknown).
func pick(ids []string, avail []acp.SessionMode) string {
	for _, id := range ids {
		if len(avail) == 0 {
			return id
		}
		for _, a := range avail {
			if a.ID == id {
				return id
			}
		}
	}
	return ""
}

func guess(pm string, avail []acp.SessionMode) string {
	for _, w := range modeWords[pm] {
		for _, a := range avail {
			s := strings.ToLower(a.ID + " " + a.Name)
			if strings.Contains(s, w) {
				return a.ID
			}
		}
	}
	return ""
}

// ownModeID is the agent's own id for permission mode pm (what OwnModes// mapping would set), from the map or by guessing.
func ownModeID(a Agent, pm string, avail []acp.SessionMode) string {
	if id := pick(a.Modes.List(pm), avail); id != "" {
		return id
	}
	if len(avail) == 0 {
		return ""
	}
	return guess(pm, avail)
}

// agentModeFor is the agent mode Paddock sets for permission mode pm.
func agentModeFor(a Agent, pm string, avail []acp.SessionMode) string {
	switch pm {
	case ModeEdit, ModeBypass:
		if a.Modes != nil && a.Modes.OwnModes {
			if id := ownModeID(a, pm, avail); id != "" {
				return id
			}
		}
		return ownModeID(a, ModeAsk, avail)
	case ModePlan:
		if id := ownModeID(a, ModePlan, avail); id != "" {
			return id
		}
		return ownModeID(a, ModeAsk, avail)
	case ModeAuto:
		if id := nativeAuto(a, avail); id != "" {
			return id
		}
	}
	return ownModeID(a, ModeAsk, avail)
}

// nativeAuto is the agent's own auto mode, when it offers one now (Claude
// Code offers it only for some models and plans: only a mode the agent
// lists counts, never a guess).
func nativeAuto(a Agent, avail []acp.SessionMode) string {
	if len(avail) == 0 || a.Modes != nil && a.Modes.PaddockAuto {
		return ""
	}
	return pick(a.Modes.List(ModeAuto), avail)
}

// agentDecidesAuto: in auto, the agent is in its own auto mode (agentMode
// is its current mode id), so what it still asks is what it found risky.
func agentDecidesAuto(a Agent, agentMode string) bool {
	return agentMode != "" && slices.Contains(a.Modes.List(ModeAuto), agentMode)
}

// hasNativePlan: the agent has a planning mode of its own.
func hasNativePlan(a Agent, avail []acp.SessionMode) bool {
	if a.Modes != nil && len(a.Modes.Plan) > 0 {
		id := pick(a.Modes.Plan, avail)
		// Codex's read-only is not planning: it still asks to write.
		return id != "" && id != pick(a.Modes.Ask, avail)
	}
	return guess(ModePlan, avail) != "" && guess(ModePlan, avail) != guess(ModeAsk, avail)
}

// unifiedFor maps an agent mode id back to a permission mode ("" when it
// cannot tell).
func unifiedFor(a Agent, id string, avail []acp.SessionMode) string {
	if id == "" {
		return ""
	}
	for _, pm := range []string{ModePlan, ModeBypass, ModeAuto, ModeEdit, ModeAsk} {
		for _, x := range a.Modes.List(pm) {
			if x == id {
				if pm == ModePlan && pick(a.Modes.Ask, nil) == id {
					return ModeAsk
				}
				return pm
			}
		}
	}
	// Another agent's own "auto" is not Paddock's auto (Codex's older
	// auto is its workspace-write): the words below read it.
	if pm := NormalizeMode(id); pm != "" && pm != ModeAuto {
		return pm
	}
	low := strings.ToLower(id)
	for _, pm := range []string{ModePlan, ModeBypass, ModeEdit, ModeAsk} {
		for _, w := range modeWords[pm] {
			if strings.Contains(low, w) {
				return pm
			}
		}
	}
	return ""
}

// ModeRequest is a pending mode request: an agent asked for a mode
// (request_mode on the `paddock` MCP bus, or its own way such as Claude
// Code's ExitPlanMode).
type ModeRequest struct {
	Mode     string `json:"mode"`               // the permission mode asked for
	From     string `json:"from"`               // the mode now
	Reason   string `json:"reason,omitempty"`   // why (the plan, for ExitPlanMode)
	Duration string `json:"duration,omitempty"` // how long ("" = until the task ends or it is revoked)
	Source   string `json:"source"`             // tool (request_mode) | agent (the agent's own request)
	// Options, for the agent's own request, maps the permission modes it
	// can switch to onto its option ids.
	Options map[string]string `json:"options,omitempty"`
}

// ModeGrant is a mode switched to for a while (an approved mode request):
// at Until (or when the task ends, or on revoke) Paddock switches back to
// Previous. Grants do not survive the session stopping or agentd
// restarting: the session comes back in Previous.
type ModeGrant struct {
	Mode     string    `json:"mode"`
	Previous string    `json:"previous"`
	Reason   string    `json:"reason,omitempty"`
	Until    time.Time `json:"until,omitzero"`
	Approval string    `json:"approval,omitempty"`
	Granted  time.Time `json:"granted"`
}

// ModeEvent is the data of a "mode" event.
type ModeEvent struct {
	PermissionMode string     `json:"permission_mode"`
	AgentMode      string     `json:"agent_mode,omitempty"`
	Previous       string     `json:"previous,omitempty"`
	Grant          *ModeGrant `json:"grant,omitempty"`
	// Cause: set (an API call), grant (an approved request), expire,
	// revoke, task_done, agent (the agent switched itself), start.
	Cause string `json:"cause"`
}

// ModeSetRequest switches a session's mode (POST /v1/sessions/{id}/mode).
type ModeSetRequest struct {
	// Mode is a permission mode (ask, edit, plan, auto, bypass) or the agent's
	// own mode id.
	Mode string `json:"mode"`
	// Duration makes it temporary (a grant): "30m", "2h", minutes as a
	// number; empty is until changed.
	Duration string `json:"duration,omitempty"`
	Reason   string `json:"reason,omitempty"`
	// Plan turns the plan switch on or off (Mode is then the mode beneath
	// it, optional): off goes back to the mode it was on, without asking.
	Plan *bool `json:"plan,omitempty"`
}

// ModeAskRequest is what request_mode sends.
type ModeAskRequest struct {
	Mode     string `json:"mode"`
	Reason   string `json:"reason"`
	Duration string `json:"duration,omitempty"`
}

// ModeResult answers a mode request.
type ModeResult struct {
	Approved bool       `json:"approved"`
	Mode     string     `json:"mode"`
	Until    *time.Time `json:"until,omitempty"`
	Reason   string     `json:"reason,omitempty"` // the deny reason
	Approval string     `json:"approval,omitempty"`
}

// MaxGrant caps a mode grant.
const MaxGrant = 24 * time.Hour

// ParseGrant reads a duration: "30m", "1h30m", a number of minutes, or
// ""/"task" for until the task ends.
func ParseGrant(s string) (time.Duration, error) {
	s = strings.TrimSpace(strings.ToLower(s))
	if s == "" || s == "task" || s == "0" {
		return 0, nil
	}
	if n, err := strconv.ParseFloat(s, 64); err == nil {
		s = fmt.Sprintf("%gm", n)
	}
	s = strings.TrimSuffix(strings.TrimSuffix(s, "in"), "utes") // 30min, 30minutes
	d, err := time.ParseDuration(s)
	if err != nil {
		return 0, fmt.Errorf("bad duration %q (e.g. 30m, 2h, or minutes)", s)
	}
	if d < 0 {
		return 0, errors.New("negative duration")
	}
	return min(d, MaxGrant), nil
}
