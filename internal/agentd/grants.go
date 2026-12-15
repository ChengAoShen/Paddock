package agentd

import (
	"strings"

	"paddock/internal/acp"
)

// A Bot is a session with a role: the secretary, a team's advisor, a side
// thread. What each may do is one row of the grants table below, read by
// one decide path (decideGranted) and by every other place that used to
// compare role strings (the session list, checkpoints, the program's
// read-only start, the Hub's tools, idle stops, team status). An ordinary
// session has no row: its zero Grants change nothing.

// Grants are what a session may do, by its role.
type Grants struct {
	// Kind names the row: "" (an ordinary session), GrantSide,
	// RoleSecretary, RoleAdvisor. It is a Resolution's By for what
	// Paddock answered for it.
	Kind string
	// AsksNoOne: Paddock answers each of its requests from these grants;
	// the person is never asked, and its mode never answers for it.
	AsksNoOne bool
	// ReadOnly: it writes nothing: its program starts read-only, and its
	// turns take no checkpoint.
	ReadOnly bool
	// ReadsInside: what it reads must be inside its workspace (else any
	// read-only request goes ahead).
	ReadsInside bool
	// OwnTools: its `paddock` tools go ahead (they check what it may do
	// themselves), and it gets its own set of them.
	OwnTools bool
	// NotesDir: it may edit the files in its own folder (NOTES.md).
	NotesDir bool
	// NoQuestions: a question it asks is declined, never put to the person.
	NoQuestions bool
	// NoModeChange: a request for another mode is refused.
	NoModeChange bool
	// NoTeamTools: it gets no `paddock` MCP server at all.
	NoTeamTools bool
	// Hidden: it is in no session list unless asked for by name
	// (GET /v1/sessions?<ListParam>=1).
	Hidden    bool
	ListParam string
	// NoSleep: the idle stop never ends it (the secretary only: a side
	// thread and an advisor are resumed for their next question).
	NoSleep bool
	// NotInTeamStatus: it is never counted as a teammate (team status,
	// Needs You, the secretary's agent list).
	NotInTeamStatus bool
	// Answers: it may answer other sessions' permission requests and
	// questions, once (allow or reject), never a dangerous one or a mode
	// request (AnswerPolicy); Who is how the agent it answered is told who
	// did ("The secretary").
	Answers bool
	Who     string
	// Grantable are the kinds of its proposals (a work proposal's steps:
	// team, delegate, goal, accept, merge, retry, review) the person may
	// let it carry out on a standing grant (ByGrant), in Settings. What is
	// not here is never run without the person's own yes, whatever the
	// settings: a rule, a plan, an approval, a stop or resume, a message.
	Grantable map[string]bool

	// Why each answer was given (Resolution.Reason).
	refuse, readOK, toolsOK, notesOK, noQuestion string
}

// GrantSide is Grants.Kind of a side thread (Meta.SideOf).
const GrantSide = "side"

// RoleSecretary is Meta.Role of the Hub's secretary (internal/team/secretary):
// one long-lived conversation that oversees the Hub for the person.
const RoleSecretary = "secretary"

// RoleAdvisor is Meta.Role of a team's advisor (internal/team/advisor):
// a standing conversation that reads and advises the team's working
// agents and never changes anything. Its requests ask no one
// (decideGranted): reads inside its workspace go ahead, the rest is
// refused.
const RoleAdvisor = "advisor"

