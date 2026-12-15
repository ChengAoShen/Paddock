package mcpbus

import (
	"encoding/json"
	"strings"
)

// Tool is an MCP tool definition.
type Tool struct {
	Name        string          `json:"name"`
	Title       string          `json:"title,omitempty"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"inputSchema"`
}

// Instructions is what the server tells the agent about itself.
const Instructions = `This is Paddock's team bus: you may be one of several AI coding agents (possibly from different vendors), each in its own git worktree. Three actions: delegate gives a task to a teammate or a new agent (each task gets an id); send_message talks to a teammate by name, to the person ("you"), or to an agent of another team ("project/name" or its session id); report tells whoever gave you a task how it ended, with its task_id: done = over, even if the result is poor; failed = it could not be done; stuck = you need help.`

// SecretaryInstructions is what the server tells the Hub's secretary.
const SecretaryInstructions = `This is Paddock's secretary bus: you oversee every team and agent on this Hub for the person. overview shows what is going on; list_approvals what waits for the person; read_messages what agents wrote to them; session_summary one conversation's recent turns. send_message writes to an agent (it sees the message as from the secretary). suggest records your advice on an approval, shown to the person beside it. answer_approval, stop_session and resume_session work only when the person allowed them in Settings; propose_rule shows a standing rule for the person to confirm. list_plans shows the plans (events and repeating rules); propose_plan* and propose_plan_rule* show a create, change or delete of one as a card the person confirms: nothing changes until they do.`

// instructionsFor is the instructions that go with a tool set.
func instructionsFor(tools []Tool) string {
	team := false
	for _, t := range tools {
		if t.Name == "overview" {
			return SecretaryInstructions
		}
		team = team || teamOnly[t.Name]
	}
	if !team {
		return SoloInstructions
	}
	return Instructions
}

