package client

import (
	"context"
	"net/http"
	"time"
)

// Beyond Source, what the app can do is in the domain interfaces below.
// Every source implements the seven *API interfaces: Live against the
// Hub, Mock (and Empty) on the sample in memory.
//
// After them come the few things only a running Hub can do. Live
// implements them and Mock does not, so each stays small: a page that
// needs one asks with a type assertion and hides what is missing.
var (
	_ Source          = (*Live)(nil)
	_ WorkspaceAPI    = (*Live)(nil)
	_ SessionAPI      = (*Live)(nil)
	_ TeamAPI         = (*Live)(nil)
	_ QuotaRoutingAPI = (*Live)(nil)
	_ LibraryAPI      = (*Live)(nil)
	_ NodeAPI         = (*Live)(nil)
	_ SettingsAPI     = (*Live)(nil)

	_ HubLink        = (*Live)(nil)
	_ HistoryOps     = (*Live)(nil)
	_ UsageRefresher = (*Live)(nil)
	_ PoolImporter   = (*Live)(nil)
	_ StrategySetter = (*Live)(nil)
	_ FailoverSetter = (*Live)(nil)
	_ LocalAgents    = (*Live)(nil)
	_ HubBrowser     = (*Live)(nil)
)

// WorkspaceAPI is the conversations as a whole and what runs over them:
// the list, projects' folders, automation rules, workflows and the
// secretary.
type WorkspaceAPI interface {
	// List returns the conversations matching f whose text (titles,
	// messages, tool calls) contains query, newest first.
	List(ctx context.Context, f ConvFilter, query string) ([]ConversationRow, error)
	// Split cuts the node id and everything under it out of its tree into
	// an independent tree, in projectID ("" keeps its project). The old
	// parent keeps a link to it (Agent.SplitFrom).
	Split(ctx context.Context, id, projectID string) error
	// Move moves a tree to another project; a node that is not a tree's
	// root is split out into it first.
	Move(ctx context.Context, id, projectID string) error
	// Attach hangs the node id (and its subtree) under parentID.
	Attach(ctx context.Context, id, parentID string) error
	// Export renders a conversation, or its whole tree, as format
	// (markdown | json | link).
	Export(ctx context.Context, id, format string, tree bool) (*ExportResult, error)
	// Importable lists the agents' own local histories that can be
	// imported (~/.claude/projects/*/*.jsonl, ~/.codex/sessions…).
	Importable(ctx context.Context) ([]ImportCandidate, error)
	// Import makes independent conversations of candidates; it returns
	// their session ids.
	Import(ctx context.Context, ids []string) ([]string, error)
	// ImportBatched imports ids a batch at a time. On a failure it returns
	// the sessions made so far with the error (an *ImportStopped), never
	// dropping them.
	ImportBatched(ctx context.Context, ids []string, progress ImportProgress) ([]string, error)
	// Archive takes a conversation and its subtree off the board (they
	// stay searchable); archived false brings them back.
	Archive(ctx context.Context, id string, archived bool) error
	// Delete removes a conversation and its subtree with their
	// attachments, deliverables and checkpoint references.
	Delete(ctx context.Context, id string) error

	// ListDirs lists the folders of path on a device, for the folder
	// picker; MakeFolder and CloneRepo make a project's folder there.
	ListDirs(ctx context.Context, device, path string) (*DirList, error)
	MakeFolder(ctx context.Context, device, path string, git bool) (string, error)
	CloneRepo(ctx context.Context, device, url, path string) (string, error)

	AutoRules(ctx context.Context) ([]AutoRule, error)
	// SaveAutoRule creates (no ID) or replaces a rule.
	SaveAutoRule(ctx context.Context, r AutoRule) (*AutoRule, error)
	DeleteAutoRule(ctx context.Context, id string) error
	// RunAutoRule runs a rule now, as if its time or event had come.
	RunAutoRule(ctx context.Context, id string) error
	EnableAutoRule(ctx context.Context, id string, on bool) error
	// AutoRuleRuns are a rule's runs, newest first; for "" the recent runs
	// of every rule (and of pipelines, which hand over by themselves).
	AutoRuleRuns(ctx context.Context, id string) ([]AutoRuleRun, error)

	StartWorkflow(ctx context.Context, spec WorkflowSpec) (*WorkflowInfo, error)
	Workflows(ctx context.Context) ([]WorkflowInfo, error)
	// Pause stops a schedule, trigger, watch or loop from starting new runs
	// (paused true) or lets it go on.
	Pause(ctx context.Context, id string, paused bool) error
	// RunNow starts a run at once, as if its time or event had come.
	RunNow(ctx context.Context, id string) error
	// Disable turns a workflow off for good (disabled true) or back on.
	Disable(ctx context.Context, id string, disabled bool) error

	// OpenSecretary makes sure its conversation runs (created the first
	// time, resumed when stopped); it fails while the secretary is off.
	OpenSecretary(ctx context.Context) (*Secretary, error)
	// ResetSecretary starts a fresh conversation; its notes stay.
	ResetSecretary(ctx context.Context) (*Secretary, error)
	// SaveSecretary saves the settings: on starts it, off stops it.
	SaveSecretary(ctx context.Context, s SecretarySettings) (*Secretary, error)
	// SecretarySeen marks what it said as read.
	SecretarySeen(ctx context.Context) error
	// CompleteSecretaryAction records what became of an action the
	// secretary asked the app to take.
	CompleteSecretaryAction(ctx context.Context, id, outcome string) error
	// A proposal (a rule, a plan, work) is answered as any item of the
	// queue: AnswerWith, DecisionConfirm or DecisionDismiss (proposals.go).
	// AddGoal gives the Secretary a goal it drives (it must be on);
	// PatchGoal marks one done, dropped or active again.
	AddGoal(ctx context.Context, in GoalInput) (*SecretaryGoal, error)
	PatchGoal(ctx context.Context, id string, p GoalPatch) error
	// SetTimeZone sets 我的时区 (zone.go); rules keep their own zones.
	SetTimeZone(ctx context.Context, tz string) (string, error)

	// Scheduled deliver-by-deadline events and project .paddock/MEMORY.md (Domain 5).
	Deadlines(ctx context.Context, projectID string) ([]Deadline, error)
	CreateDeadline(ctx context.Context, ev Deadline) (*Deadline, error)
	UpdateDeadline(ctx context.Context, id string, patch map[string]any) (*Deadline, error)
	DeleteDeadline(ctx context.Context, id string) error
	SetDeliverableDeadline(ctx context.Context, deliverableID, eventID string) error
	ProjectMemory(ctx context.Context, projectID string) (*ProjectMemory, error)
	SaveProjectMemory(ctx context.Context, projectID, content string) (*ProjectMemory, error)
}

