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
const Instructions = `This is Paddock's team bus. You may be one of several AI coding agents (possibly from different vendors) working on the same task, each in its own git worktree. Use list_teammates to see the team, send_message / read_inbox / wait_for_message to talk (the person supervising is "you"), delegate to hand a sub-task to a teammate or a new agent, report to update your status on the board (always report "done" with a summary when you finish a task you were given), present to show finished files (screenshots, pages, reports) to the person, request_mode to ask for a different permission mode (e.g. bypass for a while).`

func schema(props string, required ...string) json.RawMessage {
	req, _ := json.Marshal(required)
	if required == nil {
		req = []byte("[]")
	}
	return json.RawMessage(`{"type":"object","properties":{` + props + `},"required":` + string(req) + `}`)
}

// Tools lists the bus tools.
func Tools() []Tool {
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
			InputSchema: schema(`"task":{"type":"string","description":"what to do, with everything the agent needs to know"},"to":{"type":"string","description":"existing teammate name or session id"},"agent":{"type":"string"},"model":{"type":"string"},"device":{"type":"string","description":"machine to run on: a device name from list_teammates/the board, \"auto\" (least loaded machine with the agent), or omit for your own machine"},"dir":{"type":"string","description":"the project's checkout on that device (default: same path as your repository)"},"name":{"type":"string","description":"the new teammate's role name, 2-6 characters, in the person's language: e.g. 后端, 前端, 测试, 代码审查 (or Backend, Tests, Review). Name the role, never the vendor, model or an id (not Claude, Codex, GPT, ...). Omit to have one made from the task."},"role":{"type":"string","description":"e.g. frontend, backend, tests, review"}`, "task")},
		{Name: "ask", Description: "Ask for help by capability, e.g. capability \"vision\" with an image path, \"frontend\", \"review\", \"search\". Paddock routes the question to a teammate with that skill or a suitable model and returns the answer (or says where it will arrive).",
			InputSchema: schema(`"capability":{"type":"string"},"question":{"type":"string"},"image":{"type":"string","description":"optional image path or URL"}`, "capability", "question")},
		{Name: "report", Description: "Report your progress or completion; it shows on the board and is sent to whoever gave you the task. status: working, blocked, done or failed.",
			InputSchema: schema(`"status":{"type":"string","enum":["working","blocked","done","failed"]},"summary":{"type":"string"}`, "status", "summary")},
		{Name: "share", Description: "Share a file (path in your working directory) or a snippet of text with a teammate (or \"*\" / \"you\").",
			InputSchema: schema(`"path":{"type":"string"},"snippet":{"type":"string"},"to":{"type":"string"},"note":{"type":"string"}`, "to")},
		{Name: "present", Description: "Present a finished deliverable to the human: a file (screenshot, page, PDF, report, image) or a URL. It appears on the Deliverables page; presenting the same path again adds a version.",
			InputSchema: schema(`"path":{"type":"string"},"url":{"type":"string"},"title":{"type":"string"}`)},
		{Name: "publish", Description: "Publish a file as a share link (currently a local link on this machine).",
			InputSchema: schema(`"path":{"type":"string"},"title":{"type":"string"}`, "path")},
		{Name: "web_search", Description: "Search the web; returns titles, URLs and snippets.",
			InputSchema: schema(`"query":{"type":"string"},"count":{"type":"integer","description":"results, default 8"}`, "query")},
		{Name: "web_fetch", Description: "Fetch a web page and return its readable text (markdown-ish), or the raw text for non-HTML content.",
			InputSchema: schema(`"url":{"type":"string"},"max_chars":{"type":"integer","description":"default 20000"}`, "url")},
		{Name: "generate_image", Description: "Generate an image from a prompt with an image-capable subscription in Paddock's pool (e.g. ChatGPT/Codex image generation). Saves a PNG in your working directory and presents it.",
			InputSchema: schema(`"prompt":{"type":"string"},"size":{"type":"string","description":"e.g. 1024x1024, 1536x1024, auto"},"path":{"type":"string","description":"where to save, relative to your directory"}`, "prompt")},
		{Name: "request_mode", Description: "Ask the person to switch your session's permission mode, e.g. to bypass for a long run of builds and tests instead of asking at every step. Modes: ask (every step asks), edit (edits inside the workspace allowed), plan (read-only planning), bypass (everything allowed except dangerous operations, which always ask). Waits for the answer; approved, the mode switches at once and switches back when the duration ends or your task is done.",
			InputSchema: schema(`"mode":{"type":"string","enum":["ask","edit","plan","bypass"]},"reason":{"type":"string","description":"why you need it, shown to the person"},"duration":{"type":["string","integer"],"description":"how long: minutes, or e.g. \"30m\", \"2h\"; omit for until your task is done"}`, "mode", "reason")},
		{Name: "vision", Description: "Ask a vision-capable model a question about an image (path in your working directory, URL, or attachment hash). For models that cannot see images themselves.",
			InputSchema: schema(`"image":{"type":"string"},"question":{"type":"string"}`, "image", "question")},
	}
}