// SecretaryTools lists the tools of the Hub's secretary (internal/team
// secretary.go). What it may change is checked there, not here.
func SecretaryTools() []Tool {
	return []Tool{
		{Name: "overview", Description: "What is going on on this Hub: every project, and every agent conversation, solo or in a team (kind, status, what each is doing, its last report, errors; the 60 most recent), how many teams, approvals, attention items and unread messages to the person.",
			InputSchema: schema(``)},
		{Name: "list_teams", Description: "Every team: name, status, task and goal, project, lead, and each member (role, agent, model, status, device, branch, task, last report). Give team (an id or name) for one.",
			InputSchema: schema(`"team":{"type":"string"}`)},
		{Name: "attention", Description: "The Hub's Needs-You queue as the person sees it: approvals, blocked, failed or errored agents, merge conflicts, deadline risks, finished work to review and messages, each with its session, team and project.",
			InputSchema: schema(``)},
		{Name: "quotas", Description: "The quota pool: each provider's billing kind, healthy and resting accounts, best remaining percent, soonest reset and recommended model; the recommended account per agent program; quota that expires unused.",
			InputSchema: schema(``)},
		{Name: "routing_log", Description: "The latest model requests the quota gateway routed, newest first: model asked, group, provider and upstream model, account, reason, status, latency and tokens. Give session (an id or name from overview) for one conversation's.",
			InputSchema: schema(`"session":{"type":"string"},"limit":{"type":"integer","description":"default 30, at most 100"}`)},
		{Name: "list_deliverables", Description: "What agents presented as deliverables (reports, pages, images, documents), newest first: title, type, path or URL, agent, team, project, device. Filter by project, team, session or a word in the name.",
			InputSchema: schema(`"project":{"type":"string","description":"project id, name or path"},"team":{"type":"string"},"session":{"type":"string"},"query":{"type":"string"},"limit":{"type":"integer","description":"default 30, at most 100"}`)},
		{Name: "devices", Description: "The machines agents run on (this Hub and paired devices): online or not, load, and the agents on each.",
			InputSchema: schema(``)},
		{Name: "list_approvals", Description: "The approvals and questions waiting for the person: id, agent, what it asks (tool, command, paths), whether the guard flags it as dangerous, and any suggestion already made.",
			InputSchema: schema(``)},
		{Name: "read_messages", Description: "Messages agents sent to the person (\"you\"), the ones the person has not read first.",
			InputSchema: schema(`"limit":{"type":"integer","description":"default 20, at most 100"}`)},
		{Name: "session_summary", Description: "The recent turns of one conversation (a session id or an agent's name from overview): what was asked, what the agent said, the tools it used.",
			InputSchema: schema(`"session":{"type":"string"},"limit":{"type":"integer","description":"messages, default 12, at most 40"}`, "session")},
		{Name: "send_message", Description: "Send a message to an agent (a session id or its name from overview). It reaches the agent as a message from the secretary, not from the person.",
			InputSchema: schema(`"to":{"type":"string"},"text":{"type":"string"}`, "to", "text")},
		{Name: "suggest", Description: "Record your advice on a waiting approval: it shows beside it as \"Secretary suggests: allow — reason\", for the person to take with one click.",
			InputSchema: schema(`"approval_id":{"type":"string"},"decision":{"type":"string","enum":["allow","reject"]},"reason":{"type":"string"}`, "approval_id", "decision", "reason")},
		{Name: "suggest_action", Description: "Add a card to your next reply for the person to act on. Use approval with approval_ids (ordinary permission requests) and decision allow or reject. Use message, stop, resume or open with a session from overview. For message, include the exact text to send.",
			InputSchema: schema(`"action":{"type":"string","enum":["approval","message","stop","resume","open"]},"approval_ids":{"type":"array","items":{"type":"string"},"maxItems":20},"decision":{"type":"string","enum":["allow","reject"]},"session":{"type":"string"},"text":{"type":"string"},"reason":{"type":"string"}`, "action", "reason")},
		{Name: "answer_approval", Description: "Answer a routine approval or question yourself (only when the person allows it in Settings; never a dangerous one or a mode request). Decision allow or reject; for a question give text (or answers by field).",
			InputSchema: schema(`"approval_id":{"type":"string"},"decision":{"type":"string","enum":["allow","reject"]},"reason":{"type":"string"},"text":{"type":"string"},"answers":{"type":"object"}`, "approval_id", "decision", "reason")},
		{Name: "stop_session", Description: "Stop an agent (only when the person allows it in Settings).",
			InputSchema: schema(`"session":{"type":"string"},"reason":{"type":"string"}`, "session", "reason")},
		{Name: "resume_session", Description: "Resume a stopped agent (only when the person allows it in Settings).",
			InputSchema: schema(`"session":{"type":"string"},"reason":{"type":"string"}`, "session", "reason")},
		{Name: "propose_rule", Description: "Propose a standing approval rule (e.g. allow `go test *` in a project). It shows as a card the person confirms; you cannot add rules yourself.",
			InputSchema: schema(`"decision":{"type":"string","enum":["allow","reject"]},"tool":{"type":"string"},"pattern":{"type":"string","description":"command glob, e.g. \"go test *\""},"project":{"type":"string","description":"repository path; omit for every project"},"agent":{"type":"string"},"reason":{"type":"string"}`, "decision", "reason")},
		{Name: "propose_retry", Description: "Propose that an agent try again (one that failed or stopped for a passing reason: quota, network, a crash). Read its session_summary first. It shows as a card; nothing happens until the person presses 确认, and only if the agent has not moved on since.",
			InputSchema: schema(`"session":{"type":"string"},"text":{"type":"string","description":"what to tell it, e.g. what to do differently; default: try again from where you stopped"},"reason":{"type":"string"}`, "session", "reason")},
		{Name: "propose_review", Description: "Propose a review of an agent's changes: by itself (self), by another agent (a session id or name), or by a new reviewer (program:model). It shows as a card the person confirms.",
			InputSchema: schema(`"session":{"type":"string"},"what":{"type":"string","enum":["uncommitted","branch","commit"]},"base":{"type":"string","description":"what=branch: the branch to compare with (default main)"},"commit":{"type":"string"},"by":{"type":"string","description":"self (default), an agent, or program:model"},"reason":{"type":"string"}`, "session", "reason")},
		{Name: "propose_batch", Description: "Propose 2 to 10 steps the person confirms at once: retry, review, message (text), stop, resume, delegate (task), goal (text or clear) (each with session), accept (report), or approval (approval_ids of ordinary permission requests and decision allow or reject; never dangerous ones or mode requests). Nothing happens until 确认.",
			InputSchema: schema(`"title":{"type":"string"},"steps":{"type":"array","maxItems":10,"items":{"type":"object","properties":{"action":{"type":"string","enum":["retry","review","message","stop","resume","approval","delegate","goal","accept"]},"session":{"type":"string"},"task":{"type":"string"},"report":{"type":"string"},"check":{"type":"string"},"clear":{"type":"boolean"},"text":{"type":"string"},"what":{"type":"string"},"base":{"type":"string"},"commit":{"type":"string"},"by":{"type":"string"},"approval_ids":{"type":"array","items":{"type":"string"}},"decision":{"type":"string","enum":["allow","reject"]}},"required":["action"]}},"reason":{"type":"string"}`, "steps", "reason")},
		{Name: "triage", Description: "Mark an item of the Needs-You queue (its id from attention) now, today or later, with a short note: the person sees the queue in that order with your note. No confirmation needed.",
			InputSchema: schema(`"item":{"type":"string"},"level":{"type":"string","enum":["now","today","later"]},"note":{"type":"string"}`, "item", "level")},
		{Name: "snooze", Description: "Fold an item of the Needs-You queue (its id from attention) away until a time: minutes, or until (YYYY-MM-DD HH:MM in the person's time zone), at most 7 days. It is left out of your briefs until then; the person can bring it back. Never an approval.",
			InputSchema: schema(`"item":{"type":"string"},"minutes":{"type":"integer"},"until":{"type":"string"},"reason":{"type":"string"}`, "item")},
		{Name: "list_goals", Description: "The goals you drive for the person: title, success check, deadline, status, risk (soon, late), the teams and agents on each with their last report, and your last update. all=true includes the done and dropped ones.",
			InputSchema: schema(`"all":{"type":"boolean"}`)},
		{Name: "track_goal", Description: "Keep a goal the person gave you in the chat (no id: title, check, deadline, project), or your word on one (id: update, status active or done, work: agents now on it). A goal is a record: keeping it changes no work. Only the person drops a goal.",
			InputSchema: schema(`"id":{"type":"string"},"title":{"type":"string"},"check":{"type":"string","description":"how to tell it is met: words or a command"},"deadline":{"type":"string","description":"YYYY-MM-DD HH:MM in tz"},"tz":{"type":"string"},"project":{"type":"string"},"status":{"type":"string","enum":["active","done"]},"update":{"type":"string","description":"how it stands, one or two lines"},"work":{"type":"array","items":{"type":"string"},"description":"agents (names or session ids) now working on it"}`)},
		{Name: "models", Description: "The agent programs on this Hub (installed or not, their vendor, default model, direct by default) and the models of the quota pool by provider. Usually a model runs on its vendor's program.",
			InputSchema: schema(``)},
		{Name: "accounts", Description: "Where there is quota now: each program's own vendor accounts as direct sessions take them (order, next, used %, reset, usable), the quota pool's providers, and what direct sessions used. Read it before you choose programs and models.",
			InputSchema: schema(``)},
		{Name: "list_reports", Description: "The agents' reports, newest first: id (the task id, for propose_accept), agent, status (done, failed, blocked, working), three lines, what the person did with it (accepted, sent_back). all=true includes the accepted ones.",
			InputSchema: schema(`"team":{"type":"string"},"all":{"type":"boolean"},"limit":{"type":"integer","description":"default 30, at most 100"}`)},
		{Name: "propose_team", Description: "Propose starting a team in a project on a task: a template (single, lead_workers, versions, executor_advisor) and its members, the lead first, each with program and model (see models and accounts). It shows as a card the person confirms (or runs at once under their standing grant to start agents). Give goal to put it on one of your goals.",
			InputSchema: schema(`"project":{"type":"string","description":"project id or name"},"title_of_team":{"type":"string"},"template":{"type":"string","enum":["single","lead_workers","versions","executor_advisor"]},"lead":{"type":"object","properties":{"program":{"type":"string"},"model":{"type":"string"},"name":{"type":"string"}},"required":["program"]},"members":{"type":"array","maxItems":7,"items":{"type":"object","properties":{"program":{"type":"string"},"model":{"type":"string"},"name":{"type":"string"},"role":{"type":"string"}},"required":["program"]}},"task":{"type":"string"},"goal":{"type":"string"},"reason":{"type":"string"}`, "project", "lead", "task", "reason")},
		{Name: "propose_delegate", Description: "Propose giving a task to an agent that is there (a session id or name from overview). Its report comes to the person's report page with the task id. A card the person confirms; give goal to put it on one of your goals.",
			InputSchema: schema(`"session":{"type":"string"},"task":{"type":"string"},"goal":{"type":"string"},"reason":{"type":"string"}`, "session", "task", "reason")},
		{Name: "propose_goal", Description: "Propose setting an agent's own goal (text: one sentence it works on until met; check: a command that must pass) or clearing it (clear: true). A card the person confirms.",
			InputSchema: schema(`"session":{"type":"string"},"text":{"type":"string"},"check":{"type":"string"},"clear":{"type":"boolean"},"goal":{"type":"string","description":"your goal it serves"},"reason":{"type":"string"}`, "session", "reason")},
		{Name: "propose_accept", Description: "Propose accepting a done report (its id from list_reports): the person takes the work. A card the person confirms.",
			InputSchema: schema(`"report":{"type":"string"},"goal":{"type":"string"},"reason":{"type":"string"}`, "report", "reason")},
		{Name: "propose_merge", Description: "Propose merging agents' work (sessions) into one branch: into an agent (default their team's lead), which merges it. A card the person confirms.",
			InputSchema: schema(`"sessions":{"type":"array","items":{"type":"string"},"maxItems":8},"into":{"type":"string"},"goal":{"type":"string"},"reason":{"type":"string"}`, "sessions", "reason")},
		{Name: "list_plans", Description: "The plans on the Plan page: one-deadline events and repeating rules, with id, title, time, time zone, next run, project, the agent each goes to, status and last error; and the person's time zone (my_time_zone).",
			InputSchema: schema(``)},
		{Name: "propose_plan", Description: "Propose a new one-deadline plan (an event). It shows as a card the person confirms; nothing is created until they press 确认.",
			InputSchema: schema(planEventProps, "title", "deadline", "reason")},
		{Name: "propose_plan_change", Description: "Propose a change to an event from list_plans (only the fields given change). The person confirms it; a plan changed after you proposed is not overwritten.",
			InputSchema: schema(`"id":{"type":"string"},`+planEventProps, "id", "reason")},
		{Name: "propose_plan_delete", Description: "Propose deleting an event from list_plans. The person confirms it.",
			InputSchema: schema(`"id":{"type":"string"},"reason":{"type":"string"}`, "id", "reason")},
		{Name: "propose_plan_rule", Description: "Propose a new repeating plan (a schedule rule: a cron in a time zone). It shows as a card the person confirms; nothing is created until they press 确认.",
			InputSchema: schema(planRuleProps, "text", "cron", "reason")},
		{Name: "propose_plan_rule_change", Description: "Propose a change to a rule from list_plans (only the fields given change). The person confirms it.",
			InputSchema: schema(`"id":{"type":"string"},`+planRuleProps, "id", "reason")},
		{Name: "propose_plan_rule_delete", Description: "Propose deleting a rule from list_plans. The person confirms it.",
			InputSchema: schema(`"id":{"type":"string"},"reason":{"type":"string"}`, "id", "reason")},
	}
}

