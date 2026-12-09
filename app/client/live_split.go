package client

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"sync"
	"time"
)

// Split on agentd (internal/team/split.go, docs/archive/CONCEPTS-愿景-2026-11.md §5.1):
//
//	POST /v1/sessions/{id}/split/suggest   proposals (a cheap model, or a heuristic)
//	POST /v1/sessions/{id}/split/preview   the context packs, to review and edit
//	POST /v1/sessions/{id}/split           start the lines
//	GET  /v1/sessions/{id}/splits          the lines split out of a conversation
//	POST /v1/sessions/{id}/rejoin          merge code and/or a digest back
var _ Splitter = (*Live)(nil)

// The wire shapes, as agentd has them.
type adProposal struct {
	Name      string   `json:"name"`
	Goal      string   `json:"goal"`
	Messages  []string `json:"messages"`
	Files     []string `json:"files"`
	Decisions []string `json:"decisions"`
	Questions []string `json:"questions"`
	Agent     string   `json:"agent,omitempty"`
	Model     string   `json:"model,omitempty"`
	Device    string   `json:"device,omitempty"`
	Why       string   `json:"why,omitempty"`
}

type adExcerpt struct {
	Message string `json:"message,omitempty"`
	Role    string `json:"role,omitempty"`
	Text    string `json:"text"`
}

type adPack struct {
	Name      string         `json:"name"`
	Goal      string         `json:"goal"`
	Excerpts  []adExcerpt    `json:"excerpts,omitempty"`
	Items     []string       `json:"items,omitempty"`
	Decisions []string       `json:"decisions,omitempty"`
	Files     []string       `json:"files,omitempty"`
	Diff      string         `json:"diff,omitempty"`
	Questions []string       `json:"questions,omitempty"`
	Agent     string         `json:"agent,omitempty"`
	Model     string         `json:"model,omitempty"`
	Device    string         `json:"device,omitempty"`
	Mode      string         `json:"mode,omitempty"`
	Prompt    string         `json:"prompt,omitempty"`
	Masked    map[string]int `json:"masked,omitempty"`
}

type adLineSpec struct {
	Name      string   `json:"name,omitempty"`
	Goal      string   `json:"goal,omitempty"`
	Messages  []string `json:"messages,omitempty"`
	Files     []string `json:"files,omitempty"`
	Decisions []string `json:"decisions,omitempty"`
	Questions []string `json:"questions,omitempty"`
	Agent     string   `json:"agent,omitempty"`
	Model     string   `json:"model,omitempty"`
	Device    string   `json:"device,omitempty"`
}

type adSplitLine struct {
	Session    string    `json:"session"`
	Name       string    `json:"name"`
	Goal       string    `json:"goal,omitempty"`
	Agent      string    `json:"agent,omitempty"`
	Model      string    `json:"model,omitempty"`
	Device     string    `json:"device,omitempty"`
	ParentMode string    `json:"parent_mode"`
	From       string    `json:"from,omitempty"`
	Card       string    `json:"card,omitempty"`
	Status     string    `json:"status"`
	Summary    string    `json:"summary,omitempty"`
	Result     string    `json:"result,omitempty"`
	Rejoined   bool      `json:"rejoined,omitempty"`
	Created    time.Time `json:"created"`
	Live       string    `json:"live,omitempty"`
	Turns      int       `json:"turns,omitempty"`
}

// livePacks keeps the packs of the last preview per conversation: the
// page edits goal, excerpts, decisions, files and open questions; the rest
// agentd made (the diff, the masking, the prompt) goes back as it was.
var livePacks sync.Map // session → []adPack

func splitPath(id, rest string) string { return "/v1/sessions/" + url.PathEscape(id) + "/" + rest }

func (l *Live) SuggestSplit(ctx context.Context, id string, sel SplitSelection) ([]SplitLine, error) {
	var out struct {
		Proposals []adProposal `json:"proposals"`
	}
	body := map[string]any{"messages": sel.Items, "lang": Language}
	if err := l.agentd.do(ctx, http.MethodPost, splitPath(id, "split/suggest"), body, &out); err != nil {
		return nil, err
	}
	lines := make([]SplitLine, 0, len(out.Proposals))
	for i, p := range out.Proposals {
		lines = append(lines, SplitLine{ID: fmt.Sprintf("l%d", i+1), Name: p.Name, Goal: p.Goal, Why: p.Why, Items: p.Messages, Files: p.Files,
			Agent: p.Agent, Model: p.Model, Device: p.Device})
	}
	return lines, nil
}

func (l *Live) PreviewSplit(ctx context.Context, id string, lines []SplitLine) ([]SplitLine, error) {
	specs := make([]adLineSpec, len(lines))
	for i, ln := range lines {
		specs[i] = adLineSpec{Name: ln.Name, Goal: ln.Goal, Messages: ln.Items, Files: ln.Files, Agent: ln.Agent, Model: ln.Model, Device: ln.Device}
	}
	var out struct {
		Packs []adPack `json:"packs"`
	}
	if err := l.agentd.do(ctx, http.MethodPost, splitPath(id, "split/preview"), map[string]any{"lines": specs}, &out); err != nil {
		return nil, err
	}
	livePacks.Store(id, out.Packs)
	res := append([]SplitLine(nil), lines...)
	for i := range res {
		if i >= len(out.Packs) {
			break
		}
		res[i].Pack = packFromAgentd(out.Packs[i])
	}
	return res, nil
}

