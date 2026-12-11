package team

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"paddock/internal/agentd"
	"paddock/internal/masking"
	"paddock/internal/store"
)

// Split (docs/archive/CONCEPTS-愿景-2026-11.md §5.1): a conversation is cut into lines of
// work, each handed to the agent that suits it, with only the context it
// needs (a context pack) instead of the whole history; the lines fold
// back into the original conversation as cards and can be rejoined.
//
//	POST /v1/sessions/{id}/split/suggest   SuggestRequest → Suggestion (split_suggest.go)
//	POST /v1/sessions/{id}/split/preview   SplitRequest → Preview {packs}
//	POST /v1/sessions/{id}/split           SplitRequest (packs from preview, edited) → SplitResult
//	GET  /v1/sessions/{id}/splits          the lines split off the session, with live status
//	POST /v1/sessions/{id}/rejoin          RejoinRequest → RejoinResult
//
// Events (on the team stream when there is a team, and on the original
// session's agentd event stream): split_suggested, split,
// split_line_status, split_result, rejoin. In the conversation tree the
// original session gets system messages with "split_out", "split_result"
// and "rejoin" blocks (the folded cards).

// TextRange is part of a message's text: rune offsets [Start, End).
type TextRange struct {
	Message string `json:"message"`
	Start   int    `json:"start"`
	End     int    `json:"end"`
}

// LineSpec is one line to split off, as selected: messages, text ranges,
// todo items, files, plus what a suggestion proposed.
type LineSpec struct {
	Name      string      `json:"name,omitempty"`
	Goal      string      `json:"goal,omitempty"`
	Messages  []string    `json:"messages,omitempty"`
	Ranges    []TextRange `json:"ranges,omitempty"`
	Items     []string    `json:"items,omitempty"`
	Files     []string    `json:"files,omitempty"`
	Decisions []string    `json:"decisions,omitempty"`
	Questions []string    `json:"questions,omitempty"`
	Agent     string      `json:"agent,omitempty"`
	Model     string      `json:"model,omitempty"`
	Device    string      `json:"device,omitempty"`
	Mode      string      `json:"mode,omitempty"`
	// Prompt is the line's first instruction (default: work on the goal).
	Prompt string `json:"prompt,omitempty"`
}

// Excerpt is part of an original message, quoted in a context pack.
type Excerpt struct {
	Message string `json:"message,omitempty"`
	Role    string `json:"role,omitempty"`
	Text    string `json:"text"`
}

// ContextPack is what a new line is given instead of the whole history.
// Preview returns packs; the person edits them; Split takes them back.
type ContextPack struct {
	Name      string    `json:"name"`
	Goal      string    `json:"goal"`
	Excerpts  []Excerpt `json:"excerpts,omitempty"`
	Items     []string  `json:"items,omitempty"`
	Decisions []string  `json:"decisions,omitempty"`
	Files     []string  `json:"files,omitempty"`
	// Diff is the original session's uncommitted-to-checkpoint changes to
	// Files (git diff), when the line starts from the current files.
	Diff      string   `json:"diff,omitempty"`
	Questions []string `json:"questions,omitempty"`
	Agent     string   `json:"agent,omitempty"`
	Model     string   `json:"model,omitempty"`
	Device    string   `json:"device,omitempty"`
	Mode      string   `json:"mode,omitempty"`
	Prompt    string   `json:"prompt,omitempty"`
	// Masked counts the secrets masked in the pack, by kind.
	Masked map[string]int `json:"masked,omitempty"`
}

