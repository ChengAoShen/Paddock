package client

import "paddock/internal/convfold"

// The conversation's model and its fold live in internal/convfold, shared
// with the Hub (docs/DESIGN-代码结构.md 六): the Hub folds a session's events
// and streams the result (live_items.go); the app folds them itself only
// for an older Hub (oldhub.go). These are its names here.

type (
	AgentdEvent    = convfold.AgentdEvent
	AgentdSignIn   = convfold.AgentdSignIn
	AgentdToolCall = convfold.AgentdToolCall
	AllowanceRest  = convfold.AllowanceRest
	AllowanceWait  = convfold.AllowanceWait
	Attachment     = convfold.Attachment
	BackgroundTask = convfold.BackgroundTask
	ChangedFile    = convfold.ChangedFile
	Command        = convfold.Command
	ConfigChoice   = convfold.ConfigChoice
	ConfigOption   = convfold.ConfigOption
	Goal           = convfold.Goal
	Item           = convfold.Item
	ModelOption    = convfold.ModelOption
	ModeOption     = convfold.ModeOption
	Note           = convfold.Note
	PlanEntry      = convfold.PlanEntry
	QueuedPrompt   = convfold.QueuedPrompt
	Review         = convfold.Review
	ReviewFinding  = convfold.ReviewFinding
	SignInHold     = convfold.SignInHold
	Status         = convfold.Status
	SubAgentRef    = convfold.SubAgentRef
	ToolCall       = convfold.ToolCall
	wireOption     = convfold.WireOption
)

const (
	AllowanceWaiting      = convfold.AllowanceWaiting
	AllowanceResumed      = convfold.AllowanceResumed
	AllowanceCancelled    = convfold.AllowanceCancelled
	TaskRunning           = convfold.TaskRunning
	TaskPaused            = convfold.TaskPaused
	TaskDone              = convfold.TaskDone
	TaskFailed            = convfold.TaskFailed
	TaskStopped           = convfold.TaskStopped
	GoalRunning           = convfold.GoalRunning
	GoalPaused            = convfold.GoalPaused
	GoalDone              = convfold.GoalDone
	GoalStopped           = convfold.GoalStopped
	GoalFailed            = convfold.GoalFailed
	GoalByProgram         = convfold.GoalByProgram
	GoalByPaddock         = convfold.GoalByPaddock
	GoalReasonRounds      = convfold.GoalReasonRounds
	GoalReasonCancelled   = convfold.GoalReasonCancelled
	GoalReasonBlocked     = convfold.GoalReasonBlocked
	GoalReasonError       = convfold.GoalReasonError
	GoalReasonRestart     = convfold.GoalReasonRestart
	GoalReasonLimited     = convfold.GoalReasonLimited
	GoalReasonUnconfirmed = convfold.GoalReasonUnconfirmed
	GoalReasonCheck       = convfold.GoalReasonCheck
	GoalSet               = convfold.GoalSet
	GoalPause             = convfold.GoalPause
	GoalResume            = convfold.GoalResume
	GoalStop              = convfold.GoalStop
	CmdReview             = convfold.CmdReview
	CmdReviewBranch       = convfold.CmdReviewBranch
	CmdReviewCommit       = convfold.CmdReviewCommit
	CmdGoal               = convfold.CmdGoal
	MaxItems              = convfold.MaxItems
	MaxItemText           = convfold.MaxItemText
	OlderItemID           = convfold.OlderItemID
	StatusQueued          = convfold.StatusQueued
	StatusStarting        = convfold.StatusStarting
	StatusRunning         = convfold.StatusRunning
	StatusWaiting         = convfold.StatusWaiting
	StatusIdle            = convfold.StatusIdle
	StatusDone            = convfold.StatusDone
	StatusError           = convfold.StatusError
	StatusStopped         = convfold.StatusStopped
)

// conversation is a session's fold kept by the app.
type conversation = convfold.Conv

// newConversation folds in the pages' language.
func newConversation() *conversation { return convfold.New(Zh) }

func init() { AddZh(convfold.ZhText) }

// checkpointText is agentd's checkpoint message in the pages' language.
func checkpointText(m string) string { return convfold.CheckpointText(m, Zh) }

func itemSeq(id string) int { return convfold.ItemSeq(id) }

func CapText(s string) string { return convfold.CapText(s) }

func TrimWindow(items []Item) ([]Item, int) { return convfold.TrimWindow(items) }

func OlderNotice(n int, first Item) Item { return convfold.OlderNotice(n, first) }

func HasCommand(cmds []Command, name string) bool { return convfold.HasCommand(cmds, name) }

func PromptSource(origin string) string { return convfold.PromptSource(origin) }

func ReviewText(r *Review) string { return convfold.ReviewText(r) }

func TaskEndText(status string) string { return convfold.TaskEndText(status) }

func UnifiedDiff(path, old, new string) string { return convfold.UnifiedDiff(path, old, new) }
func IsDelegate(title string) bool             { return convfold.IsDelegate(title) }

func configOptions(list []wireOption) []ConfigOption { return convfold.ConfigOptions(list) }

func toolOf(tc AgentdToolCall) *ToolCall { return convfold.ToolOf(tc) }

// hiddenItem is the kind of an item kept for its place, never shown.
const hiddenItem = convfold.HiddenItem

func capRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

// EffortOption is the agent's thinking-effort option, when it has one.
func EffortOption(opts []ConfigOption) (ConfigOption, bool) { return convfold.EffortOption(opts) }

// OtherOptions are the options besides the model and the effort.
func OtherOptions(opts []ConfigOption) []ConfigOption { return convfold.OtherOptions(opts) }