// SessionAPI is one conversation beyond Source's Prompt, Answer and
// Control: its options, queue, approvals, side thread, goal and splits.
type SessionAPI interface {
	// SetConfig sets option id of a running session: value is a select
	// option's value id (a string) or a boolean option's bool. "model"
	// also reaches an agent with only the older model selector.
	SetConfig(ctx context.Context, sessionID, id string, value any) error
	SetView(ctx context.Context, sessionID, view string) error
	Rename(ctx context.Context, id, name string) error
	// SessionFiles are the files of the session's directory matching q,
	// for "@" in the composer.
	SessionFiles(ctx context.Context, sessionID, q string) ([]string, error)
	EditDeliverable(ctx context.Context, id string, e DeliverableEdit) error
	// PreviewRestore returns the read-only file/diff preview before rewinding
	// a session to checkpoint (Domain 4).
	PreviewRestore(ctx context.Context, sessionID string, checkpoint int) (*RewindPreview, error)
	// Publish / Publications / Unpublish manage revocable external deliverable
	// share links via the relay (Domain 4).
	Publish(ctx context.Context, deliverableID string, opts PublishOptions) (*Publication, error)
	Publications(ctx context.Context) ([]Publication, error)
	Unpublish(ctx context.Context, shareID string) error
	// AttachBrowser gives the session the Hub's browser.
	AttachBrowser(ctx context.Context, sessionID string) error

	// SendQueued sends a waiting message now: delivery is DeliverSteer or
	// DeliverInterrupt; empty steers when the agent can and interrupts
	// otherwise.
	SendQueued(ctx context.Context, sessionID, queueID, delivery string) error
	// MoveQueued moves a waiting message to position to (0 goes next).
	MoveQueued(ctx context.Context, sessionID, queueID string, to int) error
	// ResumeQueue lets a paused queue go on.
	ResumeQueue(ctx context.Context, sessionID string) error

	AnswerWith(ctx context.Context, in AnswerInput) error
	AnswerBatch(ctx context.Context, ids []string, decision string) error
	ApprovalRules(ctx context.Context) ([]ApprovalRule, error)
	SaveApprovalRule(ctx context.Context, r ApprovalRule) (*ApprovalRule, error)
	DeleteApprovalRule(ctx context.Context, id string) error
	// SetMode switches a session's permission mode live; minutes > 0
	// time-boxes it (bypass), after which it returns to the agent's default.
	SetMode(ctx context.Context, sessionID, mode string, minutes int) error
	// RevokeMode ends a time-boxed mode now (back to the mode before it),
	// or, when the mode is not time-boxed, returns the session to ask.
	RevokeMode(ctx context.Context, sessionID string) error

	// AskSide asks the session's side thread (starting it when there is
	// none) and returns the side thread's session id. The session's own
	// conversation is not touched.
	AskSide(ctx context.Context, sessionID string, in PromptInput) (string, error)
	// Side is the session's side thread; nil when it has none.
	Side(ctx context.Context, sessionID string) (*SideThread, error)
	// EndSide ends the side thread (Clear).
	EndSide(ctx context.Context, sessionID string) error
	// ContinueSide makes the side thread a conversation of its own: a fork
	// of the session with the side conversation too. It returns the new
	// session's id; the side thread ends.
	ContinueSide(ctx context.Context, sessionID string) (string, error)

	// StopBackground asks the agent to stop one of the session's
	// background tasks.
	StopBackground(ctx context.Context, sessionID, taskID string) error
	// ControlGoal sets, pauses, resumes or stops the session's goal (a
	// Goal* action) at once, whatever the agent is doing, for any program:
	// agentd runs it as the program's own goal or as Paddock's rounds.
	// With GoalSet, check (at most one) is the goal's Check.
	ControlGoal(ctx context.Context, sessionID, action, objective string, check ...string) error
	SetGoalWithImages(ctx context.Context, sessionID, objective, check string, images []ImageInput) error

	// SuggestSplit reads the conversation (or the selection) with a cheap
	// model and proposes lines, each with a goal, its messages and files
	// and a recommended agent, model and device.
	SuggestSplit(ctx context.Context, sessionID string, sel SplitSelection) ([]SplitLine, error)
	// PreviewSplit fills each line's context pack for review.
	PreviewSplit(ctx context.Context, sessionID string, lines []SplitLine) ([]SplitLine, error)
	// SplitLines starts the lines (with their edited packs); it returns the new
	// sessions, in the lines' order.
	SplitLines(ctx context.Context, sessionID string, req SplitRequest) ([]string, error)
	// SplitState is what the conversation shows about its splits: the
	// lines split out of it, and an agent's suggestion to split, if any.
	SplitState(ctx context.Context, sessionID string) (*SplitState, error)
	// DismissSplitHint hides the suggestion card.
	DismissSplitHint(ctx context.Context, sessionID string) error
	// Rejoin joins lines back: their code merged (by the lead or a merge
	// agent) and/or a digest of their conversations added to this one. It
	// returns the session doing the merge, if any.
	Rejoin(ctx context.Context, sessionID string, in RejoinInput) (string, error)
}