// SplitRequest splits a session. Give Packs (from preview, possibly
// edited), or Lines (built into packs), or a selection for one line
// (Messages / Ranges / Files, Items one line each).
type SplitRequest struct {
	Lines []LineSpec    `json:"lines,omitempty"`
	Packs []ContextPack `json:"packs,omitempty"`
	// One-line shorthand: the selection.
	Messages []string    `json:"messages,omitempty"`
	Ranges   []TextRange `json:"ranges,omitempty"`
	Files    []string    `json:"files,omitempty"`
	Name     string      `json:"name,omitempty"`
	Goal     string      `json:"goal,omitempty"`
	// Items: one line per todo item (the original form of split).
	Items []string `json:"items,omitempty"`
	// From splits from history: the lines' files start from the
	// checkpoint at that message (default: the files now).
	From string `json:"from,omitempty"`
	// ParentMode: "lead" (default; the session leads a team of the lines)
	// or "plain" (the lines run on their own and report back here).
	ParentMode string `json:"parent_mode,omitempty"`
	// Defaults for lines that name no agent / model.
	Agent string `json:"agent,omitempty"`
	Model string `json:"model,omitempty"`
	// Agents picks an agent per item or line (same order).
	Agents []MemberSpec `json:"agents,omitempty"`
}

// Preview is the packs a split would start, for the person to edit.
type Preview struct {
	Session string        `json:"session"`
	From    string        `json:"from,omitempty"`
	Packs   []ContextPack `json:"packs"`
}

// SplitLine is a line split off a conversation, as recorded.
type SplitLine struct {
	Session    string    `json:"session"`
	Split      string    `json:"split"`
	Parent     string    `json:"parent"`
	Name       string    `json:"name"`
	Goal       string    `json:"goal,omitempty"`
	Agent      string    `json:"agent,omitempty"`
	Model      string    `json:"model,omitempty"`
	Device     string    `json:"device,omitempty"`
	ParentMode string    `json:"parent_mode"`
	From       string    `json:"from,omitempty"` // message the line was split at
	Base       string    `json:"base,omitempty"` // commit its files started from
	Branch     string    `json:"branch,omitempty"`
	Worktree   string    `json:"worktree,omitempty"`
	Card       string    `json:"card,omitempty"` // the split_out message in the parent
	Status     string    `json:"status"`         // working | blocked | done | failed (as reported)
	Summary    string    `json:"summary,omitempty"`
	Result     string    `json:"result,omitempty"` // the split_result message in the parent
	Rejoined   bool      `json:"rejoined,omitempty"`
	Created    time.Time `json:"created"`
	// Live fields (GET .../splits): the session's status, turns, edge.
	Live  string `json:"live,omitempty"`
	Turns int    `json:"turns,omitempty"`
	Edge  string `json:"edge,omitempty"`
}

// SplitResult is what a split started.
type SplitResult struct {
	OpResult
	Split string      `json:"split"`
	Lines []SplitLine `json:"lines"`
	Card  string      `json:"card,omitempty"`
}

const (
	kvLine   = "split/line/"   // + line session → SplitLine
	kvLineOf = "split/parent/" // + parent + "/" + line → ""
)

// splitMu serializes read-modify-write of line records.
var splitMu sync.Mutex

func (svc *splitSvc) line(id string) (SplitLine, bool) {
	v, err := svc.h.db.GetKV(kvLine + id)
	if err != nil {
		return SplitLine{}, false
	}
	var l SplitLine
	return l, json.Unmarshal([]byte(v), &l) == nil
}

func (svc *splitSvc) putLine(l SplitLine) {
	l.Live, l.Turns, l.Edge = "", 0, ""
	b, _ := json.Marshal(l)
	if err := svc.h.db.PutKV(kvLine+l.Session, string(b)); err != nil {
		svc.h.log.Warn("split line", "err", err)
	}
	_ = svc.h.db.PutKV(kvLineOf+l.Parent+"/"+l.Session, "")
}

// updateLine changes a line's record; false when it is not a line or fn
// reports no change (nothing is written then).
func (svc *splitSvc) updateLine(id string, fn func(*SplitLine) bool) (SplitLine, bool) {
	splitMu.Lock()
	defer splitMu.Unlock()
	l, ok := svc.line(id)
	if !ok || !fn(&l) {
		return l, false
	}
	svc.putLine(l)
	return l, true
}