// The plan tools' fields.
const (
	planTarget     = `"agent":{"type":"string","description":"the agent that is there it goes to (a name or session id from overview; its conversation gets the work), or \"new\" for a new agent"},"project":{"type":"string","description":"project id or name a new agent works in"},"tz":{"type":"string","description":"IANA time zone, e.g. Asia/Shanghai; default the person's (list_plans' my_time_zone)"},"reason":{"type":"string"}`
	planEventProps = `"title":{"type":"string"},"description":{"type":"string","description":"what the agent should do and deliver"},"deadline":{"type":"string","description":"YYYY-MM-DD HH:MM in tz"},"start_policy":{"type":"string","enum":["now","when_quota","before_deadline"]},` + planTarget
	planRuleProps  = `"title":{"type":"string","description":"a short name"},"text":{"type":"string","description":"what the agent does each time"},"do":{"type":"string","enum":["task","goal"]},"cron":{"type":"string","description":"five-field cron, e.g. \"0 9 * * 1-5\" (weekdays 9:00 in tz)"},"enabled":{"type":"boolean"},` + planTarget
)

func schema(props string, required ...string) json.RawMessage {
	req, _ := json.Marshal(required)
	if required == nil {
		req = []byte("[]")
	}
	return json.RawMessage(`{"type":"object","properties":{` + props + `},"required":` + string(req) + `}`)
}