// TeamAPI is a team of agents: its members, the work between them
// (fork, handoff, merge, review), its advisor and its drafts.
type TeamAPI interface {
	// Fork returns the new session's id.
	Fork(ctx context.Context, sessionID string, in ForkInput) (string, error)
	// Handoff returns the new session's id; the old one stops.
	Handoff(ctx context.Context, sessionID string, in HandoffInput) (string, error)
	// Rewind undoes the session's last turn: files and conversation.
	Rewind(ctx context.Context, sessionID string) error
	// RewindTo undoes the conversation back to before one user message,
	// given as the page's item (its id; its time for the stored message).
	RewindTo(ctx context.Context, sessionID, itemID string, at time.Time) error
	// Merge asks the task's lead to merge sessions' branches.
	Merge(ctx context.Context, taskID string, sessions []string) (string, error)
	// SendTeam posts the human's message on a task's bus ("" is the lead),
	// with files attached (images or any file, 32 MB each at most): agentd
	// stores them as attachments and copies them into each recipient's
	// directory.
	SendTeam(ctx context.Context, taskID, to, text string, files ...FileInput) error
	// StopTask stops every member of a task.
	StopTask(ctx context.Context, taskID string) error
	// SetTeamAutoMerge is a team's own auto-merge: true, false, or nil to
	// follow the Hub's.
	SetTeamAutoMerge(ctx context.Context, team string, on *bool) error

	// AddAgent starts a teammate under in.Parent (an agent of the
	// session's team; the lead when empty), with the task told to it, and
	// returns its session.
	AddAgent(ctx context.Context, sessionID string, in AddAgentInput) (string, error)
	// AttachAgent makes session work under parent.
	AttachAgent(ctx context.Context, session, parent string) error
	// DetachAgent takes session out of its team: under no one again.
	DetachAgent(ctx context.Context, session string) error
	CloseIdleMembers(ctx context.Context, team string) error
	DismissMember(ctx context.Context, team, session string) error
	// CloseIdle closes the team's idle members and says how many.
	CloseIdle(ctx context.Context, team string) (int, error)
	// CleanWorktrees lists the task's member worktrees (dryRun) or removes
	// those of the sessions in remove.
	CleanWorktrees(ctx context.Context, taskID string, dryRun bool, remove []string) ([]MemberWorktree, error)

	// AddAdvisor gives a running team an advisor.
	AddAdvisor(ctx context.Context, taskID string, spec AdvisorSpec) error
	// SetAdvisor changes its switches, caps or model.
	SetAdvisor(ctx context.Context, taskID string, spec AdvisorSpec) error
	// RemoveAdvisor ends it.
	RemoveAdvisor(ctx context.Context, taskID string) error
	// AskAdvisor asks it about the work of a session of the team; the
	// answer shows in that conversation when it comes.
	AskAdvisor(ctx context.Context, taskID, sessionID, question string) error

	// Review starts a review of the session's changes.
	Review(ctx context.Context, sessionID string, in ReviewInput) error
	// SendBackReview gives a review's findings to the session (its author)
	// as its next message.
	SendBackReview(ctx context.Context, sessionID, reviewID string) error
	// RetryReview asks a review that did not finish again, of the same
	// reviewer, on the same card.
	RetryReview(ctx context.Context, sessionID, reviewID string) error
	// SetReviewRule puts the rule on a team's agent; DropReviewRule takes
	// it off.
	SetReviewRule(ctx context.Context, sessionID string, in ReviewRuleInput) error
	DropReviewRule(ctx context.Context, sessionID string) error

	// PutDraft makes a draft (no ID) or changes one; it returns it as
	// the Hub keeps it.
	PutDraft(ctx context.Context, d Draft) (Draft, error)
	// DeleteDraft removes one; the drafts under it move under its parent.
	DeleteDraft(ctx context.Context, id string) error
	// LaunchDrafts starts drafts, and the drafts they are under first.
	LaunchDrafts(ctx context.Context, ids []string) error
}