// Lines lists the lines split off a session, oldest first, with their
// live status.
func (svc *splitSvc) Lines(parent string) ([]SplitLine, error) {
	kvs, err := svc.h.db.KVPrefix(kvLineOf + parent + "/")
	if err != nil {
		return nil, err
	}
	out := []SplitLine{}
	for _, kv := range kvs {
		l, ok := svc.line(strings.TrimPrefix(kv[0], kvLineOf+parent+"/"))
		if !ok {
			continue
		}
		if x, err := svc.h.db.Session(l.Session); err == nil {
			l.Live = svc.h.liveStatus(x)
		}
		if meta, err := svc.h.m.Session(l.Session); err == nil {
			l.Turns = meta.Turns
		}
		l.Edge = "split"
		out = append(out, l)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Created.Before(out[j].Created) })
	return out, nil
}

// splitEvent goes to the session's team stream and its own event stream.
func (svc *splitSvc) splitEvent(x store.Session, kind string, data any) {
	svc.h.teamEvent(x.Team, kind, data)
	svc.h.m.Publish(x.ID, kind, data)
}

// ---- split ----

// Split starts one line per pack: a new session (any agent, any machine)
// whose files start from the session's current files or the checkpoint
// at From, given its context pack. The original conversation gets a
// split_out card and, in lead mode, leads a team of the lines.
func (svc *splitSvc) Split(ctx context.Context, id string, r SplitRequest) (SplitResult, error) {
	pv, err := svc.Preview(ctx, id, r)
	if err != nil {
		return SplitResult{}, err
	}
	mode := firstNonEmpty(r.ParentMode, "lead")
	if mode != "lead" && mode != "plain" {
		return SplitResult{}, badRequest(errors.New("parent_mode must be lead or plain"))
	}
	src, meta, err := svc.h.source(id)
	if err != nil {
		return SplitResult{}, err
	}
	if mode == "lead" {
		src = svc.h.ensureTeam(src)
	}
	inRepo := svc.h.inRepo(id, meta)
	// Where the lines' files start, once for all of them.
	from, base := r.From, ""
	if inRepo {
		cpN := 0
		if from != "" {
			msg, _ := svc.msgIn(id, from)
			if msg.Role == "user" {
				cpN = msg.Checkpoint
			} else if next, ok := svc.h.nextUser(id, msg); ok {
				cpN = next.Checkpoint
			}
		}
		if cpN > 0 {
			cp, err := svc.h.checkpoint(id, cpN)
			if err != nil {
				return SplitResult{}, err
			}
			base = cp.Commit
		} else if cp, err := svc.h.snapshot(src, "split"); err == nil {
			base = cp.Commit
		}
	}
	at := firstNonEmpty(from, src.Head)
	out := SplitResult{Split: store.NewID("split")}
	for _, p := range pv.Packs {
		l, err := svc.startLine(ctx, src, meta, p, mode, at, base, inRepo, r)
		if err != nil {
			return out, err
		}
		l.Split = out.Split
		out.Sessions = append(out.Sessions, l.Session)
		out.Lines = append(out.Lines, l)
	}
	// The folded card in the original conversation.
	card := store.Message{Session: id, Role: "system", Created: time.Now().UTC()}
	var names []string
	for _, l := range out.Lines {
		in, _ := json.Marshal(map[string]any{"split": out.Split, "session": l.Session, "name": l.Name, "goal": l.Goal, "agent": l.Agent,
			"model": l.Model, "device": l.Device, "parent_mode": mode, "from": l.From, "status": "working", "edge": "split"})
		card.Content = append(card.Content, store.Block{Type: "split_out", ID: l.Session, Name: l.Name, Text: l.Goal, Status: "working", Input: in})
		names = append(names, fmt.Sprintf("%s (%s): %s", l.Name, firstNonEmpty(l.Agent, "agent"), firstLine(l.Goal, 160)))
	}
	if m, err := svc.h.db.Append(card); err == nil {
		out.Card = m.ID
		for i := range out.Lines {
			out.Lines[i].Card = m.ID
		}
	} else {
		svc.h.log.Warn("split card", "err", err)
	}
	for _, l := range out.Lines {
		svc.putLine(l)
	}
	if mode == "lead" {
		svc.h.addPrefix(id, "[Paddock team] Parts of this work were split off to teammates who report back to you:\n- "+strings.Join(names, "\n- "))
	} else {
		svc.h.addPrefix(id, "[Paddock team] Parts of this conversation were split off into separate lines that run on their own (their results will be posted here):\n- "+strings.Join(names, "\n- "))
	}
	edges := make([]map[string]string, 0, len(out.Lines))
	for _, l := range out.Lines {
		edges = append(edges, map[string]string{"from": id, "to": l.Session, "kind": "split"})
	}
	svc.splitEvent(src, "split", map[string]any{"session": id, "split": out.Split, "sessions": out.Sessions, "lines": out.Lines,
		"parent_mode": mode, "from": from, "card": out.Card, "items": r.Items, "edges": edges})
	return out, nil
}