// SoloInstructions is what the server tells an agent working on its own.
const SoloInstructions = `This is Paddock's bus. delegate gives a task to a new agent (it works beside you and reports back); send_message talks to the person ("you") or to an agent elsewhere ("project/name" or its session id).`

// The tool sets (ToolsetCall's answer), fixed for a conversation's whole
// life so its tool list never changes (internal/team toolset.go): a
// conversation that starts on its own gets the tools that need no
// teammate and team, which runs the others by name; one that starts in a
// team, or with an advisor, gets them all.
const (
	SetSolo = "solo"
	SetTeam = "team"
	// ToolsetCall is the call the server makes to agentd to learn its
	// session's set; it is not a tool the agent sees.
	ToolsetCall = "_toolset"
)

// teamOnly are the tools only of use with a teammate or an advisor. An
// agent on its own also has delegate (its first delegation makes it a
// team) and send_message (to the person, or across teams: internal/team
// xteam.go): each tool is paid for on every request, so no more.
var teamOnly = map[string]bool{"list_agents": true, "read_inbox": true, "wait_for_message": true,
	"answer_approval": true, "dismiss": true, "report": true, "consult": true, "share": true}

// ToolsOf lists the bus tools of a set (SetSolo, SetTeam); ownWeb leaves
// out web_search and web_fetch, for a program that has its own (OwnWeb).
func ToolsOf(set string, ownWeb bool) []Tool {
	var out []Tool
	for _, t := range allTools() {
		if ownWeb && (t.Name == "web_search" || t.Name == "web_fetch") || set == SetSolo && teamOnly[t.Name] {
			continue
		}
		if set == SetSolo && t.Name == "delegate" {
			t = soloDelegate
		}
		out = append(out, t)
	}
	if set == SetSolo {
		out = append(out, teamTool)
	}
	return out
}