// QuotaRoutingAPI is the pool: providers, accounts and sign-ins, the
// routing groups over them, and sharing the pool on the LAN.
type QuotaRoutingAPI interface {
	Presets(ctx context.Context) ([]Preset, error)
	AddProvider(ctx context.Context, preset, plan, key string) (string, error)
	SetProviderKey(ctx context.Context, provider, key string) error
	RemoveProvider(ctx context.Context, provider string) error
	RemoveAccount(ctx context.Context, provider, account string) error
	SetOwnLoginPooled(ctx context.Context, kind string, pooled bool) error

	StartSignIn(ctx context.Context, kind string) (*SignIn, error)
	SignInStatus(ctx context.Context, id string) (*SignIn, error)
	PasteSignIn(ctx context.Context, id, text string) (*SignIn, error)
	CancelSignIn(ctx context.Context, id string) error

	// PutGroup saves group g whole; create refuses a name in use.
	PutGroup(ctx context.Context, g Group, create bool) error
	// DeleteGroup removes a custom group, or resets an automatic one.
	// A group other groups name is kept unless force: InUse says where.
	DeleteGroup(ctx context.Context, id string, force bool) error
	SetTiers(ctx context.Context, group string, tiers *Tiers) error
	TryRoute(ctx context.Context, model, shape string) (*TryResult, error)
	TryRouteForHarness(ctx context.Context, model, harness, shape string) (*TryResult, error)
	// TryRouteAs is TryRouteForHarness asked as role: "lead",
	// "teammates", "titles" or "" (a group's DefaultFor).
	TryRouteAs(ctx context.Context, model, harness, role, shape string) (*TryResult, error)
	PoolSummary(ctx context.Context) (*PoolSummary, error)
	ExportRouting(ctx context.Context) ([]byte, error)
	// ImportRouting previews file (apply false) or applies it; mapping
	// maps refs the pool lacks to ones it has ("" skips).
	ImportRouting(ctx context.Context, file []byte, mapping map[string]string, apply bool) (*ImportPreview, error)
	UndoImport(ctx context.Context) error

	PoolLend(ctx context.Context) (*PoolLend, error)
	SetPoolLend(ctx context.Context, on bool) error
	LANOffer(ctx context.Context) (*LANOffer, error)
	SetPeerLimits(ctx context.Context, id string, l LANLimits) error
	RemovePeer(ctx context.Context, id string) error
	JoinPool(ctx context.Context, code string) error
	SetSourceFirst(ctx context.Context, id string, first bool) error
	LeavePool(ctx context.Context, id string) error
}

