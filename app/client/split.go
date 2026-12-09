package client

import (
	"context"
	"time"
)

// Split (docs/archive/CONCEPTS-愿景-2026-11.md §5.1): a conversation becomes several lines, each
// with only the context it needs (a context pack), each handed to the
// agent that suits it; finished lines report back as result cards, and
// lines can be joined back. agentd's endpoints (split/suggest,
// split/preview, split, split_out records, rejoin) are documented in
// docs/archive/PLAN-旧版.md as they land; a source may implement Splitter, and the
// service says ErrUnsupported otherwise.
type Splitter interface {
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

// SplitSelection is what to split: messages, a passage of text, or a point
// in history (From: the code starts from that item's checkpoint). Empty:
// the whole conversation.
type SplitSelection struct {
	Items []string `json:"items,omitempty"`
	Text  string   `json:"text,omitempty"`
	From  string   `json:"from,omitempty"`
}

// SplitLine is one line of a split, as suggested and as edited.
type SplitLine struct {
	ID     string   `json:"id"`
	Name   string   `json:"name"` // a role name: 登录页, 后端接口
	Goal   string   `json:"goal"`
	Why    string   `json:"why,omitempty"` // why this agent / device
	Items  []string `json:"items,omitempty"`
	Files  []string `json:"files,omitempty"`
	Agent  string   `json:"agent"` // program id
	Model  string   `json:"model,omitempty"`
	Device string   `json:"device,omitempty"`
	// Pack is the context it starts with, filled by PreviewSplit.
	Pack *ContextPack `json:"pack,omitempty"`
}

// ContextPack is what a line carries over: not the whole history, only
// its goal, the relevant excerpts, the decisions and constraints made, its
// files and what is still open.
type ContextPack struct {
	Goal      string    `json:"goal"`
	Excerpts  []Excerpt `json:"excerpts"`
	Decisions []string  `json:"decisions,omitempty"`
	Files     []string  `json:"files,omitempty"`
	Open      []string  `json:"open,omitempty"`
	Tokens    int       `json:"tokens"` // its size, roughly
}

// Excerpt is a message (or part of one) of the original conversation.
type Excerpt struct {
	Item string `json:"item,omitempty"`
	Role string `json:"role"` // user | agent | note
	Text string `json:"text"`
}

// SplitRequest starts lines. Parent: "lead" makes the original
// conversation the lines' lead (a team: it gets their reports and hands
// out follow-ups); "plain" leaves the lines on their own.
type SplitRequest struct {
	Lines  []SplitLine `json:"lines"`
	Parent string      `json:"parent"`
	From   string      `json:"from,omitempty"` // the item whose checkpoint the code starts from
}

// SplitOut is a line split out of a conversation, folded where it left.
type SplitOut struct {
	Session  string           `json:"session"`
	Name     string           `json:"name"`
	Goal     string           `json:"goal"`
	Anchor   string           `json:"anchor"` // the item after which it folds
	Items    []string         `json:"items,omitempty"`
	Program  string           `json:"program"`
	Icon     string           `json:"icon"`
	Model    string           `json:"model,omitempty"`
	Device   string           `json:"device,omitempty"`
	Status   Status           `json:"status"`
	Progress float64          `json:"progress"` // 0..1
	Result   *SplitResultCard `json:"result,omitempty"`
	Rejoined bool             `json:"rejoined,omitempty"`
	Created  time.Time        `json:"created"`
}

// SplitResultCard is what a finished line sends back: a summary, its
// changes and deliverables.
type SplitResultCard struct {
	Summary      string        `json:"summary"`
	Files        []ChangedFile `json:"files,omitempty"`
	Deliverables []string      `json:"deliverables,omitempty"`
	Done         time.Time     `json:"done"`
}

// SplitHint is an agent's suggestion to split a conversation that grew
// long or branched; it never blocks and can be dismissed.
type SplitHint struct {
	Text   string   `json:"text"`
	Lines  []string `json:"lines,omitempty"` // the lines it sees
	Anchor string   `json:"anchor,omitempty"`
}

// SplitState is a conversation's splits.
type SplitState struct {
	Mode string     `json:"mode,omitempty"` // lead | plain: what this conversation became
	Outs []SplitOut `json:"outs"`
	Hint *SplitHint `json:"hint,omitempty"`
}

// RejoinInput joins lines back.
type RejoinInput struct {
	Lines  []string `json:"lines"` // their sessions
	Code   bool     `json:"code"`
	Digest bool     `json:"digest"`
}
