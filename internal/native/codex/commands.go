package codex

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"paddock/internal/acp"
)

// Codex's own commands, as slash commands of the prompt, named and parsed
// as the Codex ACP adapter names them (so Paddock sends the same text to
// either):
//
//	/compact                 thread/compact/start
//	/review [instructions]   review/start: the uncommitted changes, or what the instructions say
//	/review-branch <branch>  review/start: the changes against a base branch
//	/review-commit <sha>     review/start: one commit
//	/goal <objective>        thread/goal/set: a goal Codex pursues over turns
//	/goal pause|resume|clear
//	/goal                    says the goal
//	/<skill> [text]          a skill of skills/list, as a skill input
//
// A review runs inline, as a turn of the session: its items come as any
// turn's, with enteredReviewMode and exitedReviewMode around them, the
// last with what it found, which the session tells as a review_update. A
// goal set (or resumed) starts a turn of Codex's own, which the prompt
// waits for; Codex goes on with more turns while the goal is active, and
// its changes come as thread/goal/updated and cleared, which the session
// tells as goal_update.

// goalGrace is how long a /goal prompt waits for the turn Codex starts.
var goalGrace = 5 * time.Second

// skill is a skill of skills/list.
type skill struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Short       string `json:"shortDescription"`
	Path        string `json:"path"`
	Enabled     bool   `json:"enabled"`
}

// listSkills reads the skills Codex has for cwd; none when it cannot.
func listSkills(ctx context.Context, p *appServer, cwd string) []skill {
	var res struct {
		Data []struct {
			Skills []skill `json:"skills"`
		} `json:"data"`
	}
	if err := p.call(ctx, "skills/list", map[string]any{"cwds": []string{cwd}}, &res); err != nil {
		return nil
	}
	var out []skill
	for _, d := range res.Data {
		for _, sk := range d.Skills {
			if sk.Enabled && sk.Name != "" {
				out = append(out, sk)
			}
		}
	}
	return out
}

// builtins are the commands the driver handles itself, before the skills.
var builtins = []acp.AvailableCommand{
	{Name: "compact", Description: "Summarize the conversation so far to free up context"},
	{Name: "review", Description: "Review the uncommitted changes, or review with your instructions"},
	{Name: "review-branch", Description: "Review the changes against a base branch"},
	{Name: "review-commit", Description: "Review a commit"},
	{Name: "goal", Description: "Set a goal for Codex to keep pursuing (pause, resume, clear)"},
}