// startLine starts one line from its pack.
func (svc *splitSvc) startLine(ctx context.Context, src store.Session, meta agentd.Meta, p ContextPack, mode, at, base string, inRepo bool, r SplitRequest) (SplitLine, error) {
	agent := firstNonEmpty(p.Agent, r.Agent, meta.Agent)
	model := p.Model
	if model == "" && agent == meta.Agent {
		model = meta.Model
	}
	here := device(src)
	dev := normDevice(firstNonEmpty(p.Device, here))
	if dev == "auto" {
		picked, err := svc.h.m.PickNode("auto", agent)
		if err != nil {
			return SplitLine{}, err
		}
		dev = normDevice(picked)
	}
	team := src.Team
	name := p.Name
	nameSource := store.NameUser
	if team != "" {
		name = svc.h.uniqueName(team, name)
	}
	role := "worker"
	if mode == "plain" {
		role = "line"
	}
	create := agentd.CreateRequest{Agent: agent, Model: model, Mode: firstNonEmpty(p.Mode, meta.Mode),
		AutoApprove: meta.AutoApprove, Title: name + ": " + firstLine(p.Goal, 60)}
	create.FollowMeta(meta)
	cross := dev != here
	if !cross {
		// The session's machine: a worktree from the split point there.
		create.Dir, create.Worktree, create.Base, create.Node = firstNonEmpty(meta.Repo, meta.Dir), inRepo, base, firstNonEmpty(meta.Node, "local")
	} else {
		// Another machine: the project's checkout there (cloned if it has
		// none); files do not cross machines, so it starts from HEAD.
		path, remoteURL, err := svc.h.repoOf(ctx, src.ID)
		if err != nil {
			return SplitLine{}, err
		}
		dir, err := svc.h.checkoutOn(ctx, here, path, remoteURL, dev)
		if err != nil {
			return SplitLine{}, err
		}
		create.Dir, create.Worktree, create.Node = dir, true, dev
	}
	lead := ""
	if mode == "lead" {
		lead = fmt.Sprintf(" Use the `paddock` tools to coordinate with %q (the lead, who split the work).", src.Name)
	}
	prompt := p.Prompt
	if prompt == "" {
		prompt = "Work on your line's goal: " + p.Goal + "\n\nStay within your line; if something belongs to another part of the work, say so instead of doing it."
	}
	prompt += "\n\n" + strings.TrimSpace(lead+" When your line is finished, call the `paddock` tool report(status=\"done\", summary) with what you did, what changed and what is left; it is posted back to the original conversation.")
	req := spawnReq{
		create: create,
		row: store.Session{Team: team, Parent: src.ID, Role: role, Name: name, Origin: "split", ForkedFrom: at, NameSource: nameSource,
			DelegatedBy: store.ToHuman, TaskText: p.Goal},
		prefix: p.render(src, cross),
		prompt: prompt,
	}
	row, nm, err := svc.h.spawn(ctx, req)
	if err != nil && cross && strings.Contains(err.Error(), "not in a git repository") {
		req.create.Worktree = false
		row, nm, err = svc.h.spawn(ctx, req)
	}
	if err != nil {
		return SplitLine{}, err
	}
	l := SplitLine{Session: row.ID, Parent: src.ID, Name: firstNonEmpty(row.Name, name), Goal: p.Goal, Agent: agent, Model: firstNonEmpty(row.Model, model),
		Device: dev, ParentMode: mode, From: at, Branch: nm.Branch, Worktree: nm.Worktree, Status: "working", Created: time.Now().UTC()}
	if !cross {
		l.Base = base
	}
	return l, nil
}

