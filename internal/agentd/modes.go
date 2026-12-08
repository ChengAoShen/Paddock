package agentd

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"paddock/internal/acp"
)

// Paddock's permission modes (docs/CONCEPTS.md §5.5).
const (
	ModeAsk    = "ask"    // 每步询问: every request goes to the person (unless a rule answers it)
	ModeEdit   = "edit"   // 自动允许编辑: edits and reads inside the workspace are allowed
	ModePlan   = "plan"   // 只读规划: the agent plans; anything that is not read-only is refused
	ModeBypass = "bypass" // bypass: everything is allowed except what the guard flags
)

// Modes lists the permission modes.
var Modes = []string{ModeAsk, ModeEdit, ModePlan, ModeBypass}

// NormalizeMode maps a mode name or alias to a permission mode ("" if it
// is none of them: then it is taken as the agent's own mode id).
func NormalizeMode(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "ask", "default", "manual", "每步询问", "询问":
		return ModeAsk
	case "edit", "edits", "acceptedits", "accept_edits", "auto-edit", "auto_edit", "autoedit", "自动允许编辑", "自动编辑":
		return ModeEdit
	case "plan", "planning", "read-only-plan", "只读规划", "规划":
		return ModePlan
	case "bypass", "bypasspermissions", "yolo", "full-access", "full_access", "agent-full-access", "全部自动允许", "全自动":
		return ModeBypass
	}
	return ""
}

// ModeMap maps the permission modes to an agent's own ACP mode ids: the
// first id of each list the agent offers is used.
//
// By default Paddock enforces edit and bypass itself: the agent stays in
// its asking mode (Ask) so every request still reaches Paddock, which
// approves what the mode allows and keeps the dangerous-operation guard
// in force. With Native, edit and bypass switch the agent to its own
// modes (acceptEdits / bypassPermissions, workspace-write /
// full-access): the agent then approves by itself and the guard only sees
// what it still asks about.
type ModeMap struct {
	Ask    []string `json:"ask,omitempty"`
	Edit   []string `json:"edit,omitempty"`
	Plan   []string `json:"plan,omitempty"`
	Bypass []string `json:"bypass,omitempty"`
	Native bool     `json:"native,omitempty"`
	// PlanOption is a config option of the agent that is its planning
	// switch, where planning is not one of its modes (Codex's
	// collaboration mode): set to On in plan, to Off in any other mode.
	PlanOption *PlanOption `json:"plan_option,omitempty"`
}

// PlanOption names a select config option and its two values.
type PlanOption struct {
	ID  string `json:"id"`
	On  string `json:"on"`
	Off string `json:"off"`
}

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

