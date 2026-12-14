package agentd

import (
	"cmp"
	"context"
	"encoding/json"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"paddock/internal/acp"
)

// The policy: which requests Paddock answers without the person (the
// session's mode, its role, a rule), and which it asks.

// decide answers a request without the person when the session's mode or
// a rule says so; nil means ask. Questions always ask; guard hits ask
// except under bypass, where everything runs.
func (svc *approvalSvc) decide(meta Meta, a *Approval, agent Agent, avail []acp.SessionMode) *verdict {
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
	if rs := svc.ruleStore(); rs != nil {
		if rules, err := rs.Rules(); err == nil {
			if r, ok := matchRules(rules, subjectOf(*a, meta)); ok && r.Decision == "reject" {
				_ = rs.TouchRule(r.ID)
				return auto(acp.RejectOnce, "rule", "rule "+r.ID, r.ID)
			}
		}
	}
	pm := meta.PermissionMode
	// Bypass runs everything (the owner's decision, 2026-12-09): the guard
	// asks nothing there, not even what it flagged before the switch.
	if pm == ModeBypass {
		return auto(acp.AllowOnce, "bypass", "bypass mode", "")
	}
	if len(a.Danger) > 0 {
		return nil
	}
	tool, isPaddock := paddockTool(a)
	// Auto: with the agent in its own auto mode (Claude Code), what it still
	// asks is what it found risky: the person answers (unless a rule does).
	// Otherwise Paddock is the auto mode: everything the guard did not flag
	// runs.
	if pm == ModeAuto && !agentDecidesAuto(agent, meta.Mode) {
		return auto(acp.AllowOnce, "auto", "auto mode", "")
	}
	if pm == ModeAuto && isPaddock && !asksPerson[tool] {
		return auto(acp.AllowOnce, ByPaddock, "Paddock's own tool", "")
	}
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
	case meta.AutoApprove:
		return auto(acp.AllowOnce, "auto_approve", "auto_approve", "")
	case pm == ModeEdit && (editKinds[a.Kind] || a.ReadOnly) && len(a.Paths) > 0 && allWithin(a.Paths, workspace(meta)):
		return auto(acp.AllowOnce, "auto_edit", "edit mode: inside the workspace", "")
	case pm == ModeEdit && a.ReadOnly && a.Kind != "execute" && len(a.Paths) == 0 && a.Kind != "fetch":
		return auto(acp.AllowOnce, "auto_edit", "edit mode: read-only", "")
	case (pm == ModeAsk || pm == "" || pm == ModeEdit || pm == ModeAuto) && readsInside(a, readRoots(meta, a)):
		return auto(acp.AllowOnce, "read_only", "read-only inside the workspace", "")
	}
	if rs := svc.ruleStore(); rs != nil {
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

// scratchRe is Claude Code's per-session scratchpad: <tmp>/claude-<uid>/
// <project>/<session>/scratchpad, in the system's temporary folder.
var scratchRe = regexp.MustCompile(`^(.*/claude-[0-9]+/(?:[^/]+/)*)([^/]+)/scratchpad(?:/|$)`)

// scratchpadOf is the session's own scratchpad that p lies in ("" when p
// is not in it): the folder the program makes for the session's notes,
// outside the worktree. Only the session's own (Meta.ACPSession is in its
// path) and only a clean path: another session's, or one with .., is not.
func scratchpadOf(meta Meta, p string) string {
	if meta.ACPSession == "" || !filepath.IsAbs(p) || filepath.Clean(p) != strings.TrimRight(p, "/") {
		return ""
	}
	m := scratchRe.FindStringSubmatch(p)
	if m == nil || m[2] != meta.ACPSession {
		return ""
	}
	return m[1] + m[2] + "/scratchpad"
}

// readRoots is what a read may be inside: the workspace and the session's
// own scratchpad, when the request reads from it.
func readRoots(meta Meta, a *Approval) []string {
	ws := workspace(meta)
	if len(ws) == 0 {
		return ws
	}
	for _, p := range a.Paths {
		if r := scratchpadOf(meta, p); r != "" && !slices.Contains(ws, r) {
			ws = append(ws, r)
		}
	}
	return ws
}

func guardScope(meta Meta) GuardScope {
	return GuardScope{Dirs: workspace(meta), Branch: meta.Branch,
		Own: meta.Worktree != "" && strings.HasPrefix(meta.Branch, "paddock/")}
}

// Guard is the dangerous-operation guard.
func (m *Manager) Guard() *Guard { return m.approvalSvc.guard }

func (svc *approvalSvc) NodeApproval(a Approval) {
	rs := svc.ruleStore()
	if rs == nil || a.Type != ApprovalPermission && a.Type != "" || len(a.Danger) > 0 {
		return
	}
	svc.mu.Lock()
	seen := svc.autoSeen[a.ID]
	svc.autoSeen[a.ID] = true
	if len(svc.autoSeen) > 4096 {
		clear(svc.autoSeen)
	}
	svc.mu.Unlock()
	if seen {
		return
	}
	meta, err := svc.m.Session(a.Session)
	if err != nil {
		return
	}
	svc.enrich(&a)
	hits := svc.guard.Check(a.Facts, guardScope(meta))
	rules, err := rs.Rules()
	if err != nil {
		return
	}
	r, ok := matchRules(rules, subjectOf(a, meta))
	if !ok || r.Decision != "reject" && len(hits) > 0 {
		return
	}
	_ = rs.TouchRule(r.ID)
	d := acp.AllowOnce
	if r.Decision == "reject" {
		d = acp.RejectOnce
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := svc.AnswerWith(ctx, a.ID, AnswerRequest{Decision: d, By: "rule", RuleID: r.ID}); err != nil {
		svc.m.log.Warn("rule answer for node approval failed", "approval", a.ID, "err", err)
	}
}

// NodeApproval runs the Hub's rules on a pending request of a node's
// session (namespaced ids). Rules live on the Hub, so they are evaluated
// here; the node already applied the session's mode and its guard, and
// the Hub checks its own guard again before a rule may allow anything.
func (m *Manager) NodeApproval(a Approval) {
	m.approvalSvc.NodeApproval(a)
}