// ---- lifecycle ----

// lineLive tells the original conversation a line's session changed
// status (nothing is stored: the live status is the session's).
func (svc *splitSvc) lineLive(id, status string) {
	l, ok := svc.line(id)
	if !ok {
		return
	}
	svc.lineEvent(l, status)
}

func (svc *splitSvc) lineEvent(l SplitLine, live string) {
	parent, err := svc.h.db.Session(l.Parent)
	if err != nil {
		return
	}
	turns := 0
	if meta, err := svc.h.m.Session(l.Session); err == nil {
		turns = meta.Turns
		if live == "" {
			live = meta.Status
		}
	}
	data := map[string]any{"session": l.Session, "parent": l.Parent, "split": l.Split, "name": l.Name, "agent": l.Agent,
		"live": live, "status": l.Status, "summary": l.Summary, "turns": turns, "card": l.Card}
	svc.splitEvent(parent, "split_line_status", data)
	if x, err := svc.h.db.Session(l.Session); err == nil && x.Team != "" && x.Team != parent.Team {
		svc.h.teamEvent(x.Team, "split_line_status", data)
	}
}

// lineReported records a line's report; a finished line posts its result
// back into the original conversation (once).
func (svc *splitSvc) lineReported(me store.Session, status, summary string) {
	l, changed := svc.updateLine(me.ID, func(l *SplitLine) bool {
		if l.Status == status && l.Summary == summary {
			return false
		}
		l.Status, l.Summary = status, summary
		return true
	})
	if !changed {
		return
	}
	svc.lineEvent(l, "")
	if (status == "done" || status == "failed") && l.Result == "" {
		svc.h.bg.Add(1)
		go func() {
			defer svc.h.bg.Done()
			svc.postResult(me.ID)
		}()
	}
}

// FileChange is one file a line changed.
type FileChange struct {
	Path    string `json:"path"`
	Added   int    `json:"added"`
	Removed int    `json:"removed"`
}