func (mm *ModeMap) list(pm string) []string {
	if mm == nil {
		return nil
	}
	switch pm {
	case ModeAsk:
		return mm.Ask
	case ModeEdit:
		return mm.Edit
	case ModePlan:
		return mm.Plan
	case ModeBypass:
		return mm.Bypass
	}
	return nil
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

// nativeMode is the agent's own id for permission mode pm (what a native
// mapping would set), from the map or by guessing.
func nativeMode(a Agent, pm string, avail []acp.SessionMode) string {
	if id := pick(a.Modes.list(pm), avail); id != "" {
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
		if a.Modes != nil && a.Modes.Native {
			if id := nativeMode(a, pm, avail); id != "" {
				return id
			}
		}
		return nativeMode(a, ModeAsk, avail)
	case ModePlan:
		if id := nativeMode(a, ModePlan, avail); id != "" {
			return id
		}
		return nativeMode(a, ModeAsk, avail)
	}
	return nativeMode(a, ModeAsk, avail)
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
	for _, pm := range []string{ModePlan, ModeBypass, ModeEdit, ModeAsk} {
		for _, x := range a.Modes.list(pm) {
			if x == id {
				if pm == ModePlan && pick(a.Modes.Ask, nil) == id {
					return ModeAsk
				}
				return pm
			}
		}
	}
	if pm := NormalizeMode(id); pm != "" {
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
	// Mode is a permission mode (ask, edit, plan, bypass) or the agent's
	// own mode id.
	Mode string `json:"mode"`
	// Duration makes it temporary (a grant): "30m", "2h", minutes as a
	// number; empty is until changed.
	Duration string `json:"duration,omitempty"`
	Reason   string `json:"reason,omitempty"`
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

// ---- policy ----

// decide answers a request without the person when the session's mode or
// a rule says so; nil means ask. Guard hits and questions always ask.
func (m *Manager) decide(meta Meta, a *Approval, agent Agent, avail []acp.SessionMode) *verdict {
	if a.Type != ApprovalPermission {
		return nil
	}
	auto := func(kind, by, reason, rule string) *verdict {
		o, ok := acp.PickOption(a.Options, kind)
		if !ok {
			return nil
		}
		return &verdict{outcome: acp.Selected(o.OptionID),
			res: Resolution{ID: a.ID, Type: a.Type, Outcome: "selected", OptionID: o.OptionID, Kind: o.Kind, Auto: true, By: by, Reason: reason, Rule: rule}}
	}
	// Reject rules apply even to dangerous requests.
	if rs := m.ruleStore(); rs != nil {
		if rules, err := rs.Rules(); err == nil {
			if r, ok := matchRules(rules, subjectOf(*a, meta)); ok && r.Decision == "reject" {
				_ = rs.TouchRule(r.ID)
				return auto(acp.RejectOnce, "rule", "rule "+r.ID, r.ID)
			}
		}
	}
	if len(a.Danger) > 0 {
		return nil
	}
	pm := meta.PermissionMode
	tool, isPaddock := paddockTool(a)
	if isPaddock && !asksPerson[tool] && (pm == ModeAsk || pm == "" || pm == ModeEdit || pm == ModePlan && busReads[tool]) {
		return auto(acp.AllowOnce, ByPaddock, "Paddock's own tool", "")
	}
	// Asking for the mode the session is already in asks nobody: the call
	// answers so at once (Codex, kept in its read-only sandbox while
	// Paddock enforces edit mode, asks for edit mode it already has).
	if isPaddock && tool == "request_mode" && meta.ModeGrant == nil && NormalizeMode(requestedMode(a)) == cmp.Or(pm, ModeAsk) {
		return auto(acp.AllowOnce, ByPaddock, "Paddock's own tool", "")
	}
	switch {
	case pm == ModePlan && !a.ReadOnly && !hasNativePlan(agent, avail):
		return auto(acp.RejectOnce, "plan", "the session is in read-only planning mode", "")
	case pm == ModeBypass:
		return auto(acp.AllowOnce, "bypass", "bypass mode", "")
	case meta.AutoApprove:
		return auto(acp.AllowOnce, "auto_approve", "auto_approve", "")
	case pm == ModeEdit && (editKinds[a.Kind] || a.ReadOnly) && len(a.Paths) > 0 && allWithin(a.Paths, workspace(meta)):
		return auto(acp.AllowOnce, "auto_edit", "edit mode: inside the workspace", "")
	case pm == ModeEdit && a.ReadOnly && a.Kind != "execute" && len(a.Paths) == 0 && a.Kind != "fetch":
		return auto(acp.AllowOnce, "auto_edit", "edit mode: read-only", "")
	case (pm == ModeAsk || pm == "" || pm == ModeEdit) && readsInside(a, workspace(meta)):
		return auto(acp.AllowOnce, "read_only", "read-only inside the workspace", "")
	}
	if rs := m.ruleStore(); rs != nil {
		if rules, err := rs.Rules(); err == nil {
			if r, ok := matchRules(rules, subjectOf(*a, meta)); ok {
				_ = rs.TouchRule(r.ID)
				kind := acp.AllowOnce
				if r.Decision == "reject" {
					kind = acp.RejectOnce
				}
				return auto(kind, "rule", "rule "+r.ID, r.ID)
			}
		}
	}
	return nil
}

// requestedMode is the mode a request_mode call asks for: its arguments
// are the input (Claude Code) or the input's "arguments" (Codex).
func requestedMode(a *Approval) string {
	var in struct {
		Mode      string `json:"mode"`
		Arguments struct {
			Mode string `json:"mode"`
		} `json:"arguments"`
	}
	_ = json.Unmarshal(a.ToolCall.RawInput, &in)
	return cmp.Or(in.Mode, in.Arguments.Mode)
}

// ByPaddock is a Resolution's By when Paddock let one of its own `paddock`
// tools run: the tools check what an agent may do themselves.
const ByPaddock = "paddock"

// asksPerson are the `paddock` tools whose call itself asks the person
// something (request_mode puts a mode request to them; propose_rule a
// rule card they confirm): their calls are answered as any other call.
var asksPerson = map[string]bool{"request_mode": true, "propose_rule": true}

// busReads are the `paddock` tools that change nothing (reading the team,
// the inbox, the Hub), which go ahead in plan mode too. delegate,
// send_message, report, present and the rest are refused there as any
// other change is (or asked, for an agent with a plan mode of its own).
var busReads = map[string]bool{"list_teammates": true, "read_inbox": true, "wait_for_message": true, "consult": true,
	"overview": true, "list_approvals": true, "read_messages": true, "session_summary": true}

// paddockTool says whether a permission request is a call of one of
// Paddock's own `paddock` MCP tools, and which. Claude Code (its adapter
// and Paddock's driver) names the tool mcp__paddock__<tool> in
// _meta.claudeCode.toolName; Codex (its adapter and Paddock's driver)
// asks for an MCP call with _meta.is_mcp_tool_call, the server and tool
// in its input and no command (codexPaddockCall). A title alone is never
// taken for it; another agent's MCP calls are asked about as before.
func paddockTool(a *Approval) (string, bool) {
	if rest, ok := strings.CutPrefix(metaToolName(a.ToolCall.Meta), "mcp__paddock__"); ok && rest != "" {
		return rest, true
	}
	if !codexPaddockCall(a) {
		return "", false
	}
	var in struct {
		Server string `json:"server"`
		Tool   string `json:"tool"`
	}
	_ = json.Unmarshal(a.ToolCall.RawInput, &in)
	_, titled, _ := strings.Cut(a.Title, ": ")
	switch {
	case in.Server != "" && !strings.EqualFold(in.Server, "paddock"):
		return "", false
	case in.Tool != "":
		return in.Tool, true
	case titled != "":
		return strings.TrimSpace(titled), true
	}
	return "", false
}

// decideSide answers every request of a side thread (Meta.SideOf): no one
// is asked, since a side question must not ask for the person's attention.
// What only reads goes ahead (unless the guard flags it); everything else
// (an edit, a command that is not read-only, a mode or a question) is
// refused, so that a side thread never changes anything.
func decideSide(a *Approval) verdict {
	kind, reason := acp.RejectOnce, "a side question only reads: it must not change anything"
	if a.Type == ApprovalPermission && a.ReadOnly && len(a.Danger) == 0 {
		kind, reason = acp.AllowOnce, "side question: read-only"
	}
	res := Resolution{ID: a.ID, Type: a.Type, Auto: true, By: "side", Reason: reason}
	if o, ok := acp.PickOption(a.Options, kind); ok {
		res.Outcome, res.OptionID, res.Kind = "selected", o.OptionID, o.Kind
		return verdict{outcome: acp.Selected(o.OptionID), res: res}
	}
	res.Outcome = "cancelled"
	return verdict{outcome: acp.Cancelled(), res: res}
}

// decideSecretary answers every request of the Hub's secretary (Meta.Role
// RoleSecretary): no one is asked, since the secretary is there to spare
// the person questions. Its own `paddock` tools go ahead (they check what
// the secretary may do themselves), so do reads, read-only commands and
// edits of the files in its own folder (NOTES.md, its memory), unless the
// guard flags them; everything else is refused, and so is any mode
// request or question: the secretary never changes its own permissions.
func decideSecretary(meta Meta, a *Approval) verdict {
	kind, reason := acp.RejectOnce, "the secretary may only read, keep its notes and use its paddock tools"
	tool, title := strings.ToLower(a.Tool), strings.ToLower(a.Title)
	switch {
	case a.Type != ApprovalPermission || len(a.Danger) > 0:
	case strings.HasPrefix(tool, "mcp__paddock__") || strings.HasPrefix(title, "mcp__paddock__") ||
		(a.Kind == "" || a.Kind == "other") && a.Command == "" && strings.HasPrefix(title, "paddock"),
		codexPaddockCall(a):
		kind, reason = acp.AllowOnce, "secretary: its own tools"
	case a.ReadOnly:
		kind, reason = acp.AllowOnce, "secretary: read-only"
	case editKinds[a.Kind] && a.Kind != "delete" && len(a.Paths) > 0 && allWithin(a.Paths, workspace(meta)):
		kind, reason = acp.AllowOnce, "secretary: its notes"
	}
	res := Resolution{ID: a.ID, Type: a.Type, Auto: true, By: RoleSecretary, Reason: reason}
	if o, ok := acp.PickOption(a.Options, kind); ok {
		res.Outcome, res.OptionID, res.Kind = "selected", o.OptionID, o.Kind
		return verdict{outcome: acp.Selected(o.OptionID), res: res}
	}
	res.Outcome = "cancelled"
	return verdict{outcome: acp.Cancelled(), res: res}
}

// decideAdvisor answers every request of a team's advisor (Meta.Role
// RoleAdvisor): no one is asked, since an advisor must never wait on the
// person, and it never changes anything. Reads and read-only commands
// inside its workspace (the team's project folder) go ahead, unless the
// guard flags them; every edit, every command that is not read-only,
// anything outside, any fetch, any mode request or question is refused.
// It has no `paddock` tools to call.
func decideAdvisor(meta Meta, a *Approval) verdict {
	kind, reason := acp.RejectOnce, "the advisor only reads: it must not change anything"
	if a.Type == ApprovalPermission && len(a.Danger) == 0 && readsInside(a, workspace(meta)) {
		kind, reason = acp.AllowOnce, "advisor: read-only inside the workspace"
	}
	res := Resolution{ID: a.ID, Type: a.Type, Auto: true, By: RoleAdvisor, Reason: reason}
	if o, ok := acp.PickOption(a.Options, kind); ok {
		res.Outcome, res.OptionID, res.Kind = "selected", o.OptionID, o.Kind
		return verdict{outcome: acp.Selected(o.OptionID), res: res}
	}
	res.Outcome = "cancelled"
	return verdict{outcome: acp.Cancelled(), res: res}
}

// codexPaddockCall: Codex (through ACP) asks permission for an MCP tool
// call as kind "execute", titled "<server>: <tool>", with _meta
// is_mcp_tool_call true. It is the secretary's own paddock tool only when
// the meta says it is an MCP call, the server (the meta's, when it names
// one, else the title's) is `paddock`, and nothing in it is a command: a
// shell command merely titled "paddock: ..." is not.
func codexPaddockCall(a *Approval) bool {
	// ExtractFacts reads a command out of the title of any "execute" call:
	// one that only comes from the title, with no command in the input (an
	// MCP call's input names a server, a tool and its arguments), is none.
	cmd := a.Command
	if cmd != "" && cmd == titleCommand(a.Title) && !inputHasCommand(a.ToolCall.RawInput) {
		cmd = ""
	}
	if cmd != "" || len(a.ToolCall.Meta) == 0 {
		return false
	}
	var meta any
	if json.Unmarshal(a.ToolCall.Meta, &meta) != nil {
		return false
	}
	isMCP, server := false, ""
	var walk func(v any)
	walk = func(v any) {
		m, ok := v.(map[string]any)
		if !ok {
			return
		}
		for k, x := range m {
			switch k {
			case "is_mcp_tool_call", "isMcpToolCall":
				if b, _ := x.(bool); b {
					isMCP = true
				}
			case "mcp_server", "mcpServer", "server", "server_name", "serverName":
				if str, ok := x.(string); ok {
					server = strings.ToLower(str)
				}
			default:
				walk(x)
			}
		}
	}
	walk(meta)
	if !isMCP {
		return false
	}
	title := strings.ToLower(a.Title)
	if i := strings.Index(title, ": "); i > 0 {
		if server != "" && server != title[:i] {
			return false
		}
		server = title[:i]
	}
	return server == "paddock"
}

// inputHasCommand says whether a tool call's input carries a command line.
func inputHasCommand(raw json.RawMessage) bool {
	var in map[string]any
	if json.Unmarshal(raw, &in) != nil {
		return false
	}
	for _, k := range []string{"command", "cmd", "commands", "script", "argv"} {
		if v, ok := in[k]; ok && commandString(v) != "" {
			return true
		}
	}
	return false
}

// readsInside: the request only reads, and what it reads is inside the
// workspace. Anything the facts cannot show to be inside (an absolute,
// ~ or .. path argument, a variable or substitution, a redirection from a
// file, a URL) is not: it asks.
func readsInside(a *Approval, ws []string) bool {
	if !a.ReadOnly || a.Kind == "fetch" || len(a.URLs) > 0 || len(ws) == 0 || !allWithin(a.Paths, ws) {
		return false
	}
	if a.Kind == "execute" {
		if len(a.Commands) == 0 || a.Cwd == "" || !within(a.Cwd, ws...) || strings.Contains(a.Command, "<") {
			return false
		}
		for _, c := range a.Commands {
			w := Words(c)
			if len(w) == 0 || !readOnlyCommand(c) || stripPrefixes(w)[0] != w[0] {
				return false
			}
			for _, x := range w[1:] {
				if outsideArg(x) {
					return false
				}
			}
		}
		return true
	}
	// Other tools: no string of the input points outside (a Glob's
	// pattern, a Grep's path).
	var in any
	if len(a.ToolCall.RawInput) > 0 && json.Unmarshal(a.ToolCall.RawInput, &in) == nil {
		return !stringsOutside(in, ws, 0)
	}
	return true
}

// outsideArg: a command argument that may point out of the workspace.
func outsideArg(x string) bool {
	if x == "/dev/null" {
		return false
	}
	if i := strings.Index(x, "="); i > 0 && strings.HasPrefix(x, "-") {
		x = x[i+1:] // --file=/etc/passwd
	}
	x = strings.TrimLeft(x, "-")
	return strings.ContainsAny(x, "${}`") || strings.Contains(x, "..") || strings.HasPrefix(x, "/") ||
		strings.HasPrefix(x, "~") || strings.Contains(x, "=~") || strings.Contains(x, ":~") || strings.Contains(x, ",/")
}

func stringsOutside(v any, ws []string, depth int) bool {
	if depth > 6 {
		return true
	}
	switch x := v.(type) {
	case string:
		if strings.Contains(x, "..") {
			return true
		}
		if strings.HasPrefix(x, "/") || strings.HasPrefix(x, "~") {
			return !within(expandHome(x), ws...)
		}
	case []any:
		for _, e := range x {
			if stringsOutside(e, ws, depth+1) {
				return true
			}
		}
	case map[string]any:
		for _, e := range x {
			if stringsOutside(e, ws, depth+1) {
				return true
			}
		}
	}
	return false
}

func allWithin(paths, roots []string) bool {
	for _, p := range paths {
		if !within(p, roots...) {
			return false
		}
	}
	return true
}

// workspace is where a session may work: its directory and worktree.
func workspace(meta Meta) []string {
	var out []string
	for _, d := range []string{meta.Dir, meta.Worktree} {
		if d != "" {
			out = append(out, d)
		}
	}
	return out
}

func guardScope(meta Meta) GuardScope {
	return GuardScope{Dirs: workspace(meta), Branch: meta.Branch,
		Own: meta.Worktree != "" && strings.HasPrefix(meta.Branch, "paddock/")}
}

// Guard is the dangerous-operation guard.
func (m *Manager) Guard() *Guard { return m.guard }

// ---- switching ----

// modes the agent offers for the session (nil before it is ready).
func (s *Session) availModes() []acp.SessionMode {
	s.mu.Lock()
	c, sid := s.client, s.meta.ACPSession
	s.mu.Unlock()
	if c == nil || sid == "" {
		return nil
	}
	if st := c.Modes(sid); st != nil {
		return st.AvailableModes
	}
	for _, o := range c.ConfigOptions(sid) {
		if o.Category == "mode" || o.ID == "mode" {
			var out []acp.SessionMode
			for _, v := range o.Flat() {
				out = append(out, acp.SessionMode{ID: v.Value, Name: v.Name})
			}
			return out
		}
	}
	return nil
}

// setMode switches the session to permission mode pm (or, when pm is not
// one, the agent's own mode id native), sets the agent's ACP mode to
// match and publishes a "mode" event.
func (s *Session) setMode(ctx context.Context, pm, native, cause string, grant *ModeGrant) (Meta, error) {
	avail := s.availModes()
	agentMode := native
	if pm != "" {
		agentMode = agentModeFor(s.agent, pm, avail)
	} else if native != "" {
		pm = unifiedFor(s.agent, native, avail)
	}
	s.mu.Lock()
	c, sid, ready := s.client, s.meta.ACPSession, s.ready
	cur := s.meta.Mode
	s.mu.Unlock()
	if ready && c != nil && agentMode != "" && agentMode != cur {
		s.mu.Lock()
		s.wantMode = agentMode
		s.mu.Unlock()
		if err := c.SetMode(ctx, sid, agentMode); err != nil {
			return s.Meta(), fmt.Errorf("set the agent's mode %s: %w", agentMode, err)
		}
	}
	if ready && pm != "" && s.syncPlan(ctx, c, sid, pm) {
		s.publish(EventConfig, ConfigEvent{ConfigOptions: c.ConfigOptions(sid)})
	}
	s.mu.Lock()
	prev := s.meta.PermissionMode
	if pm != "" {
		s.meta.PermissionMode = pm
	}
	if agentMode != "" {
		s.meta.Mode = agentMode
		s.wantMode = agentMode
	}
	if grant == nil && s.grantTimer != nil {
		s.grantTimer.Stop()
		s.grantTimer = nil
	}
	s.meta.ModeGrant = grant
	ev := ModeEvent{PermissionMode: s.meta.PermissionMode, AgentMode: s.meta.Mode, Previous: prev, Grant: grant, Cause: cause}
	s.mu.Unlock()
	s.publish(EventMode, ev)
	s.save()
	return s.Meta(), nil
}

// grant switches to mode for d (0: until the task ends or revoke).
func (s *Session) grant(ctx context.Context, mode string, d time.Duration, reason, approval string) (Meta, error) {
	s.mu.Lock()
	prev := s.meta.PermissionMode
	if g := s.meta.ModeGrant; g != nil {
		prev = g.Previous // a new grant replaces the old one; back to where it all started
	}
	if s.grantTimer != nil {
		s.grantTimer.Stop()
		s.grantTimer = nil
	}
	s.mu.Unlock()
	if prev == "" {
		prev = ModeAsk
	}
	g := &ModeGrant{Mode: mode, Previous: prev, Reason: reason, Approval: approval, Granted: time.Now().UTC()}
	if d > 0 {
		g.Until = g.Granted.Add(d)
	}
	meta, err := s.setMode(ctx, mode, "", "grant", g)
	if err != nil {
		return meta, err
	}
	if d > 0 {
		s.mu.Lock()
		s.grantTimer = time.AfterFunc(d, func() { s.endGrant(approval, "expire") })
		s.mu.Unlock()
	}
	return meta, nil
}

// endGrant switches back from a grant (approval "" ends any).
func (s *Session) endGrant(approval, cause string) (Meta, error) {
	s.mu.Lock()
	g := s.meta.ModeGrant
	stopped := s.stopped
	if g == nil || (approval != "" && g.Approval != approval) || stopped {
		s.mu.Unlock()
		return s.Meta(), nil
	}
	if s.grantTimer != nil {
		s.grantTimer.Stop()
		s.grantTimer = nil
	}
	s.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return s.setMode(ctx, g.Previous, "", cause, nil)
}

// dropGrant forgets a grant without asking the agent (the session is
// stopping or restarting: it comes back in the previous mode).
func (m *Manager) dropGrant(meta *Meta) {
	if g := meta.ModeGrant; g != nil {
		meta.PermissionMode = g.Previous
		meta.ModeGrant = nil
	}
}

// agentModeUpdate handles current_mode_update (on the read loop: no
// calls to the agent here). A mode the agent switched to by itself (its
// own UI, ExitPlanMode answered elsewhere) updates the permission mode;
// under Paddock enforcement the agent is then put back in its asking mode.
func (s *Session) agentModeUpdate(id string) {
	s.mu.Lock()
	if id == s.wantMode || s.client == nil {
		s.meta.Mode = id
		s.mu.Unlock()
		return
	}
	s.meta.Mode = id
	s.mu.Unlock()
	avail := s.availModes()
	pm := unifiedFor(s.agent, id, avail)
	s.mu.Lock()
	prev := s.meta.PermissionMode
	if pm != "" {
		s.meta.PermissionMode = pm
	}
	if s.grantTimer != nil {
		s.grantTimer.Stop()
		s.grantTimer = nil
	}
	s.meta.ModeGrant = nil
	want := ""
	if pm != "" {
		want = agentModeFor(s.agent, pm, avail)
	}
	if want == "" {
		want = id
	}
	s.wantMode = want
	ev := ModeEvent{PermissionMode: s.meta.PermissionMode, AgentMode: id, Previous: prev, Cause: "agent"}
	c, sid := s.client, s.meta.ACPSession
	s.mu.Unlock()
	s.publish(EventMode, ev)
	if want != id {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			if err := c.SetMode(ctx, sid, want); err == nil {
				s.mu.Lock()
				s.meta.Mode = want
				s.mu.Unlock()
			}
			s.save()
		}()
	} else {
		s.save()
	}
}

// SetMode switches a session's permission mode (see ModeSetRequest). A
// session that is not running keeps it for when it runs again.
func (m *Manager) SetMode(ctx context.Context, id string, req ModeSetRequest) (Meta, error) {
	if m.remote(id) != nil {
		api, local, err := m.nodeAPI(id)
		if err != nil {
			return Meta{}, err
		}
		var meta Meta
		if err := api.Do(ctx, "POST", "/v1/sessions/"+local+"/mode", req, &meta); err != nil {
			return meta, err
		}
		return remoteMeta(id, meta, m), nil
	}
	pm := NormalizeMode(req.Mode)
	if pm == "" && strings.TrimSpace(req.Mode) == "" {
		return Meta{}, errors.New("no mode (ask, edit, plan, bypass, or the agent's own mode id)")
	}
	d, err := ParseGrant(req.Duration)
	if err != nil {
		return Meta{}, err
	}
	if s := m.get(id); s != nil {
		if d > 0 || req.Reason != "" && req.Duration != "" {
			if pm == "" {
				return Meta{}, errors.New("a temporary mode must be one of ask, edit, plan, bypass")
			}
			return s.grant(ctx, pm, d, req.Reason, "")
		}
		if pm != "" {
			return s.setMode(ctx, pm, "", "set", nil)
		}
		return s.setMode(ctx, "", req.Mode, "set", nil)
	}
	meta, err := m.store.Load(id)
	if err != nil {
		return Meta{}, fmt.Errorf("no session %s", id)
	}
	if d > 0 {
		return Meta{}, errors.New("session is not running; a temporary mode needs a running session")
	}
	if pm != "" {
		meta.PermissionMode = pm
	} else {
		meta.Mode = req.Mode
		if a, ok := m.reg.Get(meta.Agent); ok {
			meta.PermissionMode = unifiedFor(a, req.Mode, nil)
		}
	}
	meta.ModeGrant = nil
	if err := m.store.Save(meta); err != nil {
		return meta, err
	}
	return m.Session(id)
}

// RevokeMode ends a session's mode grant now (back to the mode before).
func (m *Manager) RevokeMode(ctx context.Context, id string) (Meta, error) {
	if m.remote(id) != nil {
		api, local, err := m.nodeAPI(id)
		if err != nil {
			return Meta{}, err
		}
		var meta Meta
		if err := api.Do(ctx, "POST", "/v1/sessions/"+local+"/mode/revoke", struct{}{}, &meta); err != nil {
			return meta, err
		}
		return remoteMeta(id, meta, m), nil
	}
	s, err := m.mustLive(id)
	if err != nil {
		return Meta{}, err
	}
	if s.Meta().ModeGrant == nil {
		return s.Meta(), errors.New("no temporary mode to revoke")
	}
	return s.endGrant("", "revoke")
}

// EndTask tells agentd a session's task is done: a mode grant ends.
func (m *Manager) EndTask(ctx context.Context, id string) {
	if m.remote(id) != nil {
		if api, local, err := m.nodeAPI(id); err == nil {
			_ = api.Do(ctx, "POST", "/v1/sessions/"+local+"/mode/revoke?cause=task_done", struct{}{}, nil)
		}
		return
	}
	if s := m.get(id); s != nil {
		_, _ = s.endGrant("", "task_done")
	}
}

// RequestMode asks the person for a mode on behalf of the session's agent
// (request_mode): a "mode" item waits in the queue until answered (or ctx
// ends); approved, the session switches and switches back when the
// duration ends, the task ends, or the grant is revoked.
func (m *Manager) RequestMode(ctx context.Context, id string, req ModeAskRequest) (ModeResult, error) {
	if m.remote(id) != nil {
		api, local, err := m.nodeAPI(id)
		if err != nil {
			return ModeResult{}, err
		}
		var out ModeResult
		err = api.Do(ctx, "POST", "/v1/sessions/"+local+"/mode/request", req, &out)
		if out.Approval != "" {
			if meta, err := m.Session(id); err == nil && meta.Node != "" {
				out.Approval = meta.Node + "_" + out.Approval
			}
		}
		return out, err
	}
	pm := NormalizeMode(req.Mode)
	if pm == "" {
		return ModeResult{}, fmt.Errorf("unknown mode %q (ask, edit, plan, bypass)", req.Mode)
	}
	if _, err := ParseGrant(req.Duration); err != nil {
		return ModeResult{}, err
	}
	s, err := m.mustLive(id)
	if err != nil {
		return ModeResult{}, err
	}
	meta := s.Meta()
	cur := meta.PermissionMode
	if cur == "" {
		cur = ModeAsk
	}
	if cur == pm && meta.ModeGrant == nil {
		return ModeResult{Approved: true, Mode: pm, Reason: "already in this mode"}, nil
	}
	a := &Approval{ID: newID(), Session: meta.ID, Type: ApprovalMode, Created: time.Now().UTC(),
		Agent: meta.Agent, AgentName: meta.AgentName, Node: meta.Node, PermissionMode: cur,
		ToolCall: acp.ToolCall{ToolCallID: "request_mode-" + newID(), Title: "Switch to " + pm + " mode", Kind: "switch_mode"},
		Options:  []acp.PermissionOption{{OptionID: "approve", Name: "Approve", Kind: acp.AllowOnce}, {OptionID: "deny", Name: "Deny", Kind: acp.RejectOnce}},
		Mode:     &ModeRequest{Mode: pm, From: cur, Reason: req.Reason, Duration: req.Duration, Source: "tool"},
		ch:       make(chan verdict, 1)}
	a.Facts.Kind, a.Facts.Title = "switch_mode", a.ToolCall.Title
	m.enrich(a)
	v, err := s.wait(ctx, a)
	if err != nil {
		return ModeResult{Approval: a.ID}, err
	}
	out := ModeResult{Approval: a.ID, Mode: cur}
	if v.outcome.OptionID != "approve" {
		out.Reason = v.res.Reason
		return out, nil
	}
	gm, err := s.grant(context.Background(), v.mode, v.dur, req.Reason, a.ID)
	if err != nil {
		return out, err
	}
	out.Approved, out.Mode = true, v.mode
	if g := gm.ModeGrant; g != nil && !g.Until.IsZero() {
		u := g.Until
		out.Until = &u
	}
	return out, nil
}

// modeVerdict answers a mode item: approve (optionally with another mode
// or duration) or reject.
func (m *Manager) modeVerdict(a *Approval, req AnswerRequest, v verdict) (verdict, error) {
	mr := a.Mode
	if mr == nil {
		return v, errors.New("not a mode request")
	}
	if isReject(req.Decision) {
		o, ok := acp.PickOption(a.Options, acp.RejectOnce)
		if !ok {
			return v, errors.New("this request cannot be rejected")
		}
		v.outcome = acp.Selected(o.OptionID)
		v.res.Outcome, v.res.OptionID, v.res.Kind = "selected", o.OptionID, o.Kind
		return v, nil
	}
	mode := mr.Mode
	if req.Mode != "" {
		if mode = NormalizeMode(req.Mode); mode == "" {
			return v, fmt.Errorf("unknown mode %q", req.Mode)
		}
	}
	dur := mr.Duration
	if req.Duration != "" {
		dur = req.Duration
	}
	d, err := ParseGrant(dur)
	if err != nil {
		return v, err
	}
	v.mode, v.dur = mode, d
	optID := ""
	if mr.Source == "tool" {
		optID = "approve"
	} else {
		// The agent's own request: pick its option for that mode (under
		// Paddock enforcement the asking one; Paddock applies the rest).
		native := false
		if s := m.get(a.Session); s != nil && s.agent.Modes != nil {
			native = s.agent.Modes.Native
		}
		if (mode == ModeEdit || mode == ModeBypass) && !native {
			optID = mr.Options[ModeAsk]
		}
		if optID == "" {
			optID = mr.Options[mode]
		}
		if optID == "" && mode == mr.From {
			if o, ok := acp.PickOption(a.Options, acp.RejectOnce); ok {
				optID = o.OptionID // e.g. "No, keep planning"
			}
		}
		if optID == "" {
			if o, ok := acp.PickOption(a.Options, normDecision(req.Decision)); ok {
				optID = o.OptionID
			}
		}
	}
	for _, o := range a.Options {
		if o.OptionID == optID {
			v.outcome = acp.Selected(o.OptionID)
			v.res.Outcome, v.res.OptionID, v.res.Kind, v.res.Mode = "selected", o.OptionID, o.Kind, mode
			if d > 0 {
				u := time.Now().UTC().Add(d)
				v.res.Until = &u
			}
			return v, nil
		}
	}
	return v, fmt.Errorf("no option for mode %s", mode)
}

// agentModeRequest reads the agent's own mode request (kind switch_mode,
// Claude Code's ExitPlanMode / EnterPlanMode): which permission mode
// each option leads to.
func (s *Session) agentModeRequest(f Facts, tc acp.ToolCall, opts []acp.PermissionOption, cur string) *ModeRequest {
	if f.Kind != "switch_mode" && !strings.EqualFold(f.Tool, "ExitPlanMode") && !strings.EqualFold(f.Tool, "EnterPlanMode") {
		return nil
	}
	mr := &ModeRequest{From: cur, Source: "agent", Options: map[string]string{}}
	var in struct {
		Plan string `json:"plan"`
	}
	_ = json.Unmarshal(tc.RawInput, &in)
	mr.Reason = in.Plan
	if mr.Reason == "" {
		mr.Reason = tc.Title
	}
	enter := strings.EqualFold(f.Tool, "EnterPlanMode")
	avail := s.availModes()
	for _, o := range opts {
		if strings.HasPrefix(o.Kind, "reject") {
			continue
		}
		id := strings.ToLower(o.OptionID + " " + o.Name)
		pm := ""
		switch {
		case enter:
			pm = ModePlan
		case strings.Contains(id, "bypass"):
			pm = ModeBypass
		case strings.Contains(id, "accept") || strings.Contains(id, "auto"):
			pm = ModeEdit
		case strings.Contains(id, "default") || strings.Contains(id, "manual"):
			pm = ModeAsk
		default:
			pm = unifiedFor(s.agent, o.OptionID, avail)
		}
		if strings.Contains(id, "clear") {
			continue // keep the context
		}
		if pm != "" {
			if _, ok := mr.Options[pm]; !ok {
				mr.Options[pm] = o.OptionID
			}
			if mr.Mode == "" {
				mr.Mode = pm
			}
		}
	}
	if mr.Mode == "" {
		mr.Mode = ModeAsk
		if enter {
			mr.Mode = ModePlan
		}
	}
	return mr
}

// remoteMeta is a node's Meta as the Hub shows it.
func remoteMeta(id string, meta Meta, m *Manager) Meta {
	if hub, err := m.Session(id); err == nil {
		meta.Node = hub.Node
	}
	meta.ID, meta.MCP = id, nil
	return meta
}