// teamTool is the one tool through which a conversation that started on
// its own uses the team tools once it has a team: its tool list stays the
// one it started with, so the model's prompt cache holds. About 0.5 KB a
// request, where the team tools themselves are about 4.2 KB
// (TestToolBudget).
var teamTool = Tool{Name: "team", Description: `Your team's other tools, once you have a team (your first delegate makes one). Call with action and args, e.g. {"action": "wait_for_message", "args": {"timeout_seconds": 120}}; action "list" shows each action's args.`,
	InputSchema: schema(`"action":{"type":"string","enum":["list","list_agents","read_inbox","wait_for_message","delegate","dismiss","report","consult","share","answer_approval"]},"args":{"type":"object"}`, "action")}

// teamHead heads the list of the team tool's actions.
const teamHead = "Your team's actions (call team with action and args):\n"

// teamActions are the tools the team tool runs: the team-only ones and
// the whole delegate (to= a teammate).
func teamActions() []Tool {
	var out []Tool
	for _, t := range allTools() {
		if teamOnly[t.Name] || t.Name == "delegate" {
			out = append(out, t)
		}
	}
	return out
}

// teamCall turns a call of the team tool into the call of the tool it
// names; done is set when the answer is already there (the list, or a
// mistake).
func teamCall(args json.RawMessage) (tool string, targs json.RawMessage, done *Result) {
	var a struct {
		Action string          `json:"action"`
		Args   json.RawMessage `json:"args"`
	}
	_ = json.Unmarshal(args, &a)
	act := strings.TrimSpace(a.Action)
	if act == "" || act == "list" {
		r := Text(describeTools(teamHead, teamActions()))
		return "", nil, &r
	}
	if act == "list_teammates" {
		act = "list_agents"
	}
	if !teamOnly[act] && act != "delegate" {
		r := Errorf("team has no action %q: call it with action \"list\" to see them.", act)
		return "", nil, &r
	}
	targs = a.Args
	if len(targs) == 0 || string(targs) == "null" {
		targs = json.RawMessage(`{}`)
	}
	return act, targs, nil
}