// diffStat counts a git diff's changed lines per file.
func diffStat(d string) []FileChange {
	var out []FileChange
	for path, chunk := range splitDiff(d) {
		fc := FileChange{Path: path}
		for _, line := range strings.Split(chunk, "\n") {
			switch {
			case strings.HasPrefix(line, "+++"), strings.HasPrefix(line, "---"):
			case strings.HasPrefix(line, "+"):
				fc.Added++
			case strings.HasPrefix(line, "-"):
				fc.Removed++
			}
		}
		out = append(out, fc)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out
}

// lineChanges is what a line changed since it started.
func (svc *splitSvc) lineChanges(id string) []FileChange {
	cps, err := svc.h.m.Checkpoints(id)
	if err != nil || len(cps) == 0 {
		return nil
	}
	d, err := svc.h.m.Diff(id, cps[0].N)
	if err != nil {
		return nil
	}
	return diffStat(d)
}

// postResult posts a finished line's result card (summary, changes,
// deliverables) into the original conversation.
func (svc *splitSvc) postResult(id string) {
	splitMu.Lock()
	l, ok := svc.line(id)
	if !ok || l.Result != "" {
		splitMu.Unlock()
		return
	}
	l.Result = "pending"
	svc.putLine(l)
	splitMu.Unlock()
	svc.h.Flush()
	x, _ := svc.h.db.Session(id)
	changes := svc.lineChanges(id)
	var paths []string
	for _, c := range changes {
		paths = append(paths, c.Path)
	}
	type deliv struct {
		ID    string `json:"id"`
		Title string `json:"title,omitempty"`
		Kind  string `json:"kind,omitempty"`
		Path  string `json:"path,omitempty"`
		URL   string `json:"url,omitempty"`
	}
	var ds []deliv
	if list, err := svc.h.db.Deliverables("", id); err == nil {
		for _, d := range withoutWorkingFiles(list) {
			ds = append(ds, deliv{ID: d.ID, Title: d.Title, Kind: d.Kind, Path: d.Path, URL: d.URL})
		}
	}
	in, _ := json.Marshal(map[string]any{"split": l.Split, "session": id, "name": l.Name, "agent": l.Agent, "model": firstNonEmpty(x.Model, l.Model),
		"status": l.Status, "summary": l.Summary, "branch": firstNonEmpty(x.Branch, l.Branch), "worktree": firstNonEmpty(x.Worktree, l.Worktree),
		"changes": changes, "deliverables": ds})
	msg, err := svc.h.db.Append(store.Message{Session: l.Parent, Role: "system", Created: time.Now().UTC(),
		Content: []store.Block{{Type: "split_result", ID: id, Name: l.Name, Text: l.Summary, Status: l.Status, Paths: paths, Input: in}}})
	if err != nil {
		svc.h.log.Warn("split result", "err", err)
		svc.updateLine(id, func(l *SplitLine) bool { l.Result = ""; return true })
		return
	}
	l, _ = svc.updateLine(id, func(l *SplitLine) bool { l.Result = msg.ID; return true })
	parent, err := svc.h.db.Session(l.Parent)
	if err != nil {
		return
	}
	if l.ParentMode == "plain" {
		// A lead hears it on the bus; a plain conversation with its next turn.
		note := fmt.Sprintf("[Paddock team] The line %q (%s) finished (%s): %s", l.Name, l.Agent, l.Status, l.Summary)
		if len(paths) > 0 {
			note += "\nChanged: " + strings.Join(paths, ", ")
		}
		if l.Branch != "" {
			note += "\n(branch " + l.Branch + ")"
		}
		svc.h.addPrefix(l.Parent, note)
	}
	svc.splitEvent(parent, "split_result", map[string]any{"session": id, "parent": l.Parent, "split": l.Split, "name": l.Name, "agent": l.Agent,
		"status": l.Status, "summary": l.Summary, "changes": changes, "deliverables": ds, "message": msg.ID, "card": l.Card})
}

// ---- rejoin ----

// RejoinRequest brings lines back into the original conversation.
type RejoinRequest struct {
	// Lines to rejoin (default every line not rejoined yet).
	Lines []string `json:"lines,omitempty"`
	// Code: "merge" (through Merge) or "none". Default merge when the
	// lines work in a git repository.
	Code string `json:"code,omitempty"`
	// Conversation: "summary" (default; a merged digest is appended to the
	// original conversation) or "none".
	Conversation string `json:"conversation,omitempty"`
	// Merger, when no session of the original conversation can merge.
	Agent string `json:"agent,omitempty"`
	Model string `json:"model,omitempty"`
	Note  string `json:"note,omitempty"`
}

// RejoinResult is what a rejoin did.
type RejoinResult struct {
	Lines   []string  `json:"lines"`
	Merge   *OpResult `json:"merge,omitempty"`
	Digest  string    `json:"digest,omitempty"`
	Source  string    `json:"source,omitempty"` // model | heuristic
	Message string    `json:"message,omitempty"`
}

// Rejoin merges lines' code (Merge) and conversation (a digest a cheap
// model writes) back into the original conversation; any subset of the
// lines can be rejoined.
func (svc *splitSvc) Rejoin(ctx context.Context, id string, r RejoinRequest) (RejoinResult, error) {
	src, meta, err := svc.h.source(id)
	if err != nil {
		return RejoinResult{}, err
	}
	all, err := svc.Lines(id)
	if err != nil {
		return RejoinResult{}, err
	}
	byID := map[string]SplitLine{}
	for _, l := range all {
		byID[l.Session] = l
	}
	var lines []SplitLine
	if len(r.Lines) == 0 {
		for _, l := range all {
			if !l.Rejoined {
				lines = append(lines, l)
			}
		}
	} else {
		for _, s := range r.Lines {
			l, ok := byID[s]
			if !ok {
				return RejoinResult{}, badRequest(fmt.Errorf("%s is not a line split off %s", s, id))
			}
			lines = append(lines, l)
		}
	}
	if len(lines) == 0 {
		return RejoinResult{}, badRequest(errors.New("no lines to rejoin"))
	}
	conv := firstNonEmpty(r.Conversation, "summary")
	if conv != "summary" && conv != "none" {
		return RejoinResult{}, badRequest(errors.New("conversation must be summary or none"))
	}
	ids := make([]string, len(lines))
	for i, l := range lines {
		ids[i] = l.Session
	}
	code := r.Code
	if code == "" {
		code = "none"
		if lm, err := svc.h.m.Session(ids[0]); err == nil && svc.h.inRepo(ids[0], lm) {
			code = "merge"
		}
	}
	if code != "merge" && code != "none" {
		return RejoinResult{}, badRequest(errors.New("code must be merge or none"))
	}
	out := RejoinResult{Lines: ids}
	if code == "merge" {
		into := ""
		// The original conversation merges when it can: in a repository,
		// on the lines' machine, and not busy.
		if lm, err := svc.h.m.Session(ids[0]); err == nil && lm.Node == meta.Node && meta.Status == agentd.StatusIdle && svc.h.inRepo(id, meta) {
			into = id
		}
		res, err := svc.h.Merge(ctx, MergeRequest{Sessions: ids, Into: into, Agent: r.Agent, Model: r.Model, Note: r.Note})
		if err != nil {
			return out, err
		}
		out.Merge = &res
	}
	if conv == "summary" {
		out.Digest, out.Source = svc.digest(ctx, src, lines)
		in, _ := json.Marshal(map[string]any{"lines": ids, "code": code, "merge": out.Merge, "source": out.Source})
		msg, err := svc.h.db.Append(store.Message{Session: id, Role: "system", Created: time.Now().UTC(),
			Content: []store.Block{{Type: "rejoin", Text: out.Digest, Input: in}}})
		if err != nil {
			return out, err
		}
		out.Message = msg.ID
		svc.h.addPrefix(id, "[Paddock handoff] These lines were brought back into this conversation. Merged digest:\n\n"+out.Digest)
	}
	for _, s := range ids {
		svc.updateLine(s, func(l *SplitLine) bool { l.Rejoined = true; return true })
	}
	svc.splitEvent(src, "rejoin", map[string]any{"session": id, "lines": ids, "code": code, "conversation": conv, "merge": out.Merge,
		"message": out.Message, "source": out.Source})
	return out, nil
}

// digest is a merged account of the lines: a cheap model's, else their
// reports one after another.
func (svc *splitSvc) digest(ctx context.Context, src store.Session, lines []SplitLine) (string, string) {
	var in strings.Builder
	var plain strings.Builder
	for _, l := range lines {
		x, _ := svc.h.db.Session(l.Session)
		summary := firstNonEmpty(l.Summary, x.ReportSummary)
		changes := svc.lineChanges(l.Session)
		fmt.Fprintf(&in, "## Line %q (%s)\nGoal: %s\nStatus: %s\nReport: %s\n", l.Name, describe(x), l.Goal, firstNonEmpty(l.Status, x.ReportStatus), summary)
		fmt.Fprintf(&plain, "- **%s** (%s, %s): %s", l.Name, firstNonEmpty(l.Agent, x.Agent), firstNonEmpty(l.Status, "working"), firstNonEmpty(summary, l.Goal))
		if len(changes) > 0 {
			var ps []string
			for _, c := range changes {
				ps = append(ps, fmt.Sprintf("%s (+%d -%d)", c.Path, c.Added, c.Removed))
			}
			fmt.Fprintf(&in, "Changed files: %s\n", strings.Join(ps, ", "))
			fmt.Fprintf(&plain, " — changed %s", strings.Join(ps, ", "))
		}
		plain.WriteString("\n")
		if hist, err := svc.h.db.History(l.Session); err == nil && len(hist) > 0 {
			in.WriteString("Conversation (latest turns):\n" + Transcript(hist, 12000) + "\n")
		}
		in.WriteString("\n")
	}
	masked, _, _ := masking.New(nil, masking.Options{}).MaskJSON(mustJSON(in.String()))
	var text string
	_ = json.Unmarshal(masked, &text)
	cctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	sys := "You merge the results of several parallel lines of work (split off one conversation with AI coding agents) back into that conversation. " +
		"Write a concise merged digest: what each line achieved, the combined state of the work, conflicts or overlaps between lines, decisions made, and what is left. " +
		"Use short headed sections and bullets. Do not invent anything that is not in the input. Write in the language the lines' goals are written in."
	if d, err := svc.h.complete(cctx, svc.h.model("cheap"), sys, text, nil); err == nil && strings.TrimSpace(d) != "" {
		return strings.TrimSpace(d), "model"
	} else if err != nil {
		svc.h.log.Info("rejoin digest: falling back", "err", err)
	}
	return "Rejoined lines:\n" + strings.TrimRight(plain.String(), "\n"), "heuristic"
}

func mustJSON(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}

// splitRoutes adds the split endpoints (see the top of this file).
func (svc *splitSvc) routes(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/sessions/{id}/split/suggest", func(w http.ResponseWriter, r *http.Request) {
		var req SuggestRequest
		if !decode(w, r, &req) {
			return
		}
		v, err := svc.SuggestSplit(context.WithoutCancel(r.Context()), r.PathValue("id"), req)
		reply(w, v, err)
	})
	mux.HandleFunc("POST /v1/sessions/{id}/split/preview", func(w http.ResponseWriter, r *http.Request) {
		var req SplitRequest
		if !decode(w, r, &req) {
			return
		}
		v, err := svc.Preview(context.WithoutCancel(r.Context()), r.PathValue("id"), req)
		reply(w, v, err)
	})
	mux.HandleFunc("POST /v1/sessions/{id}/split", func(w http.ResponseWriter, r *http.Request) {
		var req SplitRequest
		if !decode(w, r, &req) {
			return
		}
		v, err := svc.Split(context.WithoutCancel(r.Context()), r.PathValue("id"), req)
		reply(w, v, err)
	})
	mux.HandleFunc("GET /v1/sessions/{id}/splits", func(w http.ResponseWriter, r *http.Request) {
		v, err := svc.Lines(r.PathValue("id"))
		reply(w, v, err)
	})
	mux.HandleFunc("POST /v1/sessions/{id}/rejoin", func(w http.ResponseWriter, r *http.Request) {
		var req RejoinRequest
		if !decode(w, r, &req) {
			return
		}
		v, err := svc.Rejoin(context.WithoutCancel(r.Context()), r.PathValue("id"), req)
		reply(w, v, err)
	})
}