func packFromAgentd(p adPack) *ContextPack {
	c := &ContextPack{Goal: p.Goal, Decisions: p.Decisions, Files: p.Files, Open: p.Questions, Excerpts: []Excerpt{}}
	n := len(p.Goal) + len(p.Diff)
	for _, e := range p.Excerpts {
		role := e.Role
		if role == "assistant" {
			role = "agent"
		}
		c.Excerpts = append(c.Excerpts, Excerpt{Item: e.Message, Role: nonEmpty(role, "note"), Text: e.Text})
		n += len(e.Text)
	}
	for _, s := range append(append([]string{}, p.Decisions...), p.Questions...) {
		n += len(s)
	}
	c.Tokens = n / 4 // roughly
	return c
}

func (l *Live) SplitLines(ctx context.Context, id string, req SplitRequest) ([]string, error) {
	var prev []adPack
	if v, ok := livePacks.Load(id); ok {
		prev = v.([]adPack)
	}
	packs := make([]adPack, len(req.Lines))
	for i, ln := range req.Lines {
		var p adPack
		if i < len(prev) {
			p = prev[i]
		}
		p.Name, p.Goal, p.Agent, p.Model, p.Device = ln.Name, nonEmpty(ln.Goal, p.Goal), ln.Agent, ln.Model, ln.Device
		if ln.Files != nil {
			p.Files = ln.Files
		}
		if c := ln.Pack; c != nil {
			p.Goal = nonEmpty(c.Goal, p.Goal)
			p.Decisions, p.Questions = c.Decisions, c.Open
			if c.Files != nil {
				p.Files = c.Files
			}
			p.Excerpts = p.Excerpts[:0:0]
			for _, e := range c.Excerpts {
				role := e.Role
				if role == "agent" {
					role = "assistant"
				}
				p.Excerpts = append(p.Excerpts, adExcerpt{Message: e.Item, Role: role, Text: e.Text})
			}
		}
		packs[i] = p
	}
	var out struct {
		Lines []adSplitLine `json:"lines"`
	}
	body := map[string]any{"packs": packs, "from": req.From, "parent_mode": nonEmpty(req.Parent, "lead")}
	if err := l.agentd.do(ctx, http.MethodPost, splitPath(id, "split"), body, &out); err != nil {
		return nil, err
	}
	livePacks.Delete(id)
	l.notify(Change{Kind: "workspace"})
	ids := make([]string, len(out.Lines))
	for i, ln := range out.Lines {
		ids[i] = ln.Session
	}
	return ids, nil
}

func (l *Live) SplitState(ctx context.Context, id string) (*SplitState, error) {
	var lines []adSplitLine
	if err := l.agentd.do(ctx, http.MethodGet, splitPath(id, "splits"), nil, &lines); err != nil {
		return nil, err
	}
	st := &SplitState{Outs: []SplitOut{}}
	for _, ln := range lines {
		if st.Mode == "" {
			st.Mode = ln.ParentMode
		}
		o := SplitOut{Session: ln.Session, Name: ln.Name, Goal: ln.Goal, Anchor: nonEmpty(ln.Card, ln.From), Program: ln.Agent,
			Icon: IconFor(ln.Agent, ln.Model), Model: ln.Model, Device: ln.Device, Status: splitStatus(ln), Rejoined: ln.Rejoined, Created: ln.Created}
		switch o.Status {
		case StatusDone:
			o.Progress = 1
		default:
			// No progress of its own: turns stand in, never full.
			o.Progress = min(0.9, 0.1+float64(ln.Turns)/12)
		}
		if ln.Summary != "" && (ln.Status == "done" || ln.Result != "") {
			o.Result = &SplitResultCard{Summary: ln.Summary, Done: ln.Created}
		}
		st.Outs = append(st.Outs, o)
	}
	return st, nil
}

// splitStatus is a line's status: what it reported, else its session's.
func splitStatus(ln adSplitLine) Status {
	switch ln.Status {
	case "done":
		return StatusDone
	case "failed":
		return StatusError
	case "blocked":
		return StatusWaiting
	}
	if ln.Live != "" {
		return Status(ln.Live)
	}
	return StatusRunning
}

// DismissSplitHint: agentd keeps no split hints yet; nothing to hide.
func (l *Live) DismissSplitHint(ctx context.Context, id string) error { return nil }

func (l *Live) Rejoin(ctx context.Context, id string, in RejoinInput) (string, error) {
	code, conv := "none", "none"
	if in.Code {
		code = "merge"
	}
	if in.Digest {
		conv = "summary"
	}
	var out struct {
		Merge *OpResult `json:"merge,omitempty"`
	}
	if err := l.agentd.do(ctx, http.MethodPost, splitPath(id, "rejoin"), map[string]any{"lines": in.Lines, "code": code, "conversation": conv}, &out); err != nil {
		return "", err
	}
	l.notify(Change{Kind: "workspace"})
	if out.Merge != nil {
		return out.Merge.Session, nil
	}
	return "", nil
}