// LibraryAPI is the library of MCP servers and skills: the catalog,
// importing from the agents' own configuration, and syncing to them.
type LibraryAPI interface {
	// Catalog is the catalog as the Hub has it, with what is installed
	// from it here (CatalogItem.Installed). OldHub(OldHubCatalog): the Hub has no
	// catalog to serve.
	Catalog(ctx context.Context) (*Catalog, error)
	// PlanCatalog says what installing id (of a collection, skills; all
	// when none) does here, writing nothing; for an installed item at an
	// older commit, what the update changes.
	PlanCatalog(ctx context.Context, id string, skills []string) (*CatalogPlan, error)
	InstallCatalog(ctx context.Context, id string, o CatalogInstallOptions) error
	RemoveCatalog(ctx context.Context, id string) error
	// SkillMD is a skill's SKILL.md at the pinned commit (skill names one
	// of a collection), plain text.
	SkillMD(ctx context.Context, id, skill string) (string, error)

	// ImportSources lists where servers and skills can be imported from
	// on the Hub; project adds that project's MCP locations.
	ImportSources(ctx context.Context, project string) (*ImportLocations, error)
	// PreviewImport plans an import of src (Kind says MCP or skills) and
	// writes nothing.
	PreviewImport(ctx context.Context, src ImportSource, o ImportOptions) (*ImportPlan, error)
	// ImportLibrary imports src; o.Only takes just the names picked.
	ImportLibrary(ctx context.Context, src ImportSource, o ImportOptions) (*ImportPlan, error)
	// SyncLibrary gives the library to the agents (all present when agents
	// is empty).
	SyncLibrary(ctx context.Context, dryRun bool, agents []string) (*SyncReport, error)
	// SwitchServer turns an MCP server of the library on or off for one
	// program: off takes it out of that program's config, on puts it back.
	SwitchServer(ctx context.Context, name, program string, on bool) error
}

// NodeAPI is the Hub's machines: adding, naming and removing them, and
// installing agent programs on one.
type NodeAPI interface {
	// AddNode adds an SSH host; an unknown host key returns
	// *UnknownHostError, to be confirmed with trust set to its fingerprint;
	// a host that refuses every key returns *PasswordError, to be added
	// again with its password (used once to install the Hub's key).
	AddNode(ctx context.Context, host, name, trust, password string) error
	InviteNode(ctx context.Context, name string) (*NodeInvite, error)
	RemoveNode(ctx context.Context, name string) error
	// RenameNode sets the name a machine is shown by ("local": the Hub);
	// empty goes back to the default.
	RenameNode(ctx context.Context, name, label string) error
	ReconnectNode(ctx context.Context, name string) error
	NodeLogs(ctx context.Context, name string) (string, error)
	SSHHosts(ctx context.Context) ([]SSHHost, error)
	// MakeHub makes the machine at host a Hub, telling each step.
	MakeHub(ctx context.Context, host, trust, password, name string, step func(HubStep)) (*HubMade, error)
	InstallAgentOn(ctx context.Context, device, agent string) (*AgentInstall, error)
	AgentInstallStatusOn(ctx context.Context, device, agent string) (*AgentInstall, error)
}