// OwnWeb reports whether an agent program searches and fetches the web
// itself: Claude Code (WebSearch, WebFetch) and Codex (its web_search
// tool, which also opens pages). Any other program, known or not, gets
// Paddock's.
func OwnWeb(program string) bool { return program == "claude" || program == "codex" }

// soloDelegate is delegate as an agent on its own sees it: a new agent
// only, with the few fields a first delegation needs (once it has a team
// it gets the whole tool).
var soloDelegate = Tool{Name: "delegate", Description: "Give a task to a new agent, which Paddock starts in its own git worktree branched from your current files (any program: agent = claude, codex, ...). The task gets an id; the agent reports back to you with it.",
	InputSchema: schema(`"task":{"type":"string","description":"what to do, with everything the agent needs"},"agent":{"type":"string"},"model":{"type":"string"},"name":{"type":"string","description":"its role name, 2-6 characters in the person's language (后端, 测试; Backend, Tests)"}`, "task")}

func allTools() []Tool {
	return []Tool{
		{Name: "list_agents", Description: "List your team: name, role, program, model, status, device, branch and last report (you are marked; \"you\" is the person). all: also the agents of other teams and projects you may message, with their session ids.",
			InputSchema: schema(`"all":{"type":"boolean"},"project":{"type":"string","description":"only other teams' agents in this project"}`)},
		{Name: "send_message", Description: "Send a message to a teammate (name or session id), everyone (\"*\"), the person (\"you\"), or an agent of another team (\"project/name\" or its session id). Attachments are file paths in your working directory.",
			InputSchema: schema(`"to":{"type":"string"},"text":{"type":"string"},"attachments":{"type":"array","items":{"type":"string"}}`, "to", "text")},
		{Name: "read_inbox", Description: "Read messages sent to you that you have not read yet (marks them read). Set all to also list ones already read.",
			InputSchema: schema(`"all":{"type":"boolean"}`)},
		{Name: "wait_for_message", Description: "Wait until a message arrives for you (or the timeout passes) and return it. Use this when you need a teammate's answer before you can go on.",
			InputSchema: schema(`"timeout_seconds":{"type":"integer","description":"default 50, at most 600"},"from":{"type":"string","description":"only wait for messages from this teammate"}`)},
		{Name: "delegate", Description: "Give a task to a teammate (to) or to a new agent, which Paddock starts in its own git worktree branched from your current files (any program: agent = claude, codex, ...). The task gets an id; the agent reports back to you with it. Only inside your team.",
			InputSchema: schema(`"task":{"type":"string","description":"what to do, with everything the agent needs"},"to":{"type":"string","description":"a teammate's name or session id"},"agent":{"type":"string"},"model":{"type":"string"},"name":{"type":"string","description":"a new teammate's role name, 2-6 characters in the person's language (后端, 测试; Backend, Tests), never a vendor or model"},"role":{"type":"string"},"mode":{"type":"string","enum":["plan","ask","edit","auto","bypass"]},"device":{"type":"string","description":"a device name, or \"auto\"; default your machine"},"dir":{"type":"string","description":"the project's checkout on that device"},"keep":{"type":"boolean","description":"keep it running after it reports done"}`, "task")},
		{Name: "dismiss", Description: "Close a teammate in your subtree, or use idle to close all idle teammates in your subtree. Their conversations and worktrees stay. The result lists closed members and unmerged branches.",
			InputSchema: schema(`"to":{"type":"string","description":"teammate name, session id, or idle"},"force":{"type":"boolean","description":"allow stopping a running member named explicitly"}`, "to")},
		{Name: "consult", Description: "Ask your team's advisor, a strong model that reads your work and never changes anything, for advice: before substantive work on a non-trivial task, before an irreversible step, or when you are stuck twice on the same thing. Paddock gives it your task, your changes so far and your last messages; it returns the advisor's answer. If it says do not proceed, stop and rethink. Only for teams with an advisor.",
			InputSchema: schema(`"question":{"type":"string","description":"what you want advice on, concretely"},"context":{"type":"string","description":"optional: your plan, an error, the options you weigh"}`, "question")},
		{Name: "report", Description: "Report on a task you were given, to whoever gave it (and the board). Give its task_id. status: done = the task is over, even if the result is poor; failed = it could not be done; stuck = you need help; working = progress. summary: at most three short lines. files: what you changed; deliverables: files or URLs you made. With an advisor or a review rule, a done report may be held until it is reviewed.",
			InputSchema: schema(`"task_id":{"type":"string"},"status":{"type":"string","enum":["done","failed","stuck","working"]},"summary":{"type":"string"},"files":{"type":"array","items":{"type":"string"}},"deliverables":{"type":"array","items":{"type":"string"}}`, "status", "summary")},
		{Name: "share", Description: "Share a file (path in your working directory) or a snippet of text with a teammate (or \"*\" / \"you\"). Use this, not present, to pass working files, drafts and notes between teammates.",
			InputSchema: schema(`"path":{"type":"string"},"snippet":{"type":"string"},"to":{"type":"string"},"note":{"type":"string"}`, "to")},
		{Name: "present", Description: "Present a finished deliverable to the human: a final file (report, page, screenshot, PDF, document, image, video) or a URL. Only final products: never plans, briefs, notes, memory, scratch or intermediate files, and never to hand a file to a teammate (use share for that). Files you merely write are not announced; Markdown is shown only when presented. It appears in the conversation and on the Deliverables page; presenting the same path again adds a version.",
			InputSchema: schema(`"path":{"type":"string"},"url":{"type":"string"},"title":{"type":"string"}`)},
		{Name: "web_search", Description: "Search the web; returns titles, URLs and snippets.",
			InputSchema: schema(`"query":{"type":"string"},"count":{"type":"integer","description":"results, default 8"}`, "query")},
		{Name: "web_fetch", Description: "Fetch a web page and return its readable text (markdown-ish), or the raw text for non-HTML content.",
			InputSchema: schema(`"url":{"type":"string"},"max_chars":{"type":"integer","description":"default 20000"}`, "url")},
		{Name: "generate_image", Description: "Generate an image from a prompt with an image-capable subscription in Paddock's pool (e.g. ChatGPT/Codex image generation). Saves a PNG in your working directory and presents it.",
			InputSchema: schema(`"prompt":{"type":"string"},"size":{"type":"string","description":"e.g. 1024x1024, 1536x1024, auto"},"path":{"type":"string","description":"where to save, relative to your directory"}`, "prompt")},
		{Name: "answer_approval", Description: "Answer a pending approval (or a plan's approval) assigned to you by a teammate below you. Your reason reaches the teammate. escalate leaves it to the person.",
			InputSchema: schema(`"id":{"type":"string"},"decision":{"type":"string","enum":["allow","deny","escalate"]},"reason":{"type":"string"}`, "id", "decision")},
		{Name: "request_mode", Description: "Ask your delegator or the person to switch your session's permission mode, e.g. to bypass for a long run of builds and tests instead of asking at every step. Modes: ask (every step asks), edit (edits inside the workspace allowed), plan (read-only planning), auto (only risky steps ask), bypass (everything allowed without asking). Waits for the answer; approved, the mode switches at once and switches back when the duration ends or your task is done.",
			InputSchema: schema(`"mode":{"type":"string","enum":["ask","edit","plan","auto","bypass"]},"reason":{"type":"string","description":"why you need it, shown to the person"},"duration":{"type":["string","integer"],"description":"how long: minutes, or e.g. \"30m\", \"2h\"; omit for until your task is done"}`, "mode", "reason")},
		{Name: "vision", Description: "Ask a vision-capable model a question about an image (path in your working directory, URL, or attachment hash). For models that cannot see images themselves.",
			InputSchema: schema(`"image":{"type":"string"},"question":{"type":"string"}`, "image", "question")},
	}
}