// splitSvc manages workstreams split from a conversation.
type splitSvc struct {
	h *Hub
}

func newSplitSvc(h *Hub) *splitSvc {
	return &splitSvc{h: h}
}

// SuggestSplit proposes how to split a conversation.
func (h *Hub) SuggestSplit(ctx context.Context, id string, r SuggestRequest) (Suggestion, error) {
	return h.splits.SuggestSplit(ctx, id, r)
}

// Preview builds the context packs a split would start.
func (h *Hub) Preview(ctx context.Context, id string, r SplitRequest) (Preview, error) {
	return h.splits.Preview(ctx, id, r)
}

// Lines lists the lines split off a session, oldest first, with their
// live status.
func (h *Hub) Lines(parent string) ([]SplitLine, error) {
	return h.splits.Lines(parent)
}

// Split starts one line per pack: a new session (any agent, any machine)
// whose files start from the session's current files or the checkpoint
// at From, given its context pack. The original conversation gets a
// split_out card and, in lead mode, leads a team of the lines.
func (h *Hub) Split(ctx context.Context, id string, r SplitRequest) (SplitResult, error) {
	return h.splits.Split(ctx, id, r)
}

// Rejoin merges lines' code (Merge) and conversation (a digest a cheap
// model writes) back into the original conversation; any subset of the
// lines can be rejoined.
func (h *Hub) Rejoin(ctx context.Context, id string, r RejoinRequest) (RejoinResult, error) {
	return h.splits.Rejoin(ctx, id, r)
}