// SettingsAPI is what Settings changes on the Hub: agents' defaults,
// privacy, when idle agents stop, auto-merge, and storage.
type SettingsAPI interface {
	SetDefault(ctx context.Context, agent string, d AgentDefault) error
	SetMask(ctx context.Context, on bool) error
	IdleMinutes(ctx context.Context) (int, error)
	SetIdleMinutes(ctx context.Context, n int) error
	HubSwitches(ctx context.Context) (HubSwitches, error)
	// SetHubSwitches changes the ones given (nil: unchanged).
	SetHubSwitches(ctx context.Context, merge, clean *bool) error
	Storage(ctx context.Context) (Storage, error)
	SetStorageLimits(ctx context.Context, l StorageLimits) error
	CleanUp(ctx context.Context) (CleanupResult, error)
}

// HubLink is what goes over a real link to a Hub.
type HubLink interface {
	// Retry tries the link again now instead of waiting for the next try.
	Retry()
	// StreamFile streams a deliverable in the range asked for (rng is a
	// Range header, or empty for all of it).
	StreamFile(ctx context.Context, ref, rng string) (*http.Response, error)
	// Diagnose is the Hub's diagnostics, about session when given.
	Diagnose(ctx context.Context, session string) (string, error)
}

// HistoryOps is a source that keeps only a window of a conversation in
// memory and fetches what came before it.
type HistoryOps interface {
	// Older returns up to limit items that come before the item before
	// (an item id), oldest first.
	Older(ctx context.Context, sessionID, before string, limit int) ([]Item, error)
}

// UsageRefresher reads the accounts' usage from their providers.
type UsageRefresher interface {
	RefreshUsage(ctx context.Context) (reading bool, err error)
	// RefreshUsageNow is the Refresh button: a read even when nothing is
	// old (an account that could not be read is tried again).
	RefreshUsageNow(ctx context.Context) (reading bool, err error)
}

// PoolImporter takes the sign-ins found on the Hub's machines into the
// pool.
type PoolImporter interface {
	ImportSignIn(ctx context.Context, s MachineSignIn) (*PoolImport, error)
	RescanAccounts(ctx context.Context) (added int, restart bool, err error)
}

// AccountPrefsSetter sets one account's settings (id "provider/account"):
// paused, priority, renewal date. A Hub without it refuses (404/400).
type AccountPrefsSetter interface {
	SetAccountPrefs(ctx context.Context, id string, prefs AccountPrefs) error
}

// StrategySetter says how a provider's accounts take turns.
type StrategySetter interface {
	SetStrategy(ctx context.Context, provider, strategy string) error
}

// FailoverSetter says when the pool goes on to the next account.
type FailoverSetter interface {
	SetFailover(ctx context.Context, mode string) error
}

// LocalAgents are the agent programs of the Hub's own machine:
// installing one and setting it up to go through the pool or directly.
type LocalAgents interface {
	InstallAgent(ctx context.Context, agent string) (*AgentInstall, error)
	AgentInstallStatus(ctx context.Context, agent string) (*AgentInstall, error)
	AgentSetup(ctx context.Context, agent string) (*AgentSetup, error)
	SetUpAgent(ctx context.Context, agent, mode, model string) (*AgentSetup, error)
}

// HubBrowser is the browser on the Hub's machine.
type HubBrowser interface {
	BrowserStatus(ctx context.Context) (*BrowserStatus, error)
	// OpenBrowser starts the browser on the Hub's machine (and brings it
	// to the front where that machine has a screen).
	OpenBrowser(ctx context.Context) error
	SetBrowserAgents(ctx context.Context, on bool) error
	// BrowserShot is a small JPEG of a tab.
	BrowserShot(ctx context.Context, tab string) ([]byte, error)
	// BrowserFrame is the viewer's picture of a tab; ask a few times a
	// second while the viewer shows, with the last picture's tag.
	BrowserFrame(ctx context.Context, tab, have string) (*BrowserFrame, error)
	BrowserInput(ctx context.Context, tab string, events []BrowserInput) error
}

// ChangeTeller is a source that tells of a change while it is made, on the
// goroutine that makes it and maybe under its locks: fn must not call the
// source back.
type ChangeTeller interface {
	TellChanges(fn func(Change)) (stop func())
}