var grantsTable = map[string]Grants{
	GrantSide: {Kind: GrantSide, AsksNoOne: true, ReadOnly: true, NoQuestions: true, NoModeChange: true, NoTeamTools: true,
		Hidden: true, ListParam: "side", NotInTeamStatus: true,
		refuse:     "a side question only reads: it must not change anything",
		readOK:     "side question: read-only",
		noQuestion: "a side question asks no one; answer with what you can read"},
	RoleSecretary: {Kind: RoleSecretary, AsksNoOne: true, OwnTools: true, NotesDir: true, NoQuestions: true, NoModeChange: true,
		Hidden: true, ListParam: "secretary", NoSleep: true, NotInTeamStatus: true, Answers: true, Who: "The secretary",
		Grantable:  map[string]bool{"team": true, "delegate": true, "goal": true, "accept": true, "merge": true, "retry": true, "review": true},
		refuse:     "the secretary may only read, keep its notes and use its paddock tools",
		readOK:     "secretary: read-only",
		toolsOK:    "secretary: its own tools",
		notesOK:    "secretary: its notes",
		noQuestion: "the secretary asks the person in its own reply, not with a question card"},
	RoleAdvisor: {Kind: RoleAdvisor, AsksNoOne: true, ReadOnly: true, ReadsInside: true, NoQuestions: true, NoModeChange: true, NoTeamTools: true,
		NotInTeamStatus: true,
		refuse:          "the advisor only reads: it must not change anything",
		readOK:          "advisor: read-only inside the workspace",
		noQuestion:      "the advisor asks no one: it answers with what it can read"},
}

// GrantsOf is a session's row of the grants table: its Role first, then
// a side thread; an ordinary session's is the zero Grants.
func GrantsOf(meta Meta) Grants {
	if g, ok := grantsTable[meta.Role]; ok && meta.Role != "" {
		return g
	}
	if meta.SideOf != "" {
		return grantsTable[GrantSide]
	}
	return Grants{}
}

// GrantsFor is the row of a role or GrantSide ("" or unknown: none).
func GrantsFor(kind string) Grants {
	if kind == "" {
		return Grants{}
	}
	return grantsTable[kind]
}

// IsBot: the session has a role (any row of the table).
func (g Grants) IsBot() bool { return g.Kind != "" }

// decideGranted answers a request of a session that asks no one, from its
// grants. Nothing the guard flags, no mode request and no question goes
// ahead; its own paddock tools (OwnTools), reads (inside its workspace
// when ReadsInside) and edits in its own folder (NotesDir) do; everything
// else is refused (cancelled when there is no option to refuse with).
func decideGranted(meta Meta, g Grants, a *Approval) verdict {
	kind, reason := acp.RejectOnce, g.refuse
	switch {
	case a.Type == ApprovalMode && g.NoModeChange:
	case a.Type == ApprovalQuestion && g.NoQuestions:
	case a.Type != ApprovalPermission || len(a.Danger) > 0:
	case g.OwnTools && ownPaddockCall(a):
		kind, reason = acp.AllowOnce, g.toolsOK
	case g.ReadsInside && readsInside(a, workspace(meta)):
		kind, reason = acp.AllowOnce, g.readOK
	case !g.ReadsInside && a.ReadOnly:
		kind, reason = acp.AllowOnce, g.readOK
	case g.NotesDir && editKinds[a.Kind] && a.Kind != "delete" && len(a.Paths) > 0 && allWithin(a.Paths, workspace(meta)):
		kind, reason = acp.AllowOnce, g.notesOK
	}
	res := Resolution{ID: a.ID, Type: a.Type, Auto: true, By: g.Kind, Reason: reason}
	if o, ok := acp.PickOption(a.Options, kind); ok {
		res.Outcome, res.OptionID, res.Kind = "selected", o.OptionID, o.Kind
		return verdict{outcome: acp.Selected(o.OptionID), res: res}
	}
	res.Outcome = "cancelled"
	return verdict{outcome: acp.Cancelled(), res: res}
}

// declineQuestion is how a session with NoQuestions ends a question.
func declineQuestion(g Grants, a *Approval) Resolution {
	return Resolution{ID: a.ID, Type: a.Type, Outcome: "decline", Auto: true, By: g.Kind, Reason: g.noQuestion}
}

// ownPaddockCall: the request is a call of one of the session's own
// `paddock` tools, as Claude Code names it (mcp__paddock__<tool>) or as
// Codex asks for it (codexPaddockCall).
func ownPaddockCall(a *Approval) bool {
	tool, title := strings.ToLower(a.Tool), strings.ToLower(a.Title)
	return strings.HasPrefix(tool, "mcp__paddock__") || strings.HasPrefix(title, "mcp__paddock__") ||
		(a.Kind == "" || a.Kind == "other") && a.Command == "" && strings.HasPrefix(title, "paddock") ||
		codexPaddockCall(a)
}