// commandList is the session's slash commands: the built-in ones, then
// its skills (one of a built-in's name gives way).
func (s *session) commandList() []acp.AvailableCommand {
	out := append([]acp.AvailableCommand(nil), builtins...)
	seen := map[string]bool{}
	for _, c := range builtins {
		seen[c.Name] = true
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, sk := range s.skills {
		if seen[sk.Name] {
			continue
		}
		seen[sk.Name] = true
		d := sk.Short
		if d == "" {
			d = sk.Description
		}
		out = append(out, acp.AvailableCommand{Name: sk.Name, Description: d})
	}
	return out
}

// slash is a prompt that is a slash command: its name and the rest.
func slash(blocks []acp.ContentBlock) (name, rest string, ok bool) {
	if len(blocks) != 1 || blocks[0].Type != acp.BlockText {
		return "", "", false
	}
	t := strings.TrimSpace(blocks[0].Text)
	if !strings.HasPrefix(t, "/") {
		return "", "", false
	}
	name, rest, _ = strings.Cut(t[1:], " ")
	if i := strings.IndexAny(name, "\n\t"); i >= 0 {
		name, rest = name[:i], t[1+i:]
	}
	return name, strings.TrimSpace(rest), name != ""
}

// turnCommand is how a prompt runs when it is one of Codex's commands:
// the request that starts it and its params; goal says the turn is one
// Codex starts itself after the request, if it does. ok is false for a
// prompt that is no command (or a skill: see skillInput).
type turnCommand struct {
	method string
	params map[string]any
	goal   bool
}

func (s *session) turnCommand(name, rest string) (turnCommand, error, bool) {
	switch name {
	case "compact":
		return turnCommand{method: "thread/compact/start", params: map[string]any{"threadId": s.id}}, nil, true
	case "review", "review-branch", "review-commit":
		target, err := reviewTarget(name, rest)
		if err != nil {
			return turnCommand{}, err, true
		}
		return turnCommand{method: "review/start", params: map[string]any{"threadId": s.id, "target": target, "delivery": "inline"}}, nil, true
	case "goal":
		switch strings.ToLower(rest) {
		case "", "pause", "clear":
			return turnCommand{}, nil, false // no turn: see goalNow
		case "resume":
			return turnCommand{method: "thread/goal/set", params: map[string]any{"threadId": s.id, "status": "active", "origin": "user"}, goal: true}, nil, true
		}
		return turnCommand{method: "thread/goal/set", params: map[string]any{"threadId": s.id, "objective": rest, "status": "active", "origin": "user"}, goal: true}, nil, true
	}
	return turnCommand{}, nil, false
}

// reviewTarget is review/start's target for a review command.
func reviewTarget(name, rest string) (map[string]any, error) {
	switch name {
	case "review-branch":
		if rest == "" {
			return nil, &acp.RPCError{Code: acp.CodeInvalidParams, Message: "/review-branch needs a branch name"}
		}
		return map[string]any{"type": "baseBranch", "branch": rest}, nil
	case "review-commit":
		sha, title, _ := strings.Cut(rest, " ")
		if sha == "" {
			return nil, &acp.RPCError{Code: acp.CodeInvalidParams, Message: "/review-commit needs a commit"}
		}
		t := map[string]any{"type": "commit", "sha": sha, "title": nil}
		if title = strings.TrimSpace(title); title != "" {
			t["title"] = title
		}
		return t, nil
	}
	if rest == "" {
		return map[string]any{"type": "uncommittedChanges"}, nil
	}
	return map[string]any{"type": "custom", "instructions": rest}, nil
}

// goalNow does what a /goal prompt that starts no turn asks: pause or
// clear the goal, or say what it is.
func (s *session) goalNow(ctx context.Context, rest string) error {
	switch strings.ToLower(rest) {
	case "pause":
		return s.server().call(ctx, "thread/goal/set", map[string]any{"threadId": s.id, "status": "paused", "origin": "user"}, nil)
	case "clear":
		return s.server().call(ctx, "thread/goal/clear", map[string]any{"threadId": s.id, "origin": "user"}, nil)
	}
	var res struct {
		Goal *acp.Goal `json:"goal"`
	}
	if err := s.server().call(ctx, "thread/goal/get", map[string]any{"threadId": s.id}, &res); err != nil {
		return err
	}
	if res.Goal == nil {
		s.text(acp.UpdateAgentMessage, "No goal is set. Set one with /goal <objective>.")
		return nil
	}
	s.text(acp.UpdateAgentMessage, fmt.Sprintf("Goal (%s): %s", res.Goal.Status, res.Goal.Objective))
	return nil
}

// controlGoal is _session/goal: set, pause, resume or clear the goal now,
// whatever the session is doing (a turn Codex starts for it is its own).
func (s *session) controlGoal(ctx context.Context, action, objective string) error {
	params := map[string]any{"threadId": s.id, "origin": "user"}
	switch action {
	case "set":
		if strings.TrimSpace(objective) == "" {
			return &acp.RPCError{Code: acp.CodeInvalidParams, Message: "a goal needs an objective"}
		}
		params["objective"], params["status"] = strings.TrimSpace(objective), "active"
	case "pause":
		params["status"] = "paused"
	case "resume":
		params["status"] = "active"
	case "clear":
		return s.server().call(ctx, "thread/goal/clear", params, nil)
	default:
		return &acp.RPCError{Code: acp.CodeInvalidParams, Message: fmt.Sprintf("unknown goal action %q (set, pause, resume, clear)", action)}
	}
	return s.server().call(ctx, "thread/goal/set", params, nil)
}

// goalChanged tells the goal as Codex now has it (raw nil: cleared).
func (s *session) goalChanged(raw json.RawMessage) {
	var g *acp.Goal
	if len(raw) > 0 && string(raw) != "null" {
		g = &acp.Goal{}
		if json.Unmarshal(raw, g) != nil {
			return
		}
	}
	s.mu.Lock()
	s.goal = g
	s.mu.Unlock()
	s.update(map[string]any{"sessionUpdate": acp.UpdateGoal, "goal": g})
}

// skillInput is turn/start's input for a prompt that names one of the
// session's skills: the skill, then the text as Codex's own composer
// writes it ($name and what follows).
func (s *session) skillInput(name, rest string) []map[string]any {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, sk := range s.skills {
		if sk.Name == name {
			text := strings.TrimSpace("$" + name + " " + rest)
			return []map[string]any{{"type": "skill", "name": sk.Name, "path": sk.Path}, {"type": "text", "text": text}}
		}
	}
	return nil
}

// reviewEcho reports whether an agent message is the review the card
// shows, which Codex sends again as a message after exitedReviewMode.
func (s *session) reviewEcho(text string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.reviewText == "" || strings.TrimSpace(text) != s.reviewText {
		return false
	}
	s.reviewText = ""
	return true
}

// reviewItem tells a review's start (enteredReviewMode, whose text says
// what is reviewed) or its end (exitedReviewMode, with what it found).
func (s *session) reviewItem(it threadItem, done bool) {
	s.mu.Lock()
	if !done {
		s.review = it.ID
	}
	id, target := s.review, s.reviewTarget
	if !done {
		target = strings.TrimSpace(it.Review)
		s.reviewTarget = target
	}
	s.mu.Unlock()
	if id == "" {
		id = it.ID
	}
	r := acp.Review{ID: id, Status: "started", Target: target}
	if done {
		r.Status = "completed"
		r.Text, r.Findings = parseReview(it.Review)
		s.mu.Lock()
		s.reviewText = strings.TrimSpace(it.Review) // Codex says it again as a message: the card says it
		s.mu.Unlock()
	}
	s.update(struct {
		Kind string `json:"sessionUpdate"`
		acp.Review
	}{acp.UpdateReview, r})
}

// The rendered review Codex gives (codex-rs review_format): the overall
// explanation, then "Full review comments:" (or "Review comment:") and
// each finding as "- <title> — <path>:<start>-<end>" with its body
// indented under it.
var (
	findingHead = regexp.MustCompile(`^- (?:\[[ x]\] )?(.+?) — (.+?):(\d+)(?:-(\d+))?\s*$`)
	priority    = regexp.MustCompile(`^\[(P\d)\]\s*`)
)

// parseReview takes a rendered review apart: the overall text and the
// findings. Text it cannot read as findings stays in the overall text.
func parseReview(text string) (string, []acp.ReviewFinding) {
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	start := -1
	for i, l := range lines {
		if t := strings.TrimSpace(l); t == "Full review comments:" || t == "Review comment:" {
			start = i
			break
		}
	}
	if start < 0 {
		return strings.TrimSpace(text), nil
	}
	var out []acp.ReviewFinding
	var cur *acp.ReviewFinding
	var body []string
	flush := func() {
		if cur != nil {
			cur.Body = strings.TrimSpace(strings.Join(body, "\n"))
			out = append(out, *cur)
		}
		cur, body = nil, nil
	}
	for _, l := range lines[start+1:] {
		if m := findingHead.FindStringSubmatch(l); m != nil {
			flush()
			f := acp.ReviewFinding{Title: strings.TrimSpace(m[1]), File: m[2]}
			f.Start, _ = strconv.Atoi(m[3])
			f.End = f.Start
			if m[4] != "" {
				f.End, _ = strconv.Atoi(m[4])
			}
			if p := priority.FindStringSubmatch(f.Title); p != nil {
				f.Priority, f.Title = p[1], strings.TrimSpace(f.Title[len(p[0]):])
			}
			cur = &f
			continue
		}
		if cur != nil {
			body = append(body, strings.TrimPrefix(l, "  "))
		}
	}
	flush()
	if len(out) == 0 {
		return strings.TrimSpace(text), nil
	}
	return strings.TrimSpace(strings.Join(lines[:start], "\n")), out
}
