package mcpbus

import "encoding/json"

// Tool is an MCP tool definition.
type Tool struct {
	Name        string          `json:"name"`
	Title       string          `json:"title,omitempty"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"inputSchema"`
}

// Instructions is what the server tells the agent about itself.
const Instructions = `This is Paddock's team bus. You may be one of several AI coding agents (possibly from different vendors) working on the same task, each in its own git worktree. Use list_teammates to see the team, send_message / read_inbox / wait_for_message to talk (the person supervising is "you"), delegate to hand a sub-task to a teammate or a new agent, report to update your status on the board (always report "done" with a summary when you finish a task you were given), present to show finished results meant for the person (reports, pages, screenshots, documents; never plans, briefs, notes, memory or scratch files), request_mode to ask for a different permission mode (e.g. bypass for a while).`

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
		{Name: "overview", Description: "What is going on on this Hub: the projects, teams and agents (status, what each is doing, its last report, errors), how many approvals wait and how many messages to the person are unread.",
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
const SoloInstructions = `This is Paddock's bus. present shows finished results meant for the person (reports, pages, screenshots, documents; never plans, briefs, notes, memory or scratch files); request_mode asks for a different permission mode (e.g. bypass for a while).`

// The tool sets (ToolsetCall's answer): an agent on its own gets the
// tools that need no teammate; a member of a team, or of one with an
// advisor, gets them all.
const (
	SetSolo = "solo"
	SetTeam = "team"
	// ToolsetCall is the call the server makes to agentd to learn its
	// session's set; it is not a tool the agent sees.
	ToolsetCall = "_toolset"
)

// teamOnly are the tools only of use with a teammate or an advisor.
var teamOnly = map[string]bool{"list_teammates": true, "send_message": true, "read_inbox": true, "wait_for_message": true,
	"delegate": true, "answer_approval": true, "dismiss": true, "report": true, "consult": true, "share": true}

// ToolsOf lists the bus tools of a set (SetSolo, SetTeam); ownWeb leaves
// out web_search and web_fetch, for a program that has its own (OwnWeb).
func ToolsOf(set string, ownWeb bool) []Tool {
	var out []Tool
	for _, t := range allTools() {
		if ownWeb && (t.Name == "web_search" || t.Name == "web_fetch") || set == SetSolo && teamOnly[t.Name] {
			continue
		}
		out = append(out, t)
	}
	return out
}

// OwnWeb reports whether an agent program searches and fetches the web
// itself: Claude Code (WebSearch, WebFetch) and Codex (its web_search
// tool, which also opens pages). Any other program, known or not, gets
// Paddock's.
func OwnWeb(program string) bool { return program == "claude" || program == "codex" }

func allTools() []Tool {
	return []Tool{
		{Name: "list_teammates", Description: "List the agents on your team: name, role, agent program, model, status, device, branch and their last report. Includes yourself (marked) and the human (\"you\").",
			InputSchema: schema(``)},
		{Name: "send_message", Description: "Send a message to a teammate (by name or session id), to everyone (\"*\"), or to the human supervising (\"you\"). Attachments are file paths in your working directory.",
			InputSchema: schema(`"to":{"type":"string","description":"teammate name or session id, \"*\" for everyone, \"you\" for the human"},"text":{"type":"string"},"attachments":{"type":"array","items":{"type":"string"},"description":"file paths to attach"}`, "to", "text")},
		{Name: "read_inbox", Description: "Read messages sent to you that you have not read yet (marks them read). Set all to also list ones already read.",
			InputSchema: schema(`"all":{"type":"boolean"}`)},
		{Name: "wait_for_message", Description: "Wait until a message arrives for you (or the timeout passes) and return it. Use this when you need a teammate's answer before you can go on.",
			InputSchema: schema(`"timeout_seconds":{"type":"integer","description":"default 50, at most 600"},"from":{"type":"string","description":"only wait for messages from this teammate"}`)},
		{Name: "delegate", Description: "Hand a sub-task to someone. With `to`, the task goes to that existing teammate. Otherwise Paddock starts a new agent (any vendor: agent = claude, codex, antigravity, opencode, ...; optionally a model) in its own git worktree branched from your current files, adds it to your team and gives it the task. It reports back to you when done.",
			InputSchema: schema(`"task":{"type":"string","description":"what to do, with everything the agent needs to know"},"to":{"type":"string","description":"existing teammate name or session id"},"agent":{"type":"string"},"model":{"type":"string"},"device":{"type":"string","description":"machine to run on: a device name from list_teammates/the board, \"auto\" (least loaded machine with the agent), or omit for your own machine"},"dir":{"type":"string","description":"the project's checkout on that device (default: same path as your repository)"},"name":{"type":"string","description":"the new teammate's role name, 2-6 characters, in the person's language: e.g. 后端, 前端, 测试, 代码审查 (or Backend, Tests, Review). Name the role, never the vendor, model or an id (not Claude, Codex, GPT, ...). Omit to have one made from the task."},"role":{"type":"string","description":"e.g. frontend, backend, tests, review"},"mode":{"type":"string","enum":["plan","ask","edit","auto","bypass"],"description":"permission mode for the new session"},"keep":{"type":"boolean","default":false,"description":"keep a new teammate running after it reports done; by default its process closes and its conversation and worktree stay"}`, "task")},
		{Name: "dismiss", Description: "Close a teammate in your subtree, or use idle to close all idle teammates in your subtree. Their conversations and worktrees stay. The result lists closed members and unmerged branches.",
			InputSchema: schema(`"to":{"type":"string","description":"teammate name, session id, or idle"},"force":{"type":"boolean","description":"allow stopping a running member named explicitly"}`, "to")},
		{Name: "consult", Description: "Ask your team's advisor, a strong model that reads your work and never changes anything, for advice: before substantive work on a non-trivial task, before an irreversible step, or when you are stuck twice on the same thing. Paddock gives it your task, your changes so far and your last messages; it returns the advisor's answer. If it says do not proceed, stop and rethink. Only for teams with an advisor.",
			InputSchema: schema(`"question":{"type":"string","description":"what you want advice on, concretely"},"context":{"type":"string","description":"optional: your plan, an error, the options you weigh"}`, "question")},
		{Name: "report", Description: "Report your progress or completion; it shows on the board and is sent to whoever gave you the task. status: working, blocked, done or failed. With an advisor, a done report may first be reviewed: if the advisor asks for changes, the report is held and you get its review.",
			InputSchema: schema(`"status":{"type":"string","enum":["working","blocked","done","failed"]},"summary":{"type":"string"}`, "status", "summary")},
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
